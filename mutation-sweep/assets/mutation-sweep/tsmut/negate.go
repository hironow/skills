package tsmut

import (
	"strings"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// tsUnaryWords are the keywords that take the expression after them, like a
// unary operator.
var tsUnaryWords = map[string]bool{"typeof": true, "void": true, "delete": true, "await": true, "new": true}

var tsUnaryOps = map[string]bool{"-": true, "+": true, "~": true, "++": true, "--": true}

// negateTwice records the mutant that puts a second ! before the prefix ! at
// i: the value turns to the opposite boolean, and the parse stays the same.
// It skips the inner ! of !!x, whose mutant is the same text as the outer
// one's, and a ! before a function or a class, whose statement form
// !function(){}() discards the value.
func (p *tsExprParser) negateTwice(i int) {
	if !negatesTwice(p.toks, i) {
		return
	}
	t := p.toks[i]
	end := tsOperandEnd(p.toks, i+1)
	if err := p.budget.Spend(p.f.Name, p.toks[end].end-t.at); err != nil {
		p.err = err
		return
	}
	m, err := sweepcore.SpliceMutant(p.f, t.line, t.at, "!", "!!", t.decl, formatTSTokens(p.toks[i:end+1]), "! -> !!", nil)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// negatesTwice reports whether negateTwice records a mutant for the token at
// i. It spends no key budget.
func negatesTwice(toks []tsTok, i int) bool {
	return toks[i].prefixNot && (i == 0 || !toks[i-1].prefixNot) && i+1 < len(toks) && !startsFunctionOrClass(toks, i+1)
}

func startsFunctionOrClass(toks []tsTok, j int) bool {
	t := toks[j]
	if t.kind != tsIdent {
		return false
	}
	return t.text == "function" || t.text == "class" || (t.text == "async" && j+1 < len(toks) && toks[j+1].text == "function")
}

// tsOperandEnd is the index of the last token of the unary operand that
// starts at j: its prefix operators, one primary expression, and the member
// accesses, calls, indexes, tagged templates, non-null assertions and
// increments after it.
func tsOperandEnd(toks []tsTok, j int) int {
	for j+1 < len(toks) && (toks[j].prefixNot || (toks[j].kind == tsOp && tsUnaryOps[toks[j].text]) || (toks[j].kind == tsIdent && tsUnaryWords[toks[j].text])) {
		j++
	}
	end := tsGroupEnd(toks, j)
	for end+1 < len(toks) {
		next := toks[end+1]
		switch {
		case (next.text == "." || next.text == "?.") && end+2 < len(toks):
			end = tsGroupEnd(toks, end+2)
		case next.text == "(" || next.text == "[" || next.kind == tsTplHead || (next.kind == tsLit && strings.HasPrefix(next.text, "`")):
			end = tsGroupEnd(toks, end+1)
		case next.text == "!" && !next.prefixNot:
			end++
		case (next.text == "++" || next.text == "--") && next.line == toks[end].line:
			end++
		default:
			return end
		}
	}
	return end
}

// tsGroupEnd is the index of the token that closes the bracket or template
// opened at j, or j when j opens neither.
func tsGroupEnd(toks []tsTok, j int) int {
	depth := 0
	for k := j; k < len(toks); k++ {
		switch {
		case toks[k].kind == tsTplHead || (toks[k].kind == tsOp && (toks[k].text == "(" || toks[k].text == "[" || toks[k].text == "{")):
			depth++
		case toks[k].kind == tsTplTail || (toks[k].kind == tsOp && (toks[k].text == ")" || toks[k].text == "]" || toks[k].text == "}")):
			depth--
		}
		if depth <= 0 {
			return k
		}
	}
	return len(toks) - 1
}
