package main

import (
	"strings"
	"testing"
)

// changedDeclarations returns the declarations of now, or of its files when
// they have none, whose mutants a sweep since base judges.
func changedDeclarations(t *testing.T, lang Language, base, now []SourceFile) string {
	t.Helper()
	mutants, err := lang.Mutants(now)
	if err != nil {
		t.Fatal(err)
	}
	has, err := ChangedSince(lang.TextOf, base, now, mutants)
	if err != nil {
		t.Fatal(err)
	}
	var decls []string
	for _, m := range mutants {
		if name := m.File + ":" + m.Decl; has(m.Key) && (len(decls) == 0 || decls[len(decls)-1] != name) {
			decls = append(decls, name)
		}
	}
	return strings.Join(decls, " ")
}

func TestChangedSinceKeepsTheGoDeclarationsWhoseTextDiffers(t *testing.T) {
	const (
		same = "func Same(a, b int) bool { return a == b && a > 0 }\n"
		f    = "func F(a int) bool { return a > 1 }\n"
		init = "func init() { for min(1, 2) > 1 {} }\n"
	)
	for _, tc := range []struct{ name, base, now, want string }{
		{"nothing changed", same, same, ""},
		{"only its place changed", same, "\n\n// a comment\n" + same, ""},
		{"an operand changed", same + f, same + "func F(a int) bool { return a > 2 }\n", "p.go:F"},
		{"an operator changed", same + f, same + "func F(a int) bool { return a < 1 }\n", "p.go:F"},
		{"a condition went", same + "func F(a int) bool { return a > 1 || a == 9 }\n", same + f, "p.go:F"},
		{"a statement came that makes the condition useless", same + f, same + "func F(a int) bool { a = 5; return a > 1 }\n", "p.go:F"},
		{"a declaration came", same, same + f, "p.go:F"},
		{"a declaration went", same + f, same, ""},
		{"a method of another type came", same + "func (T) F(a int) bool { return a > 1 }\n", same + "func (T) F(a int) bool { return a > 1 }\nfunc (U) F(a int) bool { return a > 1 }\n", "p.go:U.F"},
		{"the first of two with one name changed", same + init + init, same + "func init() { for min(1, 2) > 2 {} }\n" + init, "p.go:init"},
	} {
		sources := func(src string) []SourceFile {
			return []SourceFile{{Name: "p.go", Src: []byte("package p\n\n" + src)}}
		}
		if got := changedDeclarations(t, GoLanguage(), sources(tc.base), sources(tc.now)); got != tc.want {
			t.Errorf("%s: sweeps %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestChangedSinceTellsFilesApart(t *testing.T) {
	// given a function that moved to another file, and one of the same name that stayed
	src := func(pkg string) []byte { return []byte("package " + pkg + "\n\nfunc F(a int) bool { return a > 1 }\n") }
	base := []SourceFile{{Name: "a.go", Src: src("p")}, {Name: "old.go", Src: src("p")}}
	now := []SourceFile{{Name: "a.go", Src: src("p")}, {Name: "new.go", Src: src("p")}}
	if got := changedDeclarations(t, GoLanguage(), base, now); got != "new.go:F" {
		t.Errorf("sweeps %q, want new.go:F", got)
	}
}

func TestChangedSinceKeepsWholeFilesOfTheOtherLanguages(t *testing.T) {
	for _, tc := range []struct {
		name, ext, src string
		lang           Language
	}{
		{"TypeScript", ".ts", "export function f(a: number) { return a > 1; }\n", TSLanguage()},
		{"Python", ".py", "def f(a):\n    return a > 1\n", PythonLanguage()},
	} {
		base := []SourceFile{{Name: "a" + tc.ext, Src: []byte(tc.src)}, {Name: "b" + tc.ext, Src: []byte(tc.src)}}
		now := []SourceFile{base[0], {Name: "b" + tc.ext, Src: []byte("\n" + tc.src)}}
		if got, want := changedDeclarations(t, tc.lang, base, now), "b"+tc.ext+":f"; got != want {
			t.Errorf("%s: sweeps %q, want %q", tc.name, got, want)
		}
	}
}

func TestChangedSinceKeepsAnEntryThatNoMutantHas(t *testing.T) {
	has, err := ChangedSince(FileTexts, twoSites, twoSites, []Mutant{{Key: equalKey}, {Key: lessKey}})
	if err != nil {
		t.Fatal(err)
	}
	if has(equalKey) || !has(Key{File: "p.go", Decl: "Equal", Expr: "a != c", Operator: "!= -> =="}) {
		t.Error("want only the entry that no mutant has")
	}
}

func TestChangedSinceNamesTheSideItCannotRead(t *testing.T) {
	broken := []SourceFile{{Name: "x.go", Src: []byte("package")}}
	if _, err := ChangedSince(DeclarationTexts, broken, twoSites, nil); err == nil || !strings.HasPrefix(err.Error(), "the base: parse x.go") {
		t.Errorf("a broken base: got %v", err)
	}
	if _, err := ChangedSince(DeclarationTexts, twoSites, broken, nil); err == nil || !strings.HasPrefix(err.Error(), "parse x.go") {
		t.Errorf("a broken target: got %v", err)
	}
}
