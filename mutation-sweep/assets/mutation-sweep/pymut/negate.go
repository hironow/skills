package pymut

import "github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"

// negateTwice records the mutant that puts a second not after the not at i:
// the value turns to the opposite bool, and the parse stays the same. It
// skips the inner not of not not x, whose mutant is the same text as the
// outer one's.
func (p *pyExprParser) negateTwice(i int) {
	if !negatesTwice(p.toks, i) {
		return
	}
	t := p.toks[i]
	end := pyOperandEnd(p.toks, i+1)
	if err := p.budget.Spend(p.f.Name, p.toks[end].end-t.at); err != nil {
		p.err = err
		return
	}
	m, err := sweepcore.SpliceMutant(p.f, t.line, t.at, "not", "not not", t.decl, formatPyTokens(p.toks[i:end+1]), "not -> not not", nil)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// negatesTwice reports whether negateTwice records a mutant for the token at
// i. It spends no key budget.
func negatesTwice(toks []pyTok, i int) bool {
	return isPyNot(toks[i]) && (i == 0 || !isPyNot(toks[i-1]))
}

func isPyNot(t pyTok) bool {
	return t.kind == pyIdent && t.text == "not"
}

// pyOperandEnd is the index of the last token of the operand of the not just
// before j: everything up to the next and, or, or end of the expression that
// is outside brackets and f-strings.
func pyOperandEnd(toks []pyTok, j int) int {
	depth := 0
	for k := j; k < len(toks); k++ {
		t := toks[k]
		if depth == 0 && endsPyOperand(t) {
			return k - 1
		}
		switch {
		case opensPyGroup(t):
			depth++
		case closesPyGroup(t):
			depth--
		}
	}
	return len(toks) - 1
}

// opensPyGroup reports whether t opens a bracket or an f-string.
func opensPyGroup(t pyTok) bool {
	return t.kind == pyFHead || (t.kind == pyOp && (t.text == "(" || t.text == "[" || t.text == "{"))
}

// closesPyGroup reports whether t closes a bracket or an f-string.
func closesPyGroup(t pyTok) bool {
	return t.kind == pyFTail || (t.kind == pyOp && (t.text == ")" || t.text == "]" || t.text == "}"))
}

// endsPyOperand reports whether t ends a not's operand: and, or, a keyword
// that ends the expression, the end of an f-string field, or the ! of its
// conversion (f"{not x!r}").
func endsPyOperand(t pyTok) bool {
	switch {
	case endsPyExpr(t), t.iterIn, t.kind == pyFMid, t.kind == pyFTail:
		return true
	case t.kind == pyIdent:
		return t.text == "and" || t.text == "or" || pyExprStopWords[t.text]
	}
	return t.kind == pyOp && t.text == "!"
}
