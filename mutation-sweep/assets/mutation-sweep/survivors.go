package main

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Expected is one entry of the survivor list: a mutant the tests are known
// not to catch, and the reason that is acceptable. Line is where the entry
// sits in the list.
type Expected struct {
	Key
	Reason string
	Line   int
}

// ProblemKind says how the survivors and the list disagree.
type ProblemKind int

const (
	// Unlisted: a mutant survived and the list does not name it.
	Unlisted ProblemKind = iota + 1
	// NowCaught: the list names a mutant that exists and every copy of it is
	// caught now. The entry is stale: remove it.
	NowCaught
	// Gone: the list names a key no mutant has any more (the code moved).
	Gone
	// CountMismatch: the key survives, but not as many times as it is listed.
	CountMismatch
)

func (k ProblemKind) String() string {
	switch k {
	case Unlisted:
		return "survived and is not listed"
	case NowCaught:
		return "is listed but the tests now catch it"
	case Gone:
		return "is listed but no such mutant exists"
	case CountMismatch:
		return "survives a different number of times than it is listed"
	}
	return fmt.Sprintf("ProblemKind(%d)", int(k))
}

// Problem is one disagreement between the survivors and the list, for one key.
type Problem struct {
	Kind     ProblemKind
	Key      Key
	Listed   int
	Survived int
}

// ParseSurvivors reads the survivor list: one entry per line,
// file<TAB>declaration<TAB>expression<TAB>operator<TAB>reason. Blank lines and
// lines starting with # are skipped. An entry with no reason, an empty key
// field, or a TAB inside a field (which shows as a sixth field) is an error:
// a survivor is accepted only with a reason someone wrote down.
func ParseSurvivors(text []byte) ([]Expected, error) {
	var out []Expected
	for i, raw := range bytes.Split(text, []byte("\n")) {
		line := strings.TrimSuffix(string(raw), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("survivor list line %d: %d TAB-separated fields, want 5 (file, declaration, expression, operator, reason)", i+1, len(fields))
		}
		for j, f := range fields {
			if strings.TrimSpace(f) == "" {
				return nil, fmt.Errorf("survivor list line %d: field %d is empty", i+1, j+1)
			}
		}
		out = append(out, Expected{
			Key:    Key{File: fields[0], Decl: fields[1], Expr: fields[2], Operator: fields[3]},
			Reason: fields[4],
			Line:   i + 1,
		})
	}
	return out, nil
}

// Compare holds the survivors to the list, key by key, as multisets: a key
// listed twice must survive twice. all is the key of every mutant, so a listed
// key that no longer exists is told apart from one the tests now catch. The
// problems come sorted by key.
//
// Two mutants with the same key are the same expression flipped the same way
// in the same declaration; the multiset cannot tell which of the two survived.
func Compare(all, survived []Key, expected []Expected) []Problem {
	count := func(keys []Key) map[Key]int {
		m := map[Key]int{}
		for _, k := range keys {
			m[k]++
		}
		return m
	}
	exists, survives := count(all), count(survived)
	listed := map[Key]int{}
	for _, e := range expected {
		listed[e.Key]++
	}
	var out []Problem
	for k, s := range survives {
		if listed[k] == 0 {
			out = append(out, Problem{Kind: Unlisted, Key: k, Survived: s})
		}
	}
	for k, l := range listed {
		s := survives[k]
		switch {
		case exists[k] == 0:
			out = append(out, Problem{Kind: Gone, Key: k, Listed: l})
		case s == 0:
			out = append(out, Problem{Kind: NowCaught, Key: k, Listed: l})
		case s != l:
			out = append(out, Problem{Kind: CountMismatch, Key: k, Listed: l, Survived: s})
		}
	}
	slices.SortFunc(out, func(a, b Problem) int {
		return cmp.Or(
			cmp.Compare(a.Key.File, b.Key.File),
			cmp.Compare(a.Key.Decl, b.Key.Decl),
			cmp.Compare(a.Key.Expr, b.Key.Expr),
			cmp.Compare(a.Key.Operator, b.Key.Operator),
		)
	})
	return out
}
