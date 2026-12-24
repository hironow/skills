package tsmut

import (
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

func TestMutantsSkipsTypesAndPreservesSemantics(t *testing.T) {
	const src = `export interface Box<T> { v: Array<T>; }
export type Pred<T> = (v: T) => boolean;
export class Guard {
  items: Array<string> = [];
  allow(a: number, b: number, m: Map<string, number>): boolean {
    if (a < b) {
      if (m.get("k")! / b > (a + 1)) {
        return true;
      }
    }
    return typeof a === "number" || typeof b === "number" || a !== b;
  }
}
`
	got, err := Mutants([]sweepcore.SourceFile{{Name: "guard.ts", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}
	var ops []string
	for _, m := range got {
		ops = append(ops, m.Decl+":"+m.Operator)
	}
	want := []string{
		"Guard.allow:< -> <=",
		"Guard.allow:> -> >=",
		"Guard.allow:|| -> &&",
		"Guard.allow:|| -> &&",
		"Guard.allow:=== -> !==",
		"Guard.allow:=== -> !==",
		"Guard.allow:!== -> ===",
	}
	if !slices.Equal(ops, want) {
		t.Fatalf("ops = %v, want %v", ops, want)
	}
	if !strings.Contains(string(got[2].Mutated()), `(typeof a === "number" || typeof b === "number") && a !== b`) {
		t.Errorf("mutated[2] =\n%s", got[2].Mutated())
	}
}

func TestMutantsReadARegexAfterAControlFlowHeader(t *testing.T) {
	compared := []string{"g:=== -> !=="}
	negatedAndCompared := []string{"g:negate", "g:=== -> !=="}
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"a regex that looks like a block comment, after if", "if (ok) /[/*]/.test(s);\n  return a === b;", negatedAndCompared},
		{"a regex that looks like a line comment, after while", "while (ok) /[//]/.test(s); return a === b;", negatedAndCompared},
		{"a regex after for", "for (const t of ts) /x/.test(t); return a === b;", compared},
		{"a regex after for await", "for await (const t of ts) /[/*]/.test(t); return a === b;", compared},
		{"a division after a call", "return f(a) / b === b;", compared},
		{"a division after a method named like a statement head", "s.with() / 2; return s?.if() / 2 === b;", compared},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a statement after a parenthesis in a function body
			src := "export function g(ok: boolean, s: string, ts: string[], a: number, b: number): boolean {\n  " + c.body + "\n}\n"

			// when the mutants are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then the comparison after the parenthesis is still found
			var ops []string
			for _, m := range got {
				ops = append(ops, m.Decl+":"+m.Operator)
			}
			if !slices.Equal(ops, c.want) {
				t.Errorf("ops = %v, want %v", ops, c.want)
			}
		})
	}
}

func TestMutantsReadAKeywordAfterADotAsAPropertyName(t *testing.T) {
	for _, c := range []struct{ name, body, key string }{
		{"a property", "return s.default / 2 === b;", "g: === -> !== | s.default/2 === b"},
		{"an optional property", "return s?.in / 2 === b;", "g: === -> !== | s?.in/2 === b"},
		{"a property named like a statement", "return s.return === b;", "g: === -> !== | s.return === b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a property named like a keyword, before a division or a comparison
			src := "function g(s, b) {\n  " + c.body + "\n}\n"

			// when the mutants are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then the slash divides, and the property stays in the comparison's expression
			var keys []string
			for _, m := range got {
				keys = append(keys, m.Decl+": "+m.Operator+" | "+m.Expr)
			}
			if want := []string{c.key}; !slices.Equal(keys, want) {
				t.Errorf("keys = %q, want %q", keys, want)
			}
		})
	}
}

// mutantKeys writes each mutant as its declaration, operator and expression.
func mutantKeys(ms []sweepcore.Mutant) []string {
	var keys []string
	for _, m := range ms {
		keys = append(keys, m.Decl+": "+m.Operator+" | "+m.Expr)
	}
	return keys
}

// mutatedBy is the whole file of each mutant whose operator is op.
func mutatedBy(ms []sweepcore.Mutant, op string) []string {
	var out []string
	for _, m := range ms {
		if m.Operator == op {
			out = append(out, string(m.Mutated()))
		}
	}
	return out
}

func TestMutantsNegateAPrefixNotTwice(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		keys    []string
		negated []string
	}{
		{
			"a bare name",
			"function g(ok) {\n  return !ok;\n}\n",
			[]string{"g: ! -> !! | !ok"},
			[]string{"function g(ok) {\n  return !!ok;\n}\n"},
		},
		{
			"no space after return",
			"function g(ok) {\n  return!ok;\n}\n",
			[]string{"g: ! -> !! | !ok"},
			[]string{"function g(ok) {\n  return!!ok;\n}\n"},
		},
		{
			"an operand with a call and an index, under a logical operator",
			"function g(a, c, d) {\n  return !a.b(c)[0] && d;\n}\n",
			[]string{"g: && -> || | !a.b(c)[0] && d", "g: ! -> !! | !a.b(c)[0]"},
			[]string{"function g(a, c, d) {\n  return !!a.b(c)[0] && d;\n}\n"},
		},
		{
			"a double negation, where only the outer ! is negated",
			"function g(x) {\n  return !!x;\n}\n",
			[]string{"g: ! -> !! | !!x"},
			[]string{"function g(x) {\n  return !!!x;\n}\n"},
		},
		{
			"a ! above a logical expression that holds another !",
			"function g(x, y) {\n  return !(!x && y);\n}\n",
			[]string{"g: ! -> !! | !(!x && y)", "g: && -> || | !x && y", "g: ! -> !! | !x"},
			[]string{"function g(x, y) {\n  return !!(!x && y);\n}\n", "function g(x, y) {\n  return !(!!x && y);\n}\n"},
		},
		{
			"a ! in a template expression",
			"function g(x) {\n  return `${!x}`;\n}\n",
			[]string{"g: ! -> !! | !x"},
			[]string{"function g(x) {\n  return `${!!x}`;\n}\n"},
		},
		{
			"a ! before a regex",
			"function g(s) {\n  return !/x/.test(s);\n}\n",
			[]string{"g: ! -> !! | !/x/.test(s)"},
			[]string{"function g(s) {\n  return !!/x/.test(s);\n}\n"},
		},
		{
			"a ! before await",
			"async function g(f) {\n  return !await f();\n}\n",
			[]string{"g: ! -> !! | !await f()"},
			[]string{"async function g(f) {\n  return !!await f();\n}\n"},
		},
		{
			"a ! before new",
			"function g(xs, y) {\n  return !new Set(xs).has(y);\n}\n",
			[]string{"g: ! -> !! | !new Set(xs).has(y)"},
			[]string{"function g(xs, y) {\n  return !!new Set(xs).has(y);\n}\n"},
		},
		{
			"a ! before a postfix increment",
			"function g(i) {\n  return !i++;\n}\n",
			[]string{"g: ! -> !! | !i++"},
			[]string{"function g(i) {\n  return !!i++;\n}\n"},
		},
		{
			"a ! on the line before a comparison",
			"function g(x, a, b) {\n  const f = !x;\n  return a < b;\n}\n",
			[]string{"g: ! -> !! | !x", "g: < -> <= | a < b"},
			[]string{"function g(x, a, b) {\n  const f = !!x;\n  return a < b;\n}\n"},
		},
		{
			"non-null assertions",
			"function g(m, k, mod) {\n  return m.get(k)!.ok || mod.default!;\n}\n",
			[]string{"g: || -> && | m.get(k)!.ok || mod.default!"},
			nil,
		},
		{
			"definite assignments",
			"let v!: number;\nclass C {\n  w!: string;\n}\n",
			nil,
			nil,
		},
		{
			"inequality operators",
			"function g(a, b) {\n  return a !== b || a != b;\n}\n",
			[]string{"g: || -> && | a !== b || a != b", "g: !== -> === | a !== b", "g: != -> == | a != b"},
			nil,
		},
		{
			"a ! before a function or a class",
			"function g() {\n  !function () { return 1; }();\n  const c = !class {};\n  return !async function () {}();\n}\n",
			nil,
			nil,
		},
		{
			"a hashbang line",
			"#!/usr/bin/env node\nfunction g(x) {\n  return !x;\n}\n",
			[]string{"g: ! -> !! | !x"},
			[]string{"#!/usr/bin/env node\nfunction g(x) {\n  return !!x;\n}\n"},
		},
		{
			"a ! that starts a line, which TypeScript never reads as a non-null assertion",
			"function g(x, a) {\n  a()\n  !x ? a() : 0;\n}\n",
			[]string{"g: ! -> !! | !x"},
			[]string{"function g(x, a) {\n  a()\n  !!x ? a() : 0;\n}\n"},
		},
		{
			"a regex after a ! that starts a line",
			"function g(s, a) {\n  a()\n  !/b/.test(s) ? a() : 0;\n}\n",
			[]string{"g: ! -> !! | !/b/.test(s)"},
			[]string{"function g(s, a) {\n  a()\n  !!/b/.test(s) ? a() : 0;\n}\n"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants of the file are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each prefix ! is negated once more, keyed by the ! and its operand
			if keys := mutantKeys(got); !slices.Equal(keys, c.keys) {
				t.Errorf("keys = %q, want %q", keys, c.keys)
			}
			if negated := mutatedBy(got, "! -> !!"); !slices.Equal(negated, c.negated) {
				t.Errorf("! -> !! mutants =\n%q\nwant\n%q", negated, c.negated)
			}
		})
	}
}

func TestMutantsSwapMathMinAndMax(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		keys    []string
		swapped []string
	}{
		{
			"two arguments",
			"function g(a, b) {\n  return Math.min(a, b);\n}\n",
			[]string{"g: min -> max | Math.min(a,b)"},
			[]string{"function g(a, b) {\n  return Math.max(a, b);\n}\n"},
		},
		{
			"a spread",
			"function g(xs) {\n  return Math.max(...xs);\n}\n",
			[]string{"g: max -> min | Math.max(...xs)"},
			[]string{"function g(xs) {\n  return Math.min(...xs);\n}\n"},
		},
		{
			"no argument, where min is Infinity and max is -Infinity",
			"function g() {\n  return Math.min();\n}\n",
			[]string{"g: min -> max | Math.min()"},
			[]string{"function g() {\n  return Math.max();\n}\n"},
		},
		{
			"nested calls, the outer first",
			"function g(a, b) {\n  return Math.min(a, Math.max(0, b));\n}\n",
			[]string{"g: min -> max | Math.min(a,Math.max(0,b))", "g: max -> min | Math.max(0,b)"},
			[]string{"function g(a, b) {\n  return Math.max(a, Math.max(0, b));\n}\n", "function g(a, b) {\n  return Math.min(a, Math.min(0, b));\n}\n"},
		},
		{
			"a comparison above the call",
			"function g(a, b) {\n  return Math.max(a, b) > 0;\n}\n",
			[]string{"g: > -> >= | Math.max(a,b) > 0", "g: max -> min | Math.max(a,b)"},
			[]string{"function g(a, b) {\n  return Math.min(a, b) > 0;\n}\n"},
		},
		{
			"optional chaining, read as a dot",
			"function g(a, b) {\n  return Math.min?.(a, b) + Math?.max(a, b);\n}\n",
			[]string{"g: min -> max | Math.min?.(a,b)", "g: max -> min | Math?.max(a,b)"},
			[]string{"function g(a, b) {\n  return Math.max?.(a, b) + Math?.max(a, b);\n}\n", "function g(a, b) {\n  return Math.min?.(a, b) + Math?.min(a, b);\n}\n"},
		},
		{
			"one argument, which both return",
			"function g(a) {\n  return Math.min(a) + Math.max(a,);\n}\n",
			nil,
			nil,
		},
		{
			"a Math that is a property, and a min that is not called",
			"function g(x, xs) {\n  return x.Math.min(1, 2) + Math.min.apply(null, xs);\n}\n",
			nil,
			nil,
		},
		{
			"a file that declares Math",
			"const Math = { min: (a, b) => a };\nfunction g(a, b) {\n  return Math.min(a, b);\n}\n",
			nil,
			nil,
		},
		{
			"a file that imports Math",
			"import Math from \"m\";\nfunction g(a, b) {\n  return Math.min(a, b);\n}\n",
			nil,
			nil,
		},
		{
			"a file that imports another name as Math",
			"import { limits as Math } from \"./limits\";\nfunction g(a, b) {\n  return Math.min(a, b);\n}\n",
			nil,
			nil,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants of the file are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each Math.min or Math.max call whose result can change calls the other one
			if keys := mutantKeys(got); !slices.Equal(keys, c.keys) {
				t.Errorf("keys = %q, want %q", keys, c.keys)
			}
			var swapped []string
			for _, op := range []string{"min -> max", "max -> min"} {
				swapped = append(swapped, mutatedBy(got, op)...)
			}
			slices.Sort(swapped)
			want := slices.Sorted(slices.Values(c.swapped))
			if !slices.Equal(swapped, want) {
				t.Errorf("swapped =\n%q\nwant\n%q", swapped, want)
			}
		})
	}
}

// opExprs writes each mutant as its operator and expression.
func opExprs(ms []sweepcore.Mutant) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Operator+" | "+m.Expr)
	}
	return out
}

func TestMutantsNegateAWholeCondition(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		ops     []string // nil: not checked
		negated []string
	}{
		{"if", "function g(x) {\n  if (x) return 1;\n  return 0;\n}\n", []string{"negate | x"}, []string{"function g(x) {\n  if (!(x)) return 1;\n  return 0;\n}\n"}},
		{"else if", "function g(a, b) {\n  if (a) return 1;\n  else if (b) return 2;\n  return 0;\n}\n", []string{"negate | a", "negate | b"}, []string{"function g(a, b) {\n  if (!(a)) return 1;\n  else if (b) return 2;\n  return 0;\n}\n", "function g(a, b) {\n  if (a) return 1;\n  else if (!(b)) return 2;\n  return 0;\n}\n"}},
		{"while", "function g(q) {\n  while (q.length) q.pop();\n}\n", []string{"negate | q.length"}, []string{"function g(q) {\n  while (!(q.length)) q.pop();\n}\n"}},
		{"do while", "function g(q) {\n  do q.pop(); while (q.length)\n}\n", []string{"negate | q.length"}, []string{"function g(q) {\n  do q.pop(); while (!(q.length))\n}\n"}},
		{"a labelled if", "function g(x) {\n  l: if (x) run();\n}\n", []string{"negate | x"}, []string{"function g(x) {\n  l: if (!(x)) run();\n}\n"}},
		{"the middle of a for", "function g(ok) {\n  for (let i = 0; ok; i++) run(i);\n}\n", []string{"negate | ok"}, []string{"function g(ok) {\n  for (let i = 0; !(ok); i++) run(i);\n}\n"}},
		{"parentheses around the condition", "function g(x) {\n  if ((x)) run();\n}\n", []string{"negate | (x)"}, []string{"function g(x) {\n  if (!((x))) run();\n}\n"}},
		{"a ternary root, before the mutants inside it", "function g(a, b, c) {\n  if (a ? b > 0 : c) run();\n}\n", []string{"negate | a?b > 0:c", "> -> >= | b > 0"}, []string{"function g(a, b, c) {\n  if (!(a ? b > 0 : c)) run();\n}\n"}},
		{"an assignment root", "function g(x) {\n  if (x = next()) run(x);\n}\n", []string{"negate | x=next()"}, []string{"function g(x) {\n  if (!(x = next())) run(x);\n}\n"}},
		{"a ?? root above a comparison", "function g(a, b, c) {\n  if (a ?? b === c) run();\n}\n", nil, []string{"function g(a, b, c) {\n  if (!(a ?? b === c)) run();\n}\n"}},
		{"an in root", "function g(key, o) {\n  if (key in o) run();\n}\n", []string{"negate | key in o"}, []string{"function g(key, o) {\n  if (!(key in o)) run();\n}\n"}},
		{"a ! the double negation skips", "function g() {\n  if (!function () { return 0; }()) run();\n}\n", nil, []string{"function g() {\n  if (!(!function () { return 0; }())) run();\n}\n"}},
		{"a type assertion kept inside", "function g(x: unknown) {\n  if (x as boolean) run();\n}\n", nil, []string{"function g(x: unknown) {\n  if (!(x as boolean)) run();\n}\n"}},
		{"a function with a return type", "function g(s: string): boolean {\n  if (s) return true;\n  return false;\n}\n", []string{"negate | s"}, []string{"function g(s: string): boolean {\n  if (!(s)) return true;\n  return false;\n}\n"}},
		{"a regex after the header in a function with a return type", "function g(s: string): boolean {\n  if (s) /'/.test(s);\n  return true;\n}\n", []string{"negate | s"}, []string{"function g(s: string): boolean {\n  if (!(s)) /'/.test(s);\n  return true;\n}\n"}},
		{"a catch block", "function g(x) {\n  try { run(); } catch { if (x) run(); }\n}\n", []string{"negate | x"}, []string{"function g(x) {\n  try { run(); } catch { if (!(x)) run(); }\n}\n"}},
		{"a namespace", "namespace N {\n  if (flag) run();\n}\n", []string{"negate | flag"}, []string{"namespace N {\n  if (!(flag)) run();\n}\n"}},
		{"a method body", "class A {\n  m(x) {\n    if (x) run();\n  }\n}\n", []string{"negate | x"}, []string{"class A {\n  m(x) {\n    if (!(x)) run();\n  }\n}\n"}},
		{"a static block", "class A {\n  static {\n    if (flag) run();\n  }\n}\n", []string{"negate | flag"}, []string{"class A {\n  static {\n    if (!(flag)) run();\n  }\n}\n"}},
		{"an arrow body after a parenthesized return type", "const f = (x): (A | B) => {\n  if (x) run();\n};\n", []string{"negate | x"}, []string{"const f = (x): (A | B) => {\n  if (!(x)) run();\n};\n"}},
		{"a case without braces", "function g(n, x) {\n  switch (n) {\n    case 1: if (x) run();\n  }\n}\n", nil, []string{"function g(n, x) {\n  switch (n) {\n    case 1: if (!(x)) run();\n  }\n}\n"}},
		{"a call root", "function g(x) {\n  if (f(x)) run();\n}\n", []string{"negate | f(x)"}, []string{"function g(x) {\n  if (!(f(x))) run();\n}\n"}},
		{"a member of a Math.min call", "function g(a, b) {\n  if (Math.min(a, b).toFixed()) run();\n}\n", []string{"negate | Math.min(a,b).toFixed()", "min -> max | Math.min(a,b)"}, []string{"function g(a, b) {\n  if (!(Math.min(a, b).toFixed())) run();\n}\n"}},
		{"an if after an index and a template", "function g(xs, x) {\n  run(xs[0], `${x}`);\n  if (x) run();\n}\n", []string{"negate | x"}, []string{"function g(xs, x) {\n  run(xs[0], `${x}`);\n  if (!(x)) run();\n}\n"}},
		{"a head at the end of a file", "if (x)", []string{"negate | x"}, []string{"if (!(x))"}},

		{"a comparison root", "function g(a, b) {\n  if (a === b) run();\n}\n", []string{"=== -> !== | a === b"}, nil},
		{"a comparison inside parentheses", "function g(a, b) {\n  if ((a === b)) run();\n}\n", []string{"=== -> !== | a === b"}, nil},
		{"a ! root", "function g(x) {\n  if (!x) run();\n}\n", []string{"! -> !! | !x"}, nil},
		{"a ! root with a member access", "function g(a) {\n  if (!a.b) run();\n}\n", []string{"! -> !! | !a.b"}, nil},
		{"a Math.min root", "function g(a, b) {\n  if (Math.min(a, b)) run();\n}\n", []string{"min -> max | Math.min(a,b)"}, nil},
		{"a comparison with a generic call", "function g(a, x) {\n  if (a === f<A, B>(x)) run();\n}\n", nil, nil},
		{"a for with no condition", "function g() {\n  for (;;) run();\n}\n", nil, nil},
		{"a for of", "function g(xs) {\n  for (const x of xs) run(x);\n}\n", nil, nil},
		{"a for in", "function g(o) {\n  for (const k in o) run(k);\n}\n", nil, nil},
		{"a method named if in an object literal", "const o = { if(x) { return x; } };\n", nil, nil},
		{"a method named if after other members of an object literal", "const o = {\n  a: f(1),\n  m() { return 1; },\n  if(x) { return x; },\n};\n", nil, nil},
		{"a method named if in a class expression", "const A = class {\n  if(x) { return x; }\n};\n", nil, nil},
		{"a method named while in a class", "class A {\n  while(x) { return x; }\n}\n", nil, nil},
		{"a method named if in a class that extends a call", "class A extends mix(B) {\n  if(x) { return x; }\n}\n", nil, nil},
		{"a method named if in an object after a ternary", "function g(c, x) {\n  return c ? 0 : { if(x) { return 1; } };\n}\n", nil, nil},
		{"a method named if in a returned object", "function g(x) {\n  return { if(x) { return 1; } };\n}\n", nil, nil},
		{"a braced case body, skipped on purpose", "function g(n, x) {\n  switch (n) {\n    case 1: { if (x) run(); }\n  }\n}\n", nil, nil},
		{"a method called if", "function g(o, x) {\n  o.if(x);\n}\n", nil, nil},
		{"a method named if in an object type after =>", "const h: () => { if(x: number): void } = make();\n", nil, nil},
		{"a method named while in an object type after =>", "const h: () => { while(x): void } = make();\n", nil, nil},
		{"a ternary statement", "function g(x, a, b) {\n  return x ? a : b;\n}\n", nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			ms, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(c.src)}})
			if err != nil {
				t.Fatal(err)
			}
			if c.ops != nil && !slices.Equal(opExprs(ms), c.ops) {
				t.Errorf("mutants =\n%q\nwant\n%q", opExprs(ms), c.ops)
			}
			negated := mutatedBy(ms, "negate")
			if !slices.Equal(negated, c.negated) {
				t.Errorf("negated =\n%q\nwant\n%q", negated, c.negated)
			}
			for _, file := range negated {
				if strings.Count(file, "\n") != strings.Count(c.src, "\n") {
					t.Errorf("a negated file has other lines:\n%s", file)
				}
				if _, err := lexTS("g.ts", []byte(file)); err != nil {
					t.Errorf("a negated file does not lex: %v\n%s", err, file)
				}
			}
		})
	}
}

func TestMutantsTellTypeArgumentsFromComparisons(t *testing.T) {
	for _, c := range []struct {
		src string
		ops []string
	}{
		{"new Map<number, { a: number; b: number }>();", nil},
		{"new Map<number, { a?: number }>();", nil},
		{"new Map<number, { a: number, b: number }>();", nil},
		{"new Map<number, Pair>();", nil},
		{"const m: Map<number, { a: number; b: number }> = new Map();", nil},
		{"useState<{ a: number; b: number }>(x);", nil},
		{"function f<T extends { a: number; b: number }>(x: T) {}", nil},
		{"function f<T extends (a: number) => void>(x: T) {}", nil},
		{"class A extends B<{ a: number; b: number }> {}", nil},
		{"f<{ m(a: number): void; readonly [k: string]: number; n: string; }>(x);", nil},
		{"f<{ [K in T]?: X }>(x);", nil},
		{"new Map<string, { a: Array<number>; b: Array<Array<number>> }>();", nil},
		{"f<(a?: number, b?: Map<K, V>) => void>(x);", nil},
		{"f<[A?, B?]>(x);", nil},
		{"f<(a?) => void>(x);", nil},
		{"f<A<B<C>>>(x);", nil},
		{"f<A extends B ? C : D>(x);", nil},
		{"f<A extends Map<B, C> ? D extends E ? 1 : 2 : 3>(x);", nil},
		{"f<A extends B ? 1 : C extends D ? 2 : 3>(x);", nil},
		{"f<new (a: number) => X, typeof import(\"y\"), keyof (A & B), readonly (A | B)[]>(x);", nil},
		{"f<A, <T>(a: T) => void, new <T>(a: T) => X>(x);", nil},
		{"f<{ m<T>(a: T): void; as: string; readonly [K in T as X]: Y }>(x);", nil},
		{"function f<T = { a: number; b: string }>(x: T) {}", nil},
		{"const f = async <T = string>(x: T) => x;", nil},
		{"const f = function <T, U = T>(x: T) {};", nil},
		{"const C = class<T = number> {};", nil},
		{"class A { load = async <T = unknown>(u: string) => u; }", nil},

		{"for (let i = 0; i < n; i++) { if (a > (b)) run(); }", []string{"< -> <= | i < n", "> -> >= | a > (b)"}},
		{"const t = a < g(() => { u; v; }) && c > (d);", []string{"&& -> || | a < g(()=>{u;v;}) && c > (d)", "< -> <= | a < g(()=>{u;v;})", "> -> >= | c > (d)"}},
		{"const t = a < b ? c : d > (e);", []string{"< -> <= | a < b", "> -> >= | d > (e)"}},
		{"const t = a < b >> (c);", []string{"< -> <= | a < b>>(c)"}},
		{"const t = a < b >>> (c);", []string{"< -> <= | a < b>>>(c)"}},
		{"f(a < g(() => { u; v; }), c > (d));", []string{"< -> <= | a < g(()=>{u;v;})", "> -> >= | c > (d)"}},
		{"f(a < b, () => { u(); }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, function (x?: number) { u; }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, class { x: number; }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, (x?: number) => g(x), c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, (x?: number): number => x, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, { k: x ? y : z }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, { extends: x ? y : z }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, o.extends ? x : c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, class extends B {}, x ? y : c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f({ lo: a < b, g: (x?: number) => x, hi: c > (d) });", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f({ lo: a < b, hi: c > (d) });", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < g(b), c > (d));", []string{"< -> <= | a < g(b)", "> -> >= | c > (d)"}},
		{"f(a < b, g<{ x: number; y: string }>(z), c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, class extends A<B> { x: number; }, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, x as Array<{ y: number; }>, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b[x as { y: number; }], c > (d));", []string{"< -> <= | a < b[x]", "> -> >= | c > (d)"}},
		{"const t = a < b, u = (x?: number) => x, v = c > (d);", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"a < b, u = 1;", []string{"< -> <= | a < b"}},
		{"a < (b)", []string{"< -> <= | a < (b)"}},
		{"f(a < b, (x = 1) => x, c > (d));", []string{"< -> <= | a < b", "> -> >= | c > (d)"}},
		{"f(a < b, g(c > d), e > (h));", []string{"< -> <= | a < b", "> -> >= | c > d", "> -> >= | e > (h)"}},
		{"f(a < b, g(c < d, e > k), h > (i));", []string{"< -> <= | a < b", "< -> <= | c < d", "> -> >= | e > k", "> -> >= | h > (i)"}},
	} {
		t.Run(c.src, func(t *testing.T) {
			ms, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(c.src + "\n")}})
			if err != nil {
				t.Fatal(err)
			}
			if got := opExprs(ms); !slices.Equal(got, c.ops) {
				t.Errorf("mutants =\n%q\nwant\n%q", got, c.ops)
			}
		})
	}
}

func TestMutantsSpendTheBudgetOnceForANegatedConditionAndNeverForASkip(t *testing.T) {
	// given a skipped condition a === b (7 bytes, its own mutant) and a negated condition x (1 byte)
	files := []sweepcore.SourceFile{{Name: "g.ts", Src: []byte("function g(a, b, x) {\n  if (a === b) run();\n  if (x) run();\n}\n")}}

	// when the mutants are listed within exactly those 8 bytes, then both are
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(8)); err != nil || len(ms) != 2 {
		t.Fatalf("within 8 bytes: %d mutants, %v; want 2", len(ms), err)
	}

	// and within one byte less, the listing stops
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(7)); err == nil {
		t.Fatal("within 7 bytes: no error; want the budget error")
	}
}

func TestMutantsSpendTheBudgetOnANegation(t *testing.T) {
	// given a ! whose expression !a is 2 bytes
	files := []sweepcore.SourceFile{{Name: "g.ts", Src: []byte("function g(a) {\n  return !a;\n}\n")}}

	// when the mutants are listed within 2 bytes, then the one mutant is
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(2)); err != nil || len(ms) != 1 {
		t.Fatalf("within 2 bytes: %d mutants, %v; want 1", len(ms), err)
	}

	// and within 1 byte, the listing stops
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(1)); err == nil {
		t.Fatal("within 1 byte: no error; want the budget error")
	}
}

func TestMutantsStopBeforeTheirKeysPassTheBudget(t *testing.T) {
	// given one expression with three operators, whose spans are 16, 11 and 6 bytes
	files := []sweepcore.SourceFile{{Name: "gen.ts", Src: []byte("export const f = (a: boolean, b: boolean): boolean => a && b && a && b;\n")}}

	// when the mutants are listed within exactly those 33 bytes, then all three are
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(33)); err != nil || len(ms) != 3 {
		t.Fatalf("within 33 bytes: %d mutants, %v; want 3", len(ms), err)
	}

	// and within one byte less, the listing stops and names the file
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(32)); err == nil || !strings.Contains(err.Error(), "gen.ts gives the most") {
		t.Fatalf("within 32 bytes: %v; want the budget error naming gen.ts", err)
	}
}

func TestMutantsReadAFileThatStopsInsideAStatementHead(t *testing.T) {
	for _, src := range []string{"class", "if", "if (", "for (;", "})"} {
		t.Run(src, func(t *testing.T) {
			// when the mutants of a file cut off mid-statement are listed
			ms, err := Mutants([]sweepcore.SourceFile{{Name: "g.ts", Src: []byte(src)}})
			// then the listing ends without a panic, and nothing is negated
			if err != nil {
				t.Fatal(err)
			}
			if negated := mutatedBy(ms, "negate"); negated != nil {
				t.Errorf("negated = %q, want none", negated)
			}
		})
	}
}
