package core

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxBraceWords limits the words that braces make in one script.
const maxBraceWords = 4096

// expandBraces returns the words that the shell makes of a word with {a,b} or
// {1..3} in it. It reports false when they are more than limit.
func expandBraces(w *syntax.Word, limit int) ([]*syntax.Word, bool) {
	split := *w
	if !syntax.SplitBraces(&split) {
		return []*syntax.Word{w}, true
	}
	lists, ok := braceParts(split.Parts, limit)
	if !ok {
		return []*syntax.Word{w}, false
	}
	words := make([]*syntax.Word, len(lists))
	for i, parts := range lists {
		words[i] = &syntax.Word{Parts: parts}
	}
	return words, true
}

// braceParts returns the parts of each word that parts with braces stand for.
func braceParts(parts []syntax.WordPart, limit int) ([][]syntax.WordPart, bool) {
	lists := [][]syntax.WordPart{nil}
	for _, part := range parts {
		choices := [][]syntax.WordPart{{part}}
		if braces, ok := part.(*syntax.BraceExp); ok {
			if choices, ok = braceChoices(braces, limit); !ok {
				return nil, false
			}
		}
		if len(lists)*len(choices) > limit {
			return nil, false
		}
		var longer [][]syntax.WordPart
		for _, list := range lists {
			for _, choice := range choices {
				longer = append(longer, slices.Concat(list, choice))
			}
		}
		lists = longer
	}
	return lists, true
}

func braceChoices(braces *syntax.BraceExp, limit int) ([][]syntax.WordPart, bool) {
	var choices [][]syntax.WordPart
	if braces.Sequence {
		for _, text := range braceSequence(braces.Elems, limit) {
			choices = append(choices, []syntax.WordPart{&syntax.Lit{Value: text}})
		}
		return choices, true
	}
	for _, elem := range braces.Elems {
		inner, ok := braceParts(elem.Parts, limit)
		if !ok {
			return nil, false
		}
		choices = append(choices, inner...)
	}
	return choices, true
}

// braceSequence returns the numbers or letters of {1..9..2}. One that is longer
// than limit stays as it is: it gives only numbers.
func braceSequence(elems []*syntax.Word, limit int) []string {
	var ends []string
	for _, elem := range elems {
		ends = append(ends, elem.Lit())
	}
	first, isNumber := sequenceEnd(ends[0])
	last, _ := sequenceEnd(ends[1])
	step := 1
	if len(ends) > 2 {
		step, _ = strconv.Atoi(ends[2])
		step = max(step, -step, 1)
	}
	if (max(first, last)-min(first, last))/step >= limit {
		return []string{"{" + strings.Join(ends, "..") + "}"}
	}
	var texts []string
	for i := min(first, last); i <= max(first, last); i++ {
		at := i
		if first > last {
			at = first + last - i
		}
		if (max(at, first)-min(at, first))%step != 0 {
			continue
		}
		if isNumber {
			texts = append(texts, strconv.Itoa(at))
		} else {
			texts = append(texts, fmt.Sprintf("%c", at))
		}
	}
	return texts
}

func sequenceEnd(text string) (value int, isNumber bool) {
	if n, err := strconv.Atoi(text); err == nil {
		return n, true
	}
	return int(text[0]), false
}
