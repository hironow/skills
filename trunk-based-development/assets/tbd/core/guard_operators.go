package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// maxPatternValue limits the values in which a pattern is searched step by step.
const maxPatternValue = 1024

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
			if !s.spend(judgeCost + len(strings.Join(value, " "))) {
				return changed
			}
			changed = append(changed, e.change(value, operands))
		}
	}
	if e.operator.givesOperand() {
		return slices.Concat(changed, values)
	}
	return changed
}

func (e Expansion) change(value, operands []string) []string {
	if e.operator.name == ":" && (e.EachField || e.Name == "*") {
		return sliceList(value, operands, e.Name == argumentList || e.Name == "*")
	}
	changed := make([]string, len(value))
	for i, text := range value {
		changed[i] = changeText(e.operator.name, text, operands)
	}
	return changed
}

func changeText(operator, text string, operands []string) string {
	switch operator {
	case "#", "##":
		return cutStart(text, operands[0], operator == "##")
	case "%", "%%":
		return cutEnd(text, operands[0], operator == "%%")
	case "/", "//":
		return replacePattern(text, operands[0], operands[1], operator == "//")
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
func cutStart(text, pattern string, longest bool) string {
	at := matchingCut(text, longest, func(re *regexp.Regexp, i int) bool { return re.MatchString(text[:i]) }, pattern)
	return text[max(at, 0):]
}

func cutEnd(text, pattern string, longest bool) string {
	at := matchingCut(text, !longest, func(re *regexp.Regexp, i int) bool { return re.MatchString(text[i:]) }, pattern)
	if at < 0 {
		return text
	}
	return text[:at]
}

// matchingCut returns the first place, from the start or from the end of a
// text, where a part of it matches a pattern, or -1.
func matchingCut(text string, fromEnd bool, matches func(*regexp.Regexp, int) bool, pattern string) int {
	expr, _ := patternExpr(pattern)
	re, err := regexp.Compile("(?s)^(?:" + expr + ")$")
	if err != nil || len(text) > maxPatternValue {
		return -1
	}
	for i := range len(text) + 1 {
		if fromEnd {
			i = len(text) - i
		}
		if matches(re, i) {
			return i
		}
	}
	return -1
}

func replacePattern(text, pattern, with string, isAll bool) string {
	if pattern == "" && isAll {
		// the parser ends the pattern of ${name////-} at its own slash
		pattern, with, _ = strings.Cut(with, "/")
		pattern = "/" + pattern
	}
	format := "(?s)(?:%)"
	if !isAll && strings.HasPrefix(pattern, "#") {
		format, pattern = "(?s)^(?:%)", pattern[1:]
	} else if !isAll && strings.HasPrefix(pattern, "%") {
		format, pattern = "(?s)(?:%)$", pattern[1:]
	}
	expr, _ := patternExpr(pattern)
	re, err := regexp.Compile(strings.Replace(format, "%", expr, 1))
	if err != nil || format == "(?s)(?:%)" && (text == "" || pattern == "") {
		return text
	}
	re.Longest()
	if isAll {
		return re.ReplaceAllLiteralString(text, with)
	}
	at := re.FindStringIndex(text)
	if at == nil {
		return text
	}
	return text[:at[0]] + with + text[at[1]:]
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
