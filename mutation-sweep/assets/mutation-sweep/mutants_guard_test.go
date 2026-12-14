package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// firstOperator parses src and returns its first binary expression.
func firstOperator(t *testing.T, src string) (*token.FileSet, *ast.BinaryExpr) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found *ast.BinaryExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if e, ok := n.(*ast.BinaryExpr); ok && found == nil {
			found = e
		}
		return found == nil
	})
	if found == nil {
		t.Fatal("no binary expression")
	}
	return fset, found
}

func TestMutateRefusesBytesThatAreNotTheOnesParsed(t *testing.T) {
	const src = "package p\n\nfunc Less(a, b int) bool { return a < b }\n"
	fset, expr := firstOperator(t, src)
	at := fset.Position(expr.OpPos).Offset
	for _, c := range []struct {
		name  string
		bytes string
	}{
		{"another byte where the operator was", src[:at] + ">" + src[at+1:]},
		{"a file that ends before the operator", src[:at]},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given the file's bytes are not the ones the tree was parsed from
			// (clipped, so nothing past its end can be read)
			f := SourceFile{Name: "p.go", Src: slices.Clip([]byte(c.bytes))}

			// when the mutant is built
			_, _, err := mutateBinary(f, fset, sweepcore.NewKeyBudget(sweepcore.MaxKeyText), expr, nil, "Less")

			// then it is refused: an edit by offset would land on the wrong bytes
			if err == nil || !strings.Contains(err.Error(), "is not at offset") {
				t.Errorf("mutate: %v, want a refusal", err)
			}
		})
	}
}

func TestMutantsAddNoParenthesesWhereTheGroupingAlreadyHolds(t *testing.T) {
	// given a && b || c, whose || becomes && with a && b on its left
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nfunc F(a, b, c bool) bool { return a && b || c }\n")}}

	mutants, err := Mutants(files)
	if err != nil {
		t.Fatal(err)
	}

	// then the left operand keeps its place without parentheses: && groups to
	// the left already
	for _, m := range mutants {
		if m.Operator == "|| -> &&" {
			if !strings.Contains(string(m.Mutated()), "return a && b && c }") {
				t.Errorf("the mutant is %q", m.Mutated())
			}
			return
		}
	}
	t.Fatal("no || mutant")
}

func TestApply(t *testing.T) {
	for _, c := range []struct {
		name  string
		edits []sweepcore.Edit
		want  string // empty: an error
	}{
		{"an edit that reaches the last byte", []sweepcore.Edit{{At: 1, Cut: 1, Text: "X"}}, "aX"},
		{"an edit past the end", []sweepcore.Edit{{At: 1, Cut: 2, Text: "X"}}, ""},
		{"two edits that overlap", []sweepcore.Edit{{At: 0, Cut: 2, Text: "X"}, {At: 1, Cut: 1, Text: "Y"}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := sweepcore.Apply([]byte("ab"), c.edits)
			if c.want == "" {
				if err == nil {
					t.Errorf("apply gave %q, want an error", got)
				}
				return
			}
			if err != nil || string(got) != c.want {
				t.Errorf("apply gave %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

func TestMutantsNameAMethodWithAnEmptyReceiverByItsName(t *testing.T) {
	// given a method whose receiver list is empty, which the parser accepts
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nfunc () Positive(n int) bool { return n > 0 }\n")}}

	// when the mutants are listed
	mutants, err := Mutants(files)
	// then the declaration is named like a function
	if err != nil || len(mutants) != 1 || mutants[0].Decl != "Positive" {
		t.Errorf("mutants %+v, %v, want one in Positive", mutants, err)
	}
}
