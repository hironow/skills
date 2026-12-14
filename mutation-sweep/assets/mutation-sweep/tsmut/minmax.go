package tsmut

import "github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"

var mathSwaps = map[string]string{"min": "max", "max": "min"}

// swapMinMax records the mutant that calls Math.max for the Math.min call at
// i, or the reverse. It skips a call with one argument that is not a spread,
// which both return, and every call in a file whose Math may not be the
// builtin.
func (p *tsExprParser) swapMinMax(i int) {
	end, ok := p.minMaxSwapEnd(i)
	if !ok {
		return
	}
	name := p.toks[i+2]
	if err := p.budget.Spend(p.f.Name, p.toks[end].end-p.toks[i].at); err != nil {
		p.err = err
		return
	}
	to := mathSwaps[name.text]
	m, err := sweepcore.SpliceMutant(p.f, name.line, name.at, name.text, to, name.decl, formatTSTokens(p.toks[i:end+1]), name.text+" -> "+to, nil)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// minMaxSwapEnd reports whether swapMinMax records a mutant for the call at
// i, and the index of the call's closing parenthesis. It spends no key
// budget.
func (p *tsExprParser) minMaxSwapEnd(i int) (int, bool) {
	open := mathMinMaxCallOpen(p.toks, i)
	if !p.builtinMath || open < 0 {
		return 0, false
	}
	end := tsGroupEnd(p.toks, open)
	if oneArgument(p.toks, open, end) {
		return 0, false
	}
	return end, true
}

// mathMinMaxCallOpen is the index of the ( that calls Math.min or Math.max
// at i, or -1 when no such call starts at i. Optional chaining is a dot, as
// in Math?.min(a, b) and Math.min?.(a, b).
func mathMinMaxCallOpen(toks []tsTok, i int) int {
	if i+3 >= len(toks) || toks[i].kind != tsIdent || toks[i].text != "Math" || afterDot(toks, i) ||
		!isDot(toks[i+1]) || toks[i+2].kind != tsIdent || mathSwaps[toks[i+2].text] == "" {
		return -1
	}
	open := i + 3
	if toks[open].text == "?." {
		open++
	}
	if open >= len(toks) || toks[open].text != "(" {
		return -1
	}
	return open
}

func isDot(t tsTok) bool {
	return t.text == "." || t.text == "?."
}

func afterDot(toks []tsTok, i int) bool {
	return i > 0 && isDot(toks[i-1])
}

// oneArgument reports whether the parentheses at open and close hold
// exactly one argument that is not a spread; a trailing comma adds none.
func oneArgument(toks []tsTok, open, close int) bool {
	if close <= open+1 || toks[open+1].text == "..." {
		return false
	}
	for k := open + 1; k < close; k = tsGroupEnd(toks, k) + 1 {
		if toks[k].text == "," {
			return k+1 == close
		}
	}
	return true
}

// namesMath reports whether the file uses the name Math other than as
// Math.<name>: a declaration, an import (also one the lexer marks as type
// text, as in import { x as Math }), a parameter or a key, any of which may
// hide the builtin.
func namesMath(toks []tsTok) bool {
	for i, t := range toks {
		if t.kind == tsIdent && t.text == "Math" && !afterDot(toks, i) && (i+1 == len(toks) || !isDot(toks[i+1])) {
			return true
		}
	}
	return false
}
