package tsmut

import "github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"

// tsConditionKeywords are the statements whose head holds a condition.
var tsConditionKeywords = map[string]bool{"if": true, "while": true, "for": true}

// tsExprKeywords are the keywords that take an expression: a { after one
// opens an object literal, not a block.
var tsExprKeywords = map[string]bool{
	"return": true, "throw": true, "typeof": true, "void": true, "delete": true,
	"in": true, "instanceof": true, "of": true, "new": true, "yield": true,
	"await": true, "case": true, "default": true,
}

// tsLooseOps are the operators that bind looser than every operator in
// tsOpPrecedence, or that may not mix with them unparenthesized: one at the
// top of a condition is its root.
var tsLooseOps = map[string]bool{
	"?": true, ":": true, ",": true, "=>": true, "??": true,
	"=": true, "+=": true, "-=": true, "*=": true, "/=": true, "%=": true, "**=": true,
	"<<=": true, ">>=": true, ">>>=": true, "&=": true, "|=": true, "^=": true,
	"&&=": true, "||=": true, "??=": true,
}

// negateCondition records the mutant that negates the whole condition of the
// if, while, or for statement whose keyword is at i: cond becomes !(cond).
// It skips a condition whose root already has a mutant of its own.
func (p *tsExprParser) negateCondition(i int) {
	s, e, ok := p.conditionAt(i)
	if !ok || p.rootHasMutant(s, e) {
		return
	}
	first, last := p.all[p.toks[s-1].raw+1], p.all[p.toks[e+1].raw-1]
	if err := p.budget.Spend(p.f.Name, p.toks[e].end-p.toks[s].at); err != nil {
		p.err = err
		return
	}
	extra := []sweepcore.Edit{{At: last.end, Text: ")"}}
	m, err := sweepcore.SpliceMutant(p.f, first.line, first.at, "", "!(", first.decl, formatTSTokens(p.toks[s:e+1]), "negate", extra)
	if err != nil {
		p.err = err
		return
	}
	p.out = append(p.out, m)
}

// conditionAt is the first and last runtime token of the condition of the
// statement whose keyword is at i, and whether it has one. A for has one when
// the middle of its head is not empty.
func (p *tsExprParser) conditionAt(i int) (int, int, bool) {
	if !tsConditionKeywords[p.toks[i].text] || !p.statement[i] || i+1 >= len(p.toks) || p.toks[i+1].text != "(" {
		return 0, 0, false
	}
	open := i + 1
	closing := tsGroupEnd(p.toks, open)
	if p.toks[closing].text != ")" {
		return 0, 0, false
	}
	s, e := open+1, closing-1
	if p.toks[i].text == "for" {
		s, e = forCondition(p.toks, open, closing)
	} else if p.declaresParameters(open, closing) {
		return 0, 0, false
	}
	return s, e, s <= e
}

// forCondition is the first and last token of the middle of the for head
// from open to closing; the last comes before the first when the middle is
// empty or the head has none (for of, for in).
func forCondition(toks []tsTok, open, closing int) (int, int) {
	var semis []int
	for k := open + 1; k < closing; k = tsGroupEnd(toks, k) + 1 {
		if toks[k].text == ";" {
			semis = append(semis, k)
		}
	}
	if len(semis) != 2 {
		return 1, 0
	}
	return semis[0] + 1, semis[1] - 1
}

// declaresParameters reports whether the parentheses at open and closing are
// a method's parameter list, which the type marker leaves in the runtime
// tokens in an object type after =>: a type annotation follows the ) or
// stands at the top of the list.
func (p *tsExprParser) declaresParameters(open, closing int) bool {
	from, to := p.toks[open].raw+1, p.toks[closing].raw
	if to+1 < len(p.all) && isTypeColon(p.all[to+1]) {
		return true
	}
	for k := from; k < to; k = tsGroupEnd(p.all, k) + 1 {
		if isTypeColon(p.all[k]) {
			return true
		}
	}
	return false
}

func isTypeColon(t tsTok) bool {
	return t.isType && t.text == ":"
}

// rootHasMutant reports whether the root of the condition from s to e,
// parentheses aside, already has a mutant of its own: a comparison or logical
// operator, a ! that negatesTwice accepts, or a Math.min or Math.max call that
// swapMinMax accepts.
func (p *tsExprParser) rootHasMutant(s, e int) bool {
	for e-s >= 2 && p.toks[s].text == "(" && tsGroupEnd(p.toks, s) == e {
		s, e = s+1, e-1
	}
	loose, compared := false, false
	for k := s; k <= e; k = tsGroupEnd(p.toks, k) + 1 {
		t := p.toks[k]
		loose = loose || (t.kind == tsOp && tsLooseOps[t.text])
		compared = compared || (t.kind == tsOp && tsOpPrecedence(t.text) > 0)
	}
	switch {
	case loose:
		return false
	case compared:
		return true
	case negatesTwice(p.toks, s) && tsOperandEnd(p.toks, s+1) == e:
		return true
	}
	end, ok := p.minMaxSwapEnd(s)
	return ok && end == e
}

// statementContexts reports, for each token, whether a keyword there starts a
// statement: no bracket is open, or the innermost one is a { that opens a
// block. A class body is no block, nor is a { after :, which may be an object
// literal.
func statementContexts(toks []tsTok) []bool {
	out := make([]bool, len(toks))
	var blocks []bool // for each open bracket, whether it opens a block
	var classes []int // the bracket depth of each class whose body is still to open
	for i, t := range toks {
		out[i] = len(blocks) == 0 || blocks[len(blocks)-1]
		switch {
		case startsClass(toks, i):
			classes = append(classes, len(blocks))
		case t.kind == tsOp && t.text == "{":
			body := len(classes) > 0 && classes[len(classes)-1] == len(blocks)
			if body {
				classes = classes[:len(classes)-1]
			}
			blocks = append(blocks, !body && opensBlock(toks, i))
		case t.kind == tsTplHead || (t.kind == tsOp && (t.text == "(" || t.text == "[")):
			blocks = append(blocks, false)
		case t.kind == tsTplTail || (t.kind == tsOp && (t.text == ")" || t.text == "]" || t.text == "}")):
			if len(blocks) > 0 {
				blocks = blocks[:len(blocks)-1]
			}
			for len(classes) > 0 && classes[len(classes)-1] > len(blocks) {
				classes = classes[:len(classes)-1]
			}
		}
	}
	return out
}

// startsClass reports whether the class keyword at i starts a class: a name,
// extends, or its body follows, not the ( of a method or the : of a key.
func startsClass(toks []tsTok, i int) bool {
	if toks[i].kind != tsIdent || toks[i].text != "class" || afterDot(toks, i) || i+1 >= len(toks) {
		return false
	}
	next := toks[i+1]
	return next.kind == tsIdent || next.text == "{"
}

// opensBlock reports whether the { at i opens a block, judged by the token
// before it.
func opensBlock(toks []tsTok, i int) bool {
	if i == 0 {
		return true
	}
	prev := toks[i-1]
	if prev.kind == tsIdent {
		return !tsExprKeywords[prev.text]
	}
	switch prev.text {
	case ";", "{", "}", ")", "=>":
		return prev.kind == tsOp
	}
	return false
}
