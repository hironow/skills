package pymut

import (
	"strings"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

var pyFlips = map[string]string{
	"==":     "!=",
	"!=":     "==",
	"<":      "<=",
	"<=":     "<",
	">":      ">=",
	">=":     ">",
	"and":    "or",
	"or":     "and",
	"in":     "not in",
	"not in": "in",
	"is":     "is not",
	"is not": "is",
}

func pyOpPrecedence(op string) int {
	switch op {
	case "or":
		return 1
	case "and":
		return 2
	case "==", "!=", "<", "<=", ">", ">=", "in", "not in", "is", "is not":
		return 4
	}
	return 0
}

// Mutants lists every comparison, membership, identity, and boolean operator
// mutant in Python files, skipping comments, static string text, and `for ... in`
// iteration clauses. It stops before the keys' expressions pass
// sweepcore.MaxKeyText together.
func Mutants(files []sweepcore.SourceFile) ([]sweepcore.Mutant, error) {
	return mutantsWithin(files, sweepcore.NewKeyBudget(sweepcore.MaxKeyText))
}

// mutantsWithin is Mutants within budget.
func mutantsWithin(files []sweepcore.SourceFile, budget *sweepcore.KeyBudget) ([]sweepcore.Mutant, error) {
	var out []sweepcore.Mutant
	for _, f := range files {
		raw, err := lexPython(f.Name, f.Src)
		if err != nil {
			return nil, err
		}
		assignPythonDecls(raw)
		toks := mergePythonCompoundOps(f.Src, raw)
		p := &pyExprParser{f: f, toks: toks, budget: budget, builtinMinMax: !namesMinOrMax(toks)}
		p.scanStream(0, len(toks), "")
		if p.err != nil {
			return nil, p.err
		}
		out = append(out, p.out...)
	}
	return out, nil
}

type pyExprNode struct {
	op       string
	opIdx    int
	left     *pyExprNode
	right    *pyExprNode
	startIdx int
	endIdx   int
	inner    []sweepcore.Mutant
}

type pyExprParser struct {
	f      sweepcore.SourceFile
	budget *sweepcore.KeyBudget
	toks   []pyTok
	out    []sweepcore.Mutant
	err    error
	// builtinMinMax is whether every min and max in the file is the builtin.
	builtinMinMax bool
}

func (p *pyExprParser) isFlippableOp(t pyTok) bool {
	if t.iterIn {
		return false
	}
	return pyOpPrecedence(t.text) > 0
}

// endsPyExpr reports whether t ends the expression before it: a closing or
// separating punctuation mark, or the end of a logical line.
func endsPyExpr(t pyTok) bool {
	return t.kind == pyNewline || pyExprEndPunct[t.text]
}

func (p *pyExprParser) scanStream(from, to int, closer string) int {
	i := from
	for i < to && p.err == nil {
		t := p.toks[i]
		if closer != "" && t.text == closer {
			return i + 1
		}
		if t.kind == pyFMid || t.kind == pyFTail {
			return i
		}
		if t.kind == pyIdent && pyExprStopWords[t.text] {
			p.negateCondition(i)
		}
		if endsPyExpr(t) || (t.kind == pyIdent && (pyExprStopWords[t.text] || t.iterIn)) {
			i++
			continue
		}
		node, next := p.parseBinary(i, to, 1)
		if node != nil {
			p.emitTree(node, nil, false, nil)
		}
		if next <= i {
			i++
		} else {
			i = next
		}
	}
	return i
}

func (p *pyExprParser) parseBinary(i, to, minPrec int) (*pyExprNode, int) {
	left, next := p.parsePrimarySpan(i, to)
	if left == nil {
		return nil, next
	}
	i = next
	for i < to {
		t := p.toks[i]
		if !p.isFlippableOp(t) {
			break
		}
		prec := pyOpPrecedence(t.text)
		if prec < minPrec {
			break
		}
		opIdx := i
		right, rNext := p.parseBinary(i+1, to, prec+1)
		if right == nil {
			break
		}
		left = &pyExprNode{
			op:       t.text,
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

func (p *pyExprParser) parsePrimarySpan(i, to int) (*pyExprNode, int) {
	start := i
	savedLen := len(p.out)
	for i < to {
		t := p.toks[i]
		if p.isFlippableOp(t) || endsPyExpr(t) || t.kind == pyFMid || t.kind == pyFTail {
			break
		}
		if t.kind == pyIdent && (pyExprStopWords[t.text] || t.iterIn) {
			break
		}
		switch {
		case t.text == "(":
			i = p.scanStream(i+1, to, ")")
		case t.text == "[":
			i = p.scanStream(i+1, to, "]")
		case t.text == "{":
			i = p.scanStream(i+1, to, "}")
		case t.kind == pyFHead:
			i = p.scanFStringExprs(i+1, to)
		default:
			p.negateTwice(i)
			p.swapMinMax(i)
			i++
		}
	}
	if i == start {
		return nil, start
	}
	var inner []sweepcore.Mutant
	if len(p.out) > savedLen {
		inner = append(inner, p.out[savedLen:]...)
		p.out = p.out[:savedLen]
	}
	return &pyExprNode{startIdx: start, endIdx: i - 1, inner: inner}, i
}

func (p *pyExprParser) scanFStringExprs(from, to int) int {
	i := from
	for i < to {
		i = p.scanStream(i, to, "")
		if i >= to {
			return to
		}
		if p.toks[i].kind == pyFTail {
			return i + 1
		}
		if p.toks[i].kind == pyFMid {
			i++
			continue
		}
		i++
	}
	return i
}

func (p *pyExprParser) emitTree(n *pyExprNode, parent *pyExprNode, isRight bool, cmpChain *[2]int) {
	if n == nil || p.err != nil {
		return
	}
	if n.op == "" {
		p.out = append(p.out, n.inner...)
		return
	}
	fromPrec := pyOpPrecedence(n.op)
	if fromPrec == 4 {
		if cmpChain == nil {
			span := [2]int{n.startIdx, n.endIdx}
			cmpChain = &span
		}
	} else {
		cmpChain = nil
	}
	leftFirst := fromPrec == 4 && n.left.op != "" && pyOpPrecedence(n.left.op) == 4
	if leftFirst {
		p.emitTree(n.left, n, false, cmpChain)
	}
	if to, ok := pyFlips[n.op]; ok {
		var extra []sweepcore.Edit
		toPrec := pyOpPrecedence(to)
		if fromPrec != toPrec {
			wrap := func(sub *pyExprNode) {
				extra = append(extra,
					sweepcore.Edit{At: p.toks[sub.startIdx].at, Text: "("},
					sweepcore.Edit{At: p.toks[sub.endIdx].end, Text: ")"})
			}
			if n.left.op != "" && pyOpPrecedence(n.left.op) < toPrec {
				wrap(n.left)
			}
			if n.right.op != "" && pyOpPrecedence(n.right.op) <= toPrec {
				wrap(n.right)
			}
			if parent != nil {
				q := pyOpPrecedence(parent.op)
				if (!isRight && toPrec < q) || (isRight && toPrec <= q) {
					wrap(n)
				}
			}
		}
		spanStart, spanEnd := n.startIdx, n.endIdx
		if cmpChain != nil {
			spanStart, spanEnd = cmpChain[0], cmpChain[1]
		}
		tok := p.toks[n.opIdx]
		if err := p.budget.Spend(p.f.Name, p.toks[spanEnd].end-p.toks[spanStart].at); err != nil {
			p.err = err
			return
		}
		exprText := formatPyTokens(p.toks[spanStart : spanEnd+1])
		m, err := sweepcore.SpliceMutant(p.f, tok.line, tok.at, tok.rawFrom, to, tok.decl, exprText, n.op+" -> "+to, extra)
		if err != nil {
			p.err = err
			return
		}
		p.out = append(p.out, m)
	}
	if !leftFirst {
		p.emitTree(n.left, n, false, cmpChain)
	}
	p.emitTree(n.right, n, true, cmpChain)
}

func formatPyTokens(toks []pyTok) string {
	var b strings.Builder
	for i, t := range toks {
		if i > 0 && needsPySpace(toks[i-1], t) {
			b.WriteByte(' ')
		}
		b.WriteString(t.text)
	}
	return b.String()
}

func needsPySpace(prev, cur pyTok) bool {
	if prev.kind == pyFHead || prev.kind == pyFMid || cur.kind == pyFMid || cur.kind == pyFTail {
		return false
	}
	switch prev.text {
	case "(", "[", "{", ".", "~":
		return false
	}
	switch cur.text {
	case ")", "]", "}", ".", ",", ":", "(", "[":
		if (cur.text == "(" || cur.text == "[") && (pyOpPrecedence(prev.text) > 0 || prev.text == "not") {
			return true
		}
		return false
	}
	if pyOpPrecedence(prev.text) > 0 || pyOpPrecedence(cur.text) > 0 {
		return true
	}
	return true
}
