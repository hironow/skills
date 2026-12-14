package pymut

import (
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

func TestMutantsHandlesChainedComparisonsFStringsAndRawQuotes(t *testing.T) {
	const src = `class Guard:
    def allow(self, x: int | None, items: set[int]) -> bool:
        tag = str(f"{x or 0:#06x}")
        raw = r"\"x < 0\""
        _ = (tag, raw)
        if x is None or x not in items:
            return False
        return 0 <= x < 10 and x in items
`
	got, err := Mutants([]sweepcore.SourceFile{{Name: "guard.py", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}
	var ops []string
	for _, m := range got {
		ops = append(ops, m.Decl+":"+m.Operator)
	}
	want := []string{
		"Guard.allow:or -> and",
		"Guard.allow:or -> and",
		"Guard.allow:is -> is not",
		"Guard.allow:not in -> in",
		"Guard.allow:and -> or",
		"Guard.allow:<= -> <",
		"Guard.allow:< -> <=",
		"Guard.allow:in -> not in",
	}
	if !slices.Equal(ops, want) {
		t.Fatalf("ops = %v, want %v", ops, want)
	}
	if !strings.Contains(string(got[5].Mutated()), "return 0 < x < 10 and x in items") {
		t.Errorf("chained comparison mutated[5] =\n%s", got[5].Mutated())
	}
}

func TestMutantsFlipTheExpressionsOfAFormatSpec(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want []string
	}{
		{
			"a nested field",
			"def f(v, w):\n    return f\"{v:{w or 1}}\"\n",
			[]string{"def f(v, w):\n    return f\"{v:{w and 1}}\"\n"},
		},
		{
			"two nested fields",
			"def f(v, w, p):\n    return f\"{v:{w or 1}.{p and 2}}\"\n",
			[]string{
				"def f(v, w, p):\n    return f\"{v:{w and 1}.{p and 2}}\"\n",
				"def f(v, w, p):\n    return f\"{v:{w or 1}.{p or 2}}\"\n",
			},
		},
		{
			"a nested field with its own spec",
			"def f(v, w):\n    return f\"{v:>{w or 1:d}}\"\n",
			[]string{"def f(v, w):\n    return f\"{v:>{w and 1:d}}\"\n"},
		},
		{
			"a nested field that holds a dict",
			"def f(v, w):\n    return f\"{v:{ {} or w}}\"\n",
			[]string{"def f(v, w):\n    return f\"{v:{ {} and w}}\"\n"},
		},
		{
			"a field nested two deep",
			"def f(v, w, p):\n    return f\"{v:{w:{p or 2}}}\"\n",
			[]string{"def f(v, w, p):\n    return f\"{v:{w:{p and 2}}}\"\n"},
		},
		{
			"a nested field after an escaped backslash",
			"def f(v, x, y):\n    return f\"{v:\\\\N{x or y}}\"\n",
			[]string{"def f(v, x, y):\n    return f\"{v:\\\\N{x and y}}\"\n"},
		},
		{
			"a field after a field with a spec",
			"def f(v, w, a, b):\n    return f\"{v:>{w}} {a == b}\"\n",
			[]string{"def f(v, w, a, b):\n    return f\"{v:>{w}} {a != b}\"\n"},
		},
		{
			"code after the f-string",
			"def f(v, w, a, b):\n    s = f\"{v:{w}}\"\n    return a < b\n",
			[]string{"def f(v, w, a, b):\n    s = f\"{v:{w}}\"\n    return a <= b\n"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each operator inside the spec is flipped, one at a time
			var mutated []string
			for _, m := range got {
				mutated = append(mutated, string(m.Mutated()))
			}
			if !slices.Equal(mutated, c.want) {
				t.Errorf("mutated =\n%q\nwant\n%q", mutated, c.want)
			}
		})
	}
}

func TestMutantsReadANamedEscapeAsText(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want []string
	}{
		{
			"in the string body",
			"s = f\"a\\N{less-than or equal to}b {x or y}\"\n",
			[]string{"s = f\"a\\N{less-than or equal to}b {x and y}\"\n"},
		},
		{
			"in a format spec",
			"s = f\"{x or y:\\N{less-than or equal to}>3}\"\n",
			[]string{"s = f\"{x and y:\\N{less-than or equal to}>3}\"\n"},
		},
		{
			"not in a raw f-string, where the braces make a field",
			"s = rf\"\\N{x or y}\"\n",
			[]string{"s = rf\"\\N{x and y}\"\n"},
		},
		{
			"not after an escaped backslash",
			"s = f\"\\\\N{x or y}\"\n",
			[]string{"s = f\"\\\\N{x and y}\"\n"},
		},
		{
			"not a backslash before a brace, which still opens a field",
			"s = f\"\\{x or y}\"\n",
			[]string{"s = f\"\\{x and y}\"\n"},
		},
		{
			"not a backslash before a brace in a format spec",
			"s = rf\"{42:\\{x or y}5}\"\n",
			[]string{"s = rf\"{42:\\{x and y}5}\"\n"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then only the operators of real fields are flipped
			var mutated []string
			for _, m := range got {
				mutated = append(mutated, string(m.Mutated()))
			}
			if !slices.Equal(mutated, c.want) {
				t.Errorf("mutated =\n%q\nwant\n%q", mutated, c.want)
			}
		})
	}
}

func TestMutantsRefuseAFormatSpecThatReachesTheEndOfItsLine(t *testing.T) {
	for _, src := range []string{
		"s = f\"{v:>8\n\"\n",
		"s = f\"{v:{w}\n\"\n",
		"s = f\"{v:{w}",
	} {
		if _, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(src)}}); err == nil || !strings.Contains(err.Error(), "unclosed f-string") {
			t.Errorf("Mutants(%q) = %v, want an unclosed f-string error", src, err)
		}
	}
}

func TestMutantsEndAnExpressionAtTheEndOfItsLogicalLine(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want []string
	}{
		{
			"an expression statement after an assignment",
			"def f(a, b, c, d):\n    x = a or b\n    c and d\n",
			[]string{
				"def f(a, b, c, d):\n    x = a and b\n    c and d\n",
				"def f(a, b, c, d):\n    x = a or b\n    c or d\n",
			},
		},
		{
			"two expression statements",
			"def f(a, b, c, d):\n    a or b\n    c or d\n",
			[]string{
				"def f(a, b, c, d):\n    a and b\n    c or d\n",
				"def f(a, b, c, d):\n    a or b\n    c and d\n",
			},
		},
		{
			"one expression continued inside brackets",
			"def f(a, b, c):\n    return (a or\n            b and c)\n",
			[]string{
				"def f(a, b, c):\n    return (a and\n            (b and c))\n",
				"def f(a, b, c):\n    return (a or\n            (b or c))\n",
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each mutant flips one operator and groups nothing across a statement boundary
			var mutated []string
			for _, m := range got {
				mutated = append(mutated, string(m.Mutated()))
			}
			if !slices.Equal(mutated, c.want) {
				t.Errorf("mutated =\n%q\nwant\n%q", mutated, c.want)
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

func TestMutantsNegateANotTwice(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		keys    []string
		negated []string
	}{
		{
			"a bare name",
			"def f(ok):\n    return not ok\n",
			[]string{"f: not -> not not | not ok"},
			[]string{"def f(ok):\n    return not not ok\n"},
		},
		{
			"a comparison under not, beside and",
			"def f(a, b, c):\n    return not a == b and c\n",
			[]string{"f: and -> or | not a == b and c", "f: == -> != | not a == b", "f: not -> not not | not a == b"},
			[]string{"def f(a, b, c):\n    return not not a == b and c\n"},
		},
		{
			"a double negation, where only the outer not is negated",
			"def f(x):\n    return not not x\n",
			[]string{"f: not -> not not | not not x"},
			[]string{"def f(x):\n    return not not not x\n"},
		},
		{
			"a negation in parentheses under a compared negation",
			"def f(x, y):\n    return not (not x) == y\n",
			[]string{"f: == -> != | not (not x) == y", "f: not -> not not | not (not x) == y", "f: not -> not not | not x"},
			[]string{"def f(x, y):\n    return not not (not x) == y\n", "def f(x, y):\n    return not (not not x) == y\n"},
		},
		{
			"membership and identity",
			"def f(x, y):\n    return x not in y or x is not y\n",
			[]string{"f: or -> and | x not in y or x is not y", "f: not in -> in | x not in y", "f: is not -> is | x is not y"},
			nil,
		},
		{
			"a not in an f-string field with a conversion",
			"def f(x):\n    return f\"{not x!r}\"\n",
			[]string{"f: not -> not not | not x"},
			[]string{"def f(x):\n    return f\"{not not x!r}\"\n"},
		},
		{
			"a not in a comprehension",
			"def f(vs):\n    return [v for v in vs if not v]\n",
			[]string{"f: not -> not not | not v"},
			[]string{"def f(vs):\n    return [v for v in vs if not not v]\n"},
		},
		{
			"a not on the line before a comparison",
			"def f(x, a, b):\n    if not x:\n        return a < b\n",
			[]string{"f: not -> not not | not x", "f: < -> <= | a < b"},
			[]string{"def f(x, a, b):\n    if not not x:\n        return a < b\n"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants of the file are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each not is negated once more, keyed by the not and its operand
			if keys := mutantKeys(got); !slices.Equal(keys, c.keys) {
				t.Errorf("keys = %q, want %q", keys, c.keys)
			}
			if negated := mutatedBy(got, "not -> not not"); !slices.Equal(negated, c.negated) {
				t.Errorf("not -> not not mutants =\n%q\nwant\n%q", negated, c.negated)
			}
		})
	}
}

func TestMutantsSwapTheBuiltinMinAndMax(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		keys    []string
		swapped []string
	}{
		{
			"one iterable argument",
			"def f(xs):\n    return min(xs)\n",
			[]string{"f: min -> max | min(xs)"},
			[]string{"def f(xs):\n    return max(xs)\n"},
		},
		{
			"arguments and a key",
			"def f(a, b, k):\n    return max(a, b, key=k)\n",
			[]string{"f: max -> min | max(a, b, key = k)"},
			[]string{"def f(a, b, k):\n    return min(a, b, key=k)\n"},
		},
		{
			"nested calls, the outer first",
			"def f(a, b, c):\n    return min(a, max(b, c))\n",
			[]string{"f: min -> max | min(a, max(b, c))", "f: max -> min | max(b, c)"},
			[]string{"def f(a, b, c):\n    return max(a, max(b, c))\n", "def f(a, b, c):\n    return min(a, min(b, c))\n"},
		},
		{
			"an f-string field",
			"def f(a, b):\n    return f\"{min(a, b)}\"\n",
			[]string{"f: min -> max | min(a, b)"},
			[]string{"def f(a, b):\n    return f\"{max(a, b)}\"\n"},
		},
		{
			"a comparison above the call",
			"def f(xs):\n    return max(xs) > 0\n",
			[]string{"f: > -> >= | max(xs) > 0", "f: max -> min | max(xs)"},
			[]string{"def f(xs):\n    return min(xs) > 0\n"},
		},
		{
			"a method named min, which leaves the builtin alone",
			"def f(s, a, b):\n    return s.min(a, b) + max(a, b)\n",
			[]string{"f: max -> min | max(a, b)"},
			[]string{"def f(s, a, b):\n    return s.min(a, b) + min(a, b)\n"},
		},
		{
			"no argument, where both raise",
			"def f():\n    return min()\n",
			nil,
			nil,
		},
		{
			"a file that defines min",
			"def min(a, b):\n    return a\n\ndef f(a, b):\n    return min(a, b)\n",
			nil,
			nil,
		},
		{
			"a file that assigns max",
			"max = 3\n\ndef f(a, b):\n    return min(a, b)\n",
			nil,
			nil,
		},
		{
			"a file that imports min",
			"from m import min\n\ndef f(a, b):\n    return max(a, b)\n",
			nil,
			nil,
		},
		{
			"a parameter named min",
			"def g(min):\n    return min\n\ndef f(a, b):\n    return max(a, b)\n",
			nil,
			nil,
		},
		{
			"min passed as a value",
			"def f(g, xs):\n    g(key=min)\n    return max(xs)\n",
			nil,
			nil,
		},
		{
			"a keyword argument named min",
			"def f(g, xs):\n    g(min=1)\n    return max(xs)\n",
			nil,
			nil,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the mutants of the file are listed
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each call of the builtin min or max calls the other one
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

func TestMutantsSpendTheBudgetOnANegation(t *testing.T) {
	// given a not whose expression "not a" is 5 bytes
	files := []sweepcore.SourceFile{{Name: "f.py", Src: []byte("def f(a):\n    return not a\n")}}

	// when the mutants are listed within 5 bytes, then the one mutant is
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(5)); err != nil || len(ms) != 1 {
		t.Fatalf("within 5 bytes: %d mutants, %v; want 1", len(ms), err)
	}

	// and within 4 bytes, the listing stops
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(4)); err == nil {
		t.Fatal("within 4 bytes: no error; want the budget error")
	}
}

func TestMutantsStopBeforeTheirKeysPassTheBudget(t *testing.T) {
	// given one expression with three operators, whose spans are 19, 13 and 7 bytes
	files := []sweepcore.SourceFile{{Name: "gen.py", Src: []byte("def f(a, b):\n    return a and b and a and b\n")}}

	// when the mutants are listed within exactly those 39 bytes, then all three are
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(39)); err != nil || len(ms) != 3 {
		t.Fatalf("within 39 bytes: %d mutants, %v; want 3", len(ms), err)
	}

	// and within one byte less, the listing stops and names the file
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(38)); err == nil || !strings.Contains(err.Error(), "gen.py gives the most") {
		t.Fatalf("within 38 bytes: %v; want the budget error naming gen.py", err)
	}
}

func TestMutantsNegateAWholeCondition(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		keys    []string // nil: not checked
		negated []string
	}{
		{"if", "def f(x):\n    if x:\n        return 1\n    return 0\n", []string{"f: negate | x"}, []string{"def f(x):\n    if not ( x):\n        return 1\n    return 0\n"}},
		{"elif", "def f(a, b):\n    if a:\n        return 1\n    elif b:\n        return 2\n    return 0\n", []string{"f: negate | a", "f: negate | b"}, []string{"def f(a, b):\n    if not ( a):\n        return 1\n    elif b:\n        return 2\n    return 0\n", "def f(a, b):\n    if a:\n        return 1\n    elif not ( b):\n        return 2\n    return 0\n"}},
		{"while", "def f(q):\n    while q:\n        q.pop()\n", []string{"f: negate | q"}, []string{"def f(q):\n    while not ( q):\n        q.pop()\n"}},
		{"a one-line body", "def f(x):\n    if x: return 1\n", []string{"f: negate | x"}, []string{"def f(x):\n    if not ( x): return 1\n"}},
		{"the first line of a file", "if DEBUG:\n    run()\n", nil, []string{"if not ( DEBUG):\n    run()\n"}},
		{"parentheses with no space", "def f(x):\n    if(x):\n        return 1\n", []string{"f: negate | (x)"}, []string{"def f(x):\n    if not ((x)):\n        return 1\n"}},
		{"a backslash after the keyword", "def f(ok):\n    if\\\n            (ok):\n        return 1\n", []string{"f: negate | (ok)"}, []string{"def f(ok):\n    if not (\\\n            (ok)):\n        return 1\n"}},
		{"an assignment expression root, before the mutant inside it", "def f(a, b):\n    if value := a == b:\n        return value\n", []string{"f: negate | value := a == b", "f: == -> != | a == b"}, []string{"def f(a, b):\n    if not ( value := a == b):\n        return value\n"}},
		{"a lambda root", "def f(a, b):\n    if lambda: a == b:\n        return 1\n", nil, []string{"def f(a, b):\n    if not ( lambda: a == b):\n        return 1\n"}},
		{"an f-string root", "def f(a, b):\n    if f\"{a == b}\":\n        return 1\n", nil, []string{"def f(a, b):\n    if not ( f\"{a == b}\"):\n        return 1\n"}},
		{"a conditional expression root", "def f(x, xs, y, z):\n    if x in xs if y else z:\n        return 1\n", nil, []string{"def f(x, xs, y, z):\n    if not ( x in xs if y else z):\n        return 1\n"}},
		{"a member of a min call", "def f(xs):\n    if min(xs).bit_length():\n        return 1\n", []string{"f: negate | min(xs).bit_length()", "f: min -> max | min(xs)"}, []string{"def f(xs):\n    if not ( min(xs).bit_length()):\n        return 1\n"}},

		{"a comparison root", "def f(a, b):\n    if a == b:\n        return 1\n", []string{"f: == -> != | a == b"}, nil},
		{"a comparison inside parentheses", "def f(a, b):\n    if (a == b):\n        return 1\n", []string{"f: == -> != | a == b"}, nil},
		{"a not root", "def f(x):\n    if not x:\n        return 1\n", []string{"f: not -> not not | not x"}, nil},
		{"a not above a comparison", "def f(a, b):\n    if not a == b:\n        return 1\n", nil, nil},
		{"an and root", "def f(a, b):\n    if a and b:\n        return 1\n", []string{"f: and -> or | a and b"}, nil},
		{"a min root", "def f(xs):\n    if min(xs):\n        return 1\n", []string{"f: min -> max | min(xs)"}, nil},
		{"a conditional expression", "def f(a, b, c):\n    x = a if b else c\n    return x\n", nil, nil},
		{"a comprehension filter", "def f(xs):\n    return [v for v in xs if v]\n", nil, nil},
		{"a match guard", "def f(p, y):\n    match p:\n        case 1 if y:\n            return 1\n", nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(c.src)}})
			if err != nil {
				t.Fatal(err)
			}
			if c.keys != nil && !slices.Equal(mutantKeys(got), c.keys) {
				t.Errorf("keys =\n%q\nwant\n%q", mutantKeys(got), c.keys)
			}
			negated := mutatedBy(got, "negate")
			if !slices.Equal(negated, c.negated) {
				t.Errorf("negated =\n%q\nwant\n%q", negated, c.negated)
			}
			for _, file := range negated {
				if strings.Count(file, "\n") != strings.Count(c.src, "\n") {
					t.Errorf("a negated file has other lines:\n%s", file)
				}
				if _, err := lexPython("f.py", []byte(file)); err != nil {
					t.Errorf("a negated file does not lex: %v\n%s", err, file)
				}
			}
		})
	}
}

func TestMutantsSpendTheBudgetOnceForANegatedConditionAndNeverForASkip(t *testing.T) {
	// given a skipped condition a == b (6 bytes, its own mutant) and a negated condition x (1 byte)
	files := []sweepcore.SourceFile{{Name: "f.py", Src: []byte("def f(a, b, x):\n    if a == b:\n        pass\n    if x:\n        pass\n")}}

	// when the mutants are listed within exactly those 7 bytes, then both are
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(7)); err != nil || len(ms) != 2 {
		t.Fatalf("within 7 bytes: %d mutants, %v; want 2", len(ms), err)
	}

	// and within one byte less, the listing stops
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(6)); err == nil {
		t.Fatal("within 6 bytes: no error; want the budget error")
	}
}

func TestMutantsReadAFileThatStopsInsideAStatementHead(t *testing.T) {
	for _, src := range []string{"if", "if x", "if:"} {
		t.Run(src, func(t *testing.T) {
			// when the mutants of a file cut off mid-statement are listed
			ms, err := Mutants([]sweepcore.SourceFile{{Name: "f.py", Src: []byte(src)}})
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
