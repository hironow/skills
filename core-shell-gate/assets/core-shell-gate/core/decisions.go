package core

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// The kinds of shell decision the list accepts.
const (
	KindSQL      = "sql"
	KindAnchor   = "anchor"
	KindPingpong = "pingpong"
	KindBranch   = "branch"
	KindSwitch   = "switch"
	KindNesting  = "nesting"
)

// Key names a shell decision the way the decision list does: the file, the
// top-level declaration it sits in, the expression on one line, and the kind.
// It holds no line number, so an edit elsewhere in the file does not move it.
type Key struct {
	File string
	Decl string
	Expr string
	Kind string
}

// NewKey builds a key whose fields fit on one line of the list: a backslash,
// TAB, LF, or CR inside a field (a raw string literal can hold them) becomes
// \\, \t, \n, or \r. Escaping the backslash too keeps two different
// expressions from sharing a key.
func NewKey(file, decl, expr, kind string) Key {
	return Key{File: oneLine(file), Decl: oneLine(decl), Expr: oneLine(expr), Kind: kind}
}

func oneLine(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`).Replace(s)
}

// String is the key as the list writes it, TAB-separated without the reason.
func (k Key) String() string {
	return k.File + "\t" + k.Decl + "\t" + k.Expr + "\t" + k.Kind
}

// Listed is one entry of the decision list: a shell decision someone accepted,
// the reason, and the line it sits on.
type Listed struct {
	Key
	Reason string
	Line   int
}

// ParseDecisions reads the decision list: one entry per line,
// file<TAB>declaration<TAB>expression<TAB>kind<TAB>reason. Blank lines and
// lines starting with # are skipped. An entry with no reason, an empty field,
// a TAB inside a field (which shows as a sixth field), or an unknown kind is an
// error: a decision is accepted only with a reason someone wrote down.
func ParseDecisions(text []byte) ([]Listed, error) {
	var out []Listed
	for i, raw := range bytes.Split(text, []byte("\n")) {
		line := strings.TrimSuffix(string(raw), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("decision list line %d: %d TAB-separated fields, want 5 (file, declaration, expression, kind, reason)", i+1, len(fields))
		}
		for j, f := range fields {
			if strings.TrimSpace(f) == "" {
				return nil, fmt.Errorf("decision list line %d: field %d is empty", i+1, j+1)
			}
		}
		switch fields[3] {
		case KindBranch, KindSwitch, KindNesting, KindPingpong, KindSQL, KindAnchor:
		default:
			return nil, fmt.Errorf("decision list line %d: kind %q, want %s, %s, %s, %s, %s, or %s", i+1, fields[3], KindBranch, KindSwitch, KindNesting, KindPingpong, KindSQL, KindAnchor)
		}
		out = append(out, Listed{
			Key:    Key{File: fields[0], Decl: fields[1], Expr: fields[2], Kind: fields[3]},
			Reason: fields[4],
			Line:   i + 1,
		})
	}
	return out, nil
}

// ProblemKind says how the decisions found and the list disagree.
type ProblemKind int

const (
	// Unlisted: the shell makes a decision the list does not name.
	Unlisted ProblemKind = iota + 1
	// Gone: the list names a key no decision has any more (it moved to the
	// core, or the code changed). The entry is stale: remove it.
	Gone
	// CountMismatch: the key is found, but not as many times as it is listed.
	CountMismatch
)

func (k ProblemKind) String() string {
	switch k {
	case Unlisted:
		return "is a shell decision and is not listed"
	case Gone:
		return "is listed but no such decision exists"
	case CountMismatch:
		return "appears a different number of times than it is listed"
	}
	return fmt.Sprintf("ProblemKind(%d)", int(k))
}

// Problem is one disagreement between the decisions found and the list, for
// one key.
type Problem struct {
	Kind   ProblemKind
	Key    Key
	Listed int
	Found  int
}

// Compare holds the decisions found to the list, key by key, as multisets: a
// key listed twice must be found twice. The problems come sorted by key.
func Compare(found []Key, listed []Listed) []Problem {
	finds := map[Key]int{}
	for _, k := range found {
		finds[k]++
	}
	lists := map[Key]int{}
	for _, l := range listed {
		lists[l.Key]++
	}
	var out []Problem
	for k, f := range finds {
		if lists[k] == 0 {
			out = append(out, Problem{Kind: Unlisted, Key: k, Found: f})
		}
	}
	for k, l := range lists {
		switch f := finds[k]; {
		case f == 0:
			out = append(out, Problem{Kind: Gone, Key: k, Listed: l})
		case f != l:
			out = append(out, Problem{Kind: CountMismatch, Key: k, Listed: l, Found: f})
		}
	}
	slices.SortFunc(out, func(a, b Problem) int {
		return cmp.Or(
			cmp.Compare(a.Key.File, b.Key.File),
			cmp.Compare(a.Key.Decl, b.Key.Decl),
			cmp.Compare(a.Key.Expr, b.Key.Expr),
			cmp.Compare(a.Key.Kind, b.Key.Kind),
		)
	})
	return out
}
