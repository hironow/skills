package core

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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
			if strings.Contains(operands[i], calculated) && !e.operator.givesOperand() {
				return values
			}
		}
		if e.operator.givesOperand() {
			changed = append(changed, operands)
			continue
		}
		for _, value := range values {
			if !s.spend(e.operator.cost(value, operands)) {
				return changed
			}
			changed = append(changed, s.changeValue(e, value, operands)...)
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
	size, patternSize := len(value), 0
	for _, text := range value {
		size += len(text)
	}
	if strings.Trim(o.name, "#%/") == "" {
		patternSize = len(operands[0])
	}
	return judgeCost + size + patternSize + size*patternSize/8
}

// changeValue returns what an operator can make of a value. Some shells count
// characters and others, such as Git Bash, bytes. Since bash 5.2 an & stands
// for the match of a replacement.
func (s *evalState) changeValue(e Expansion, value, operands []string) [][]string {
	if e.operator.name == ":" && (e.EachField || e.Name == "*") {
		return s.sliceLists(value, operands, e.Name == argumentList || e.Name == "*")
	}
	countsBytes := strings.Trim(e.operator.name, "#%/:") == "" && slices.ContainsFunc(value, func(text string) bool { return len(text) != utf8.RuneCountInString(text) })
	putsMatch := strings.HasPrefix(e.operator.name, "/") && strings.Contains(operands[1], "&")
	changed := [][]string{s.changeTexts(e.operator.name, value, operands, false)}
	if putsMatch {
		changed = append(changed, s.changeTexts(e.operator.name, value, operands, true))
	}
	if countsBytes {
		inBytes := s.changeTexts(e.operator.name, mapTexts(value, bytesAsCharacters), mapTexts(operands, bytesAsCharacters), putsMatch)
		changed = append(changed, mapTexts(inBytes, charactersAsBytes))
	}
	return changed
}

func mapTexts(texts []string, change func(string) string) []string {
	changed := make([]string, len(texts))
	for i, text := range texts {
		changed[i] = change(text)
	}
	return changed
}

// bytesAsCharacters gives each byte of a text a character of its own.
func bytesAsCharacters(text string) string {
	letters := make([]rune, len(text))
	for i := range len(text) {
		letters[i] = rune(text[i])
	}
	return string(letters)
}

func charactersAsBytes(text string) string {
	var out strings.Builder
	for _, letter := range text {
		out.WriteByte(byte(letter & 0xff))
	}
	return out.String()
}

// characterStarts returns where each character of a text starts, and its end.
func characterStarts(text string) []int {
	starts := make([]int, 0, len(text)+1)
	for i := range text {
		starts = append(starts, i)
	}
	return append(starts, len(text))
}

func (s *evalState) changeTexts(operator string, value, operands []string, putsMatch bool) []string {
	return mapTexts(value, func(text string) string { return s.changeText(operator, text, operands, putsMatch) })
}

func (s *evalState) changeText(operator, text string, operands []string, putsMatch bool) string {
	switch operator {
	case "#", "##":
		return cutStart(text, operands[0], operator == "##")
	case "%", "%%":
		return cutEnd(text, operands[0], operator == "%%")
	case "/", "//":
		return s.replacePattern(text, operands[0], operands[1], operator == "//", putsMatch)
	case ":":
		starts := characterStarts(text)
		start, end := sliceBounds(len(starts)-1, operands)
		return text[starts[start]:starts[end]]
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
	ends := characterStarts(text)
	return text[ends[sort.Search(len(ends)-1, func(i int) bool { return re.MatchString(text[:ends[i]]) })]:]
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
	starts := characterStarts(text)
	last := len(starts) - 1
	return text[:starts[last-sort.Search(last, func(i int) bool { return re.MatchString(text[starts[last-i]:]) })]]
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

func (s *evalState) replacePattern(text, pattern, with string, isAll, putsMatch bool) string {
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
	if !s.spend(len(matches)*len(with) + strings.Count(with, "&")*len(text)) {
		return text
	}
	var out strings.Builder
	end := 0
	for _, at := range matches {
		out.WriteString(text[end:at[0]])
		if putsMatch {
			out.WriteString(strings.ReplaceAll(with, "&", text[at[0]:at[1]]))
		} else {
			out.WriteString(with)
		}
		end = at[1]
	}
	return out.String() + text[end:]
}

// sliceList returns the arguments or elements that ${@:2} and ${a[@]:1:2} give.
// Arguments count from one.
func (s *evalState) sliceLists(list, operands []string, areArguments bool) [][]string {
	own := 0
	if areArguments {
		own = 1
	}
	start, end := sliceBounds(own+len(list), operands)
	if areArguments && start == 0 {
		list = append([]string{""}, list...)
	} else {
		start, end = start-own, end-own
	}
	lists := [][]string{list[start:end]}
	isFromEnd := strings.HasPrefix(strings.TrimSpace(operands[0]), "-")
	if at := s.indexOfPattern(list); at < len(list) && (at < end || at < start || isFromEnd) {
		lists = append(lists, list[min(at, start):])
	}
	return lists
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
