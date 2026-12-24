package core

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// valueOperator is what ${name#pattern} and its kin do to a value: the operator
// and the words behind it.
type valueOperator struct {
	name     string
	operands []Word
}

// givesOperand reports whether an operator gives the word behind it in place of
// a variable that has no value, or that has one.
func (o valueOperator) givesOperand() bool {
	return strings.TrimLeft(o.name, ":-=+?") == "" && len(o.operands) == 1 && o.name != ":"
}

// changeValues returns what an operator makes of each value. It leaves them as
// they are when an operand is not known.
func (s *evalState) changeValues(e Expansion, values [][]string) [][]string {
	forms := newValueForms(e.operator.operands, s.valuesOf)
	var changed [][]string
	for round := range max(1, forms.rounds) {
		operands := make([]string, len(e.operator.operands))
		for i, w := range e.operator.operands {
			filled := forms.fill([]Word{w}, round)
			if len(filled) > 0 && filled[0].HasExpansion {
				return values
			}
			operands[i] = joinWords(filled, wordValue)
		}
		if e.operator.givesOperand() {
			changed = append(changed, operands)
			continue
		}
		for _, value := range values {
			if !s.spend(e.operator.cost(value, operands)) {
				return changed
			}
			changed = append(changed, s.changeValue(e, value, operands))
		}
	}
	if e.operator.givesOperand() {
		return slices.Concat(changed, values)
	}
	return changed
}

// cost is the work of an operator on a value. The parts of a pattern are
// compared with each part of the text.
func (o valueOperator) cost(value, operands []string) int {
	size, patternSize := len(strings.Join(value, " ")), 0
	if strings.Trim(o.name, "#%/") == "" {
		patternSize = len(operands[0])
	}
	return judgeCost + size + patternSize + size*patternSize/8
}

func (s *evalState) changeValue(e Expansion, value, operands []string) []string {
	if e.operator.name == ":" && (e.EachField || e.Name == "*") {
		return sliceList(value, operands, e.Name == argumentList || e.Name == "*")
	}
	changed := make([]string, len(value))
	for i, text := range value {
		changed[i] = s.changeText(e.operator.name, text, operands)
	}
	return changed
}

func (s *evalState) changeText(operator, text string, operands []string) string {
	switch operator {
	case "#", "##":
		return cutStart(text, operands[0], operator == "##")
	case "%", "%%":
		return cutEnd(text, operands[0], operator == "%%")
	case "/", "//":
		return s.replacePattern(text, operands[0], operands[1], operator == "//")
	case ":":
		start, end := sliceBounds(len(text), operands)
		return text[start:end]
	case "^^", "@U":
		return strings.ToUpper(text)
	case ",,", "@L":
		return strings.ToLower(text)
	case "^", "@u":
		return changeFirst(text, unicode.ToUpper)
	case ",":
		return changeFirst(text, unicode.ToLower)
	case "@E":
		return unescape(text)
	default:
		return text
	}
}

func changeFirst(text string, change func(rune) rune) string {
	letters := []rune(text)
	if len(letters) > 0 {
		letters[0] = change(letters[0])
	}
	return string(letters)
}

// cutStart cuts the shortest or the longest start that matches a pattern.
func cutStart(text, pattern string, isLongest bool) string {
	re := compileOperand("^(?:%)", pattern)
	if re == nil {
		return text
	}
	at := re.FindStringIndex(text)
	if at == nil {
		return text
	}
	if isLongest {
		return text[at[1]:]
	}
	return text[sort.Search(len(text), func(end int) bool { return re.MatchString(text[:end]) }):]
}

func cutEnd(text, pattern string, isLongest bool) string {
	re := compileOperand("(?:%)$", pattern)
	if re == nil {
		return text
	}
	at := re.FindStringIndex(text)
	if at == nil {
		return text
	}
	if isLongest {
		return text[:at[0]]
	}
	return text[:len(text)-sort.Search(len(text), func(size int) bool { return re.MatchString(text[len(text)-size:]) })]
}

// compileOperand puts the pattern of an operator in the place of % in a regular
// expression that finds the longest match.
func compileOperand(format, pattern string) *regexp.Regexp {
	expr, _ := patternExpr(pattern)
	re, err := regexp.Compile("(?s)" + strings.Replace(format, "%", expr, 1))
	if err != nil {
		return nil
	}
	re.Longest()
	return re
}

func (s *evalState) replacePattern(text, pattern, with string, isAll bool) string {
	if pattern == "" && isAll {
		// the parser ends the pattern of ${name////-} at its own slash
		pattern, with, _ = strings.Cut(with, "/")
		pattern = "/" + pattern
	}
	format, count := "(?:%)", 1
	switch {
	case isAll:
		count = -1
	case strings.HasPrefix(pattern, "#"):
		format, pattern = "^(?:%)", pattern[1:]
	case strings.HasPrefix(pattern, "%"):
		format, pattern = "(?:%)$", pattern[1:]
	}
	re := compileOperand(format, pattern)
	if re == nil || format == "(?:%)" && (text == "" || pattern == "") {
		return text
	}
	// groups can look at the rest of the text again for each match
	if isAll && strings.Contains(pattern, "(") && !s.spend(len(text)*len(text)/64) {
		return text
	}
	matches := re.FindAllStringIndex(text, count)
	if !s.spend(len(matches) * len(with)) {
		return text
	}
	var out strings.Builder
	end := 0
	for _, at := range matches {
		out.WriteString(text[end:at[0]] + with)
		end = at[1]
	}
	return out.String() + text[end:]
}

// sliceList returns the arguments or elements that ${@:2} and ${a[@]:1:2} give.
// Arguments count from one.
func sliceList(list, operands []string, areArguments bool) []string {
	if areArguments {
		list = append([]string{""}, list...)
	}
	start, end := sliceBounds(len(list), operands)
	return list[start:end]
}

// sliceBounds reads an offset and a length. A negative one counts from the end.
func sliceBounds(size int, operands []string) (start, end int) {
	start, _ = strconv.Atoi(strings.TrimSpace(operands[0]))
	if start < 0 {
		start += size
	}
	if start < 0 || start > size {
		return 0, 0
	}
	end = size
	if len(operands) > 1 {
		length, _ := strconv.Atoi(strings.TrimSpace(operands[1]))
		if end = start + length; length < 0 {
			end = size + length
		}
	}
	return start, max(start, min(end, size))
}
