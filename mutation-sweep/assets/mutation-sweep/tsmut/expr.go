package tsmut

import (
	"strings"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

var tsFlips = map[string]string{
	"===": "!==",
	"!==": "===",
	"==":  "!=",
	"!=":  "==",
	"<":   "<=",
	"<=":  "<",
	">":   ">=",
	">=":  ">",
	"&&":  "||",
	"||":  "&&",
}

func tsOpPrecedence(op string) int {
	switch op {
	case "||":
		return 1
	case "&&":
		return 2
	case "===", "!==", "==", "!=":
		return 3
	case "<", "<=", ">", ">=":
		return 4
	}
	return 0
}

// Mutants lists every comparison and logical operator mutant in TypeScript or
// JavaScript files, skipping type annotations, generic type arguments, comments,
// regex literals, and static string/template text.
// It stops before the keys' expressions pass sweepcore.MaxKeyText together.
func Mutants(files []sweepcore.SourceFile) ([]sweepcore.Mutant, error) {
	return mutantsWithin(files, sweepcore.NewKeyBudget(sweepcore.MaxKeyText))
}

// mutantsWithin is Mutants within budget.
func mutantsWithin(files []sweepcore.SourceFile, budget *sweepcore.KeyBudget) ([]sweepcore.Mutant, error) {
	var out []sweepcore.Mutant
	for _, f := range files {
		toks, err := lexTS(f.Name, f.Src)
		if err != nil {
			return nil, err
		}
		annotateTS(toks)
		muts, err := collectTSMutants(f, toks, budget)
		if err != nil {
			return nil, err
		}
		out = append(out, muts...)
	}
	return out, nil
}

// tsExprNode represents an expression span or binary operator tree over runtime tokens.
type tsExprNode struct {
	op       string
	opIdx    int
	left     *tsExprNode
	right    *tsExprNode
	startIdx int
	endIdx   int // inclusive index into runtime slice
	inner    []sweepcore.Mutant
}

func collectTSMutants(f sweepcore.SourceFile, all []tsTok, budget *sweepcore.KeyBudget) ([]sweepcore.Mutant, error) {
	var rt []tsTok
	for k, t := range all {
		if !t.isType {
			t.raw = k
			rt = append(rt, t)
		}
	}
	p := &tsExprParser{f: f, all: all, toks: rt, budget: budget, builtinMath: !namesMath(all), statement: statementContexts(rt)}
	p.scanStream(0, len(rt), "")
	return p.out, p.err
}

type tsExprParser struct {
	f      sweepcore.SourceFile
	budget *sweepcore.KeyBudget
	// all holds every token, the type tokens too; toks holds the runtime ones.
	all  []tsTok
	toks []tsTok
	out  []sweepcore.Mutant
	err  error
	// builtinMath is whether every Math in the file is the builtin one.
	builtinMath bool
	// statement is, for each runtime token, whether a keyword there starts a
	// statement: no bracket is open, or the innermost one opens a block.
	statement []bool
}

var tsExprEnders = map[string]bool{
	";": true, ",": true, ")": true, "]": true, "}": true,
	"?": true, ":": true, "=": true, "=>": true,
	"+=": true, "-=": true, "*=": true, "/=": true, "%=": true,
	"&&=": true, "||=": true, "??=": true,
}

var tsStmtStopWords = map[string]bool{
	"return": true, "throw": true, "case": true, "yield": true,
	"else": true, "do": true, "export": true, "default": true,
	"const": true, "let": true, "var": true,
	"if": true, "while": true, "for": true, "switch": true,
	"function": true, "class": true,
}

func (p *tsExprParser) scanStream(from, to int, closer string) int {
	i := from
	for i < to && p.err == nil {
		t := p.toks[i]
		if closer != "" && t.text == closer {
			return i + 1
		}
		if t.kind == tsTplMid || t.kind == tsTplTail {
			return i
		}
		if p.stopsStatement(i) {
			p.negateCondition(i)
			i++
			continue
		}
		if tsExprEnders[t.text] || t.text == "{" {
			i++
			continue
		}
		node, next := p.parseBinary(i, to, 1)
		if node != nil {
			p.emitTree(node, nil, false)
		}
		if next <= i {
			i++
		} else {
			i = next
		}
	}
	return i
}

// stopsStatement reports whether the token at i is a keyword that starts or
// ends a statement. A keyword after a dot is a property name, as in s.return.
func (p *tsExprParser) stopsStatement(i int) bool {
	t := p.toks[i]
	if t.kind != tsIdent || !tsStmtStopWords[t.text] {
		return false
	}
	return i == 0 || (p.toks[i-1].text != "." && p.toks[i-1].text != "?.")
}

func (p *tsExprParser) parseBinary(i, to, minPrec int) (*tsExprNode, int) {
	left, next := p.parsePrimarySpan(i, to)
	if left == nil {
		return nil, next
	}
	i = next
	for i < to {
		op := p.toks[i].text
		prec := tsOpPrecedence(op)
		if prec < minPrec {
			break
		}
		opIdx := i
		right, rNext := p.parseBinary(i+1, to, prec+1)
		if right == nil {
			break
		}
		left = &tsExprNode{
			op:       op,
			opIdx:    opIdx,
			left:     left,
			right:    right,
			startIdx: left.startIdx,
			endIdx:   right.endIdx,
		}
		i = rNext
	}
	return left, i
}

// parsePrimarySpan parses one operand tighter than `||` / `&&` / comparisons,
// while recursively scanning any nested bracketed or template expressions inside it.
func (p *tsExprParser) parsePrimarySpan(i, to int) (*tsExprNode, int) {
	start := i
	var innerMutants []sweepcore.Mutant
	savedLen := len(p.out)
	for i < to {
		t := p.toks[i]
		if tsOpPrecedence(t.text) > 0 || tsExprEnders[t.text] || t.kind == tsTplMid || t.kind == tsTplTail {
			break
		}
		if p.stopsStatement(i) {
			break
		}
		switch {
		case t.text == "(":
			i = p.scanBracket(i+1, to, ")")
		case t.text == "[":
			i = p.scanBracket(i+1, to, "]")
		case t.text == "{":
			if i > start {
				goto done
			}
			i = p.scanBracket(i+1, to, "}")
		case t.kind == tsTplHead:
			i = p.scanTemplateExprs(i+1, to)
		default:
			p.negateTwice(i)
			p.swapMinMax(i)
			i++
		}
	}
done:
	if i == start {
		return nil, start
	}
	if len(p.out) > savedLen {
		innerMutants = append(innerMutants, p.out[savedLen:]...)
		p.out = p.out[:savedLen]
	}
	return &tsExprNode{startIdx: start, endIdx: i - 1, inner: innerMutants}, i
}

func (p *tsExprParser) scanBracket(from, to int, closer string) int {
	return p.scanStream(from, to, closer)
}

func (p *tsExprParser) scanTemplateExprs(from, to int) int {
	i := from
	for i < to {
		i = p.scanStream(i, to, "")
		if i >= to {
			return to
		}
		if p.toks[i].kind == tsTplTail {
			return i + 1
		}
		if p.toks[i].kind == tsTplMid {
			i++
			continue
		}
		i++
	}
	return i
}

func (p *tsExprParser) emitTree(n *tsExprNode, parent *tsExprNode, isRight bool) {
	if n == nil || p.err != nil {
		return
	}
	if n.op == "" {
		p.out = append(p.out, n.inner...)
		return
	}
	if to, ok := tsFlips[n.op]; ok {
		var extra []sweepcore.Edit
		wrap := func(sub *tsExprNode) {
			extra = append(extra,
				sweepcore.Edit{At: p.toks[sub.startIdx].at, Text: "("},
				sweepcore.Edit{At: p.toks[sub.endIdx].end, Text: ")"})
		}
		fromPrec := tsOpPrecedence(n.op)
		toPrec := tsOpPrecedence(to)
		if fromPrec != toPrec {
			if n.left.op != "" && tsOpPrecedence(n.left.op) < toPrec {
				wrap(n.left)
			}
			if n.right.op != "" && tsOpPrecedence(n.right.op) <= toPrec {
				wrap(n.right)
			}
			if parent != nil {
				q := tsOpPrecedence(parent.op)
				if (!isRight && toPrec < q) || (isRight && toPrec <= q) {
					wrap(n)
				}
			}
		}
		tok := p.toks[n.opIdx]
		if err := p.budget.Spend(p.f.Name, p.toks[n.endIdx].end-p.toks[n.startIdx].at); err != nil {
			p.err = err
			return
		}
		exprText := formatTSTokens(p.toks[n.startIdx : n.endIdx+1])
		m, err := sweepcore.SpliceMutant(p.f, tok.line, tok.at, n.op, to, tok.decl, exprText, n.op+" -> "+to, extra)
		if err != nil {
			p.err = err
			return
		}
		p.out = append(p.out, m)
	}
	p.emitTree(n.left, n, false)
	p.emitTree(n.right, n, true)
}

func formatTSTokens(toks []tsTok) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && needsTSSpace(toks[i-1], t) {
			b.WriteByte(' ')
		}
		b.WriteString(t.text)
	}
	return b.String()
}

func needsTSSpace(prev, cur tsTok) bool {
	if prev.kind == tsTplHead || prev.kind == tsTplMid || cur.kind == tsTplMid || cur.kind == tsTplTail {
		return false
	}
	switch prev.text {
	case "(", "[", ".", "?.":
		return false
	case "!", "~", "++", "--":
		return false
	}
	switch cur.text {
	case ")", "]", ".", "?.", ",", ";", "(", "[":
		if cur.text == "(" && prev.kind == tsOp && tsOpPrecedence(prev.text) > 0 {
			return true
		}
		if cur.text == "(" && prev.kind == tsIdent && tsPrefixKeywords[prev.text] {
			return true
		}
		return false
	}
	if tsOpPrecedence(prev.text) > 0 || tsOpPrecedence(cur.text) > 0 {
		return true
	}
	return (prev.kind == tsIdent || prev.kind == tsLit) && (cur.kind == tsIdent || cur.kind == tsLit)
}

func annotateTS(toks []tsTok) {
	markTSTypeDecls(toks)
	markTSInlineTypes(toks)
	assignTSDecls(toks)
}
