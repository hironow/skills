package core

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// sourcePart is a piece of a script that is searched on its own: the script
// itself or a command substitution. breaks are the places where one command
// ends and the next starts.
type sourcePart struct {
	at     byteRange
	breaks []uint
}

func sourceParts(src string, file *syntax.File) []sourcePart {
	lifted := liftedSubstitutions(file)
	parts := []sourcePart{{at: byteRange{0, uint(len(src))}, breaks: commandBreaks(file, lifted)}}
	syntax.Walk(file, func(node syntax.Node) bool {
		var stmts []*syntax.Stmt
		switch n := node.(type) {
		case *syntax.CmdSubst:
			stmts = n.Stmts
		case *syntax.ProcSubst:
			stmts = n.Stmts
		}
		if len(stmts) > 0 {
			at := byteRange{stmts[0].Pos().Offset(), min(node.End().Offset(), uint(len(src)))}
			parts = append(parts, sourcePart{at: at, breaks: commandBreaks(node, lifted)})
		}
		return true
	})
	return parts
}

// liftedSubstitutions returns the substitutions whose output is only a value: in
// an assignment, a test or an argument of a command that prints or searches.
// Their text is not part of the command around them.
func liftedSubstitutions(file *syntax.File) map[syntax.Node]bool {
	lifted := map[syntax.Node]bool{}
	lift := func(node syntax.Node) {
		syntax.Walk(node, func(n syntax.Node) bool {
			_, ok := n.(*syntax.CmdSubst)
			if ok {
				lifted[n] = true
			}
			return !ok
		})
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Assign:
			if n.Name != nil {
				lift(n)
			}
		case *syntax.TestClause:
			lift(n)
		case *syntax.CallExpr:
			if len(n.Args) > 0 && (isDataCommand(n.Args[0].Lit()) || isSearchCommand(n.Args[0].Lit()) || n.Args[0].Lit() == "test" || n.Args[0].Lit() == "[") {
				for _, arg := range n.Args[1:] {
					lift(arg)
				}
			}
		}
		return true
	})
	return lifted
}

func commandBreaks(root syntax.Node, lifted map[syntax.Node]bool) []uint {
	var breaks []uint
	syntax.Walk(root, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			if n == root {
				return true
			}
			if !lifted[n] {
				return false
			}
			breaks = append(breaks, n.Pos().Offset(), n.End().Offset())
		case *syntax.Stmt:
			if n.Semicolon.IsValid() {
				breaks = append(breaks, n.Semicolon.Offset())
			}
		case *syntax.BinaryCmd:
			breaks = append(breaks, n.OpPos.Offset())
		case *syntax.CaseItem:
			if n.OpPos.IsValid() {
				breaks = append(breaks, n.OpPos.Offset())
			}
		}
		return true
	})
	slices.Sort(breaks)
	return slices.Compact(breaks)
}

// quotedParts returns the text inside the quotes of a word.
func quotedParts(w *syntax.Word) []byteRange {
	var parts []byteRange
	for _, p := range w.Parts {
		switch q := p.(type) {
		case *syntax.SglQuoted:
			parts = append(parts, byteRange{q.Left.Offset() + 1, q.Right.Offset()})
		case *syntax.DblQuoted:
			parts = append(parts, byteRange{q.Left.Offset() + 1, q.Right.Offset()})
		}
	}
	return parts
}

// linesWithout returns the lines of a script, one command per line, without the
// text in the given ranges.
func (f ScriptFacts) linesWithout(ranges []byteRange) []string {
	ranges = slices.Clone(ranges)
	slices.SortFunc(ranges, func(a, b byteRange) int { return int(a.start) - int(b.start) })
	var lines []string
	for _, part := range f.parts {
		var text strings.Builder
		breaks := part.breaks
		pos := part.at.start
		for _, r := range append(slices.Clip(ranges), byteRange{part.at.end, part.at.end}) {
			if r.start < part.at.start || r.end < pos {
				continue
			}
			stop := min(max(r.start, pos), part.at.end)
			for len(breaks) > 0 && breaks[0] < stop {
				at := max(breaks[0], pos)
				text.WriteString(f.source[pos:at] + "\n")
				pos = at
				breaks = breaks[1:]
			}
			text.WriteString(f.source[pos:stop])
			pos = min(max(r.end, stop), part.at.end)
		}
		lines = append(lines, strings.Split(stripLineContinuations(text.String()), "\n")...)
	}
	return lines
}
