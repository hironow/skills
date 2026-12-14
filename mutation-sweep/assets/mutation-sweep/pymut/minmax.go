package pymut

import "github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"

var minMaxSwaps = map[string]string{"min": "max", "max": "min"}

// swapMinMax records the mutant that calls max for the builtin min call at
// i, or the reverse. It skips a call with no argument, where both raise
// TypeError, and every call in a file whose min or max may not be the
// builtin.
func (p *pyExprParser) swapMinMax(i int) {
	end, ok := p.minMaxSwapEnd(i)
	if !ok {
		return
	}
	t := p.toks[i]
	if err := p.budget.Spend(p.f.Name, p.toks[end].end-t.at); err != nil {
		p.err = err
		return
	}
	to := minMaxSwaps[t.text]
	m, err := sweepcore.SpliceMutant(p.f, t.line, t.at, t.text, to, t.decl, formatPyTokens(p.toks[i:end+1]), t.text+" -> "+to, nil)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// minMaxSwapEnd reports whether swapMinMax records a mutant for the call at
// i, and the index of the call's closing parenthesis. It spends no key
// budget.
func (p *pyExprParser) minMaxSwapEnd(i int) (int, bool) {
	if !p.builtinMinMax || !isMinMaxCall(p.toks, i) {
		return 0, false
	}
	end := pyGroupEnd(p.toks, i+1)
	if end == i+2 {
		return 0, false
	}
	return end, true
}

// isMinMaxCall reports whether the name at i calls min or max: a
// parenthesis follows it, and it is neither an attribute (s.min) nor the
// name a def or class gives.
func isMinMaxCall(toks []pyTok, i int) bool {
	t := toks[i]
	if t.kind != pyIdent || minMaxSwaps[t.text] == "" || i+1 >= len(toks) || toks[i+1].text != "(" {
		return false
	}
	if i == 0 {
		return true
	}
	prev := toks[i-1]
	if prev.kind == pyIdent && (prev.text == "def" || prev.text == "class") {
		return false
	}
	return prev.text != "."
}

// namesMinOrMax reports whether the file uses min or max for anything but a
// call or an attribute: a definition, an assignment, an import, a parameter,
// a value or a keyword argument, any of which may hide the builtin.
func namesMinOrMax(toks []pyTok) bool {
	for i, t := range toks {
		if t.kind == pyIdent && minMaxSwaps[t.text] != "" && !isMinMaxCall(toks, i) && (i == 0 || toks[i-1].text != ".") {
			return true
		}
	}
	return false
}

// pyGroupEnd is the index of the token that closes the bracket or f-string
// opened at j.
func pyGroupEnd(toks []pyTok, j int) int {
	depth := 0
	for k := j; k < len(toks); k++ {
		switch {
		case opensPyGroup(toks[k]):
			depth++
		case closesPyGroup(toks[k]):
			depth--
		}
		if depth <= 0 {
			return k
		}
	}
	return len(toks) - 1
}
