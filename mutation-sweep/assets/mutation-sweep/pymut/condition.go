package pymut

import "github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"

// pyConditionKeywords are the statements whose head holds a condition.
var pyConditionKeywords = map[string]bool{"if": true, "elif": true, "while": true}

// negateCondition records the mutant that negates the whole condition of the
// if, elif or while statement whose keyword is at i: cond becomes not (cond).
// It skips a condition whose root already has a mutant of its own.
func (p *pyExprParser) negateCondition(i int) {
	s, e, ok := conditionAt(p.toks, i)
	if !ok || p.rootHasMutant(s, e) {
		return
	}
	kw := p.toks[i]
	if err := p.budget.Spend(p.f.Name, p.toks[e].end-p.toks[s].at); err != nil {
		p.err = err
		return
	}
	// The space keeps the keyword apart from not in if(x):, and a backslash
	// after the keyword ends up inside the parentheses, where it stays valid.
	extra := []sweepcore.Edit{{At: p.toks[e].end, Text: ")"}}
	m, err := sweepcore.SpliceMutant(p.f, kw.line, kw.end, "", " not (", kw.decl, formatPyTokens(p.toks[s:e+1]), "negate", extra)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// conditionAt is the first and last token of the condition of the statement
// whose keyword is at i, and whether it has one: the keyword starts a logical
// line, and the condition runs up to the first : outside brackets that no
// lambda takes.
func conditionAt(toks []pyTok, i int) (int, int, bool) {
	t := toks[i]
	if t.kind != pyIdent || !pyConditionKeywords[t.text] || (i > 0 && toks[i-1].kind != pyNewline) {
		return 0, 0, false
	}
	lambdas := 0
	for k := i + 1; k < len(toks); k = pyGroupEnd(toks, k) + 1 {
		switch {
		case toks[k].kind == pyNewline:
			return 0, 0, false
		case toks[k].kind == pyIdent && toks[k].text == "lambda":
			lambdas++
		case toks[k].kind == pyOp && toks[k].text == ":":
			if lambdas == 0 {
				return i + 1, k - 1, k > i+1
			}
			lambdas--
		}
	}
	return 0, 0, false
}

// rootHasMutant reports whether the root of the condition from s to e,
// parentheses aside, already has a mutant of its own: and, or, a
// comparison, a not that negatesTwice accepts, or a min or max call that
// swapMinMax accepts. With no looser construct at the top, the root is one
// of the first three whenever an operator of pyFlips stands there.
func (p *pyExprParser) rootHasMutant(s, e int) bool {
	for e-s >= 2 && p.toks[s].kind == pyOp && p.toks[s].text == "(" && pyGroupEnd(p.toks, s) == e {
		s, e = s+1, e-1
	}
	loose, flipped := false, false
	for k := s; k <= e; k = pyGroupEnd(p.toks, k) + 1 {
		t := p.toks[k]
		loose = loose || endsPyExpr(t) || (t.kind == pyIdent && (t.text == "if" || t.text == "lambda"))
		flipped = flipped || p.isFlippableOp(t)
	}
	switch {
	case loose:
		return false
	case flipped:
		return true
	case negatesTwice(p.toks, s) && pyOperandEnd(p.toks, s+1) == e:
		return true
	}
	end, ok := p.minMaxSwapEnd(s)
	return ok && end == e
}
