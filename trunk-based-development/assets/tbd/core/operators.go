package core

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// convertOperator reads the operator of ${name#pattern} and its kin. isExact
// tells that nothing but the value of the variable decides what it gives.
func (b *astBuilder) convertOperator(p *syntax.ParamExp) (operator valueOperator, isExact bool) {
	inner := &astBuilder{src: b.src, printer: b.printer, isInner: true, namesOnly: true}
	switch {
	case p.Slice != nil:
		operator.name = ":"
		for _, bound := range []syntax.ArithmExpr{p.Slice.Offset, p.Slice.Length} {
			if bound == nil && len(operator.operands) == 1 {
				continue
			}
			number, ok := inner.convertNumber(bound)
			if !ok {
				return valueOperator{}, false
			}
			operator.operands = append(operator.operands, number)
		}
	case p.Repl != nil:
		operator.name = "/"
		if p.Repl.All {
			operator.name = "//"
		}
		operator.operands = []Word{inner.convertPattern(p.Repl.Orig), inner.convertOperand(p.Repl.With)}
	case p.Exp == nil || fallbackTexts(p) != nil:
		return valueOperator{}, false
	default:
		operator.name = p.Exp.Op.String()
		switch p.Exp.Op {
		case syntax.RemSmallPrefix, syntax.RemLargePrefix, syntax.RemSmallSuffix, syntax.RemLargeSuffix:
			operator.operands = []Word{inner.convertPattern(p.Exp.Word)}
		case syntax.OtherParamOps:
			operator.name += p.Exp.Word.Lit()
		case syntax.UpperFirst, syntax.UpperAll, syntax.LowerFirst, syntax.LowerAll:
		default:
			operator.operands = []Word{inner.convertOperand(p.Exp.Word)}
			return operator, false
		}
	}
	return operator, !slices.ContainsFunc(operator.operands, func(w Word) bool { return w.HasExpansion })
}

// convertPattern reads a pattern. What is quoted in it stands for itself.
func (b *astBuilder) convertPattern(w *syntax.Word) Word {
	b.isPattern = true
	defer func() { b.isPattern = false }()
	return b.convertOperand(w)
}

// convertOperand reads a word that the shell does not split.
func (b *astBuilder) convertOperand(w *syntax.Word) Word {
	operand := b.convertWord(w)
	for i := range operand.Expansions {
		operand.Expansions[i].Quoted = true
	}
	return operand
}

// convertNumber reads an offset or a length: a number or a variable.
func (b *astBuilder) convertNumber(expr syntax.ArithmExpr) (Word, bool) {
	switch x := expr.(type) {
	case nil:
		return Word{Value: "0"}, true
	case *syntax.Word:
		if name := x.Lit(); regexp.MustCompile(patVariableName).MatchString(name) {
			return Word{Value: name, HasExpansion: true, Expansions: []Expansion{{End: len(name), Name: name, Quoted: true}}}, true
		}
		return b.convertOperand(x), true
	case *syntax.ParenArithm:
		return b.convertNumber(x.X)
	case *syntax.UnaryArithm:
		number, ok := b.convertNumber(x.X)
		if !ok || x.Post || x.Op != syntax.Minus || number.HasExpansion {
			return Word{}, false
		}
		number.Value = "-" + number.Value
		return number, true
	default:
		return Word{}, false
	}
}

// quotePattern returns the pattern that matches a text and nothing else.
func quotePattern(text string) string {
	var out strings.Builder
	for _, c := range text {
		if strings.ContainsRune(`\*?[]()|!@+`, c) {
			out.WriteByte('\\')
		}
		out.WriteRune(c)
	}
	return out.String()
}
