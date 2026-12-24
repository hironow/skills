package core

import (
	"bytes"
	"regexp"
	"slices"
	"sort"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const (
	maxGuardLineBytes  = 16384
	maxGuardTotalBytes = 65536
	patFdDup           = `^([0-9]+-?|-)$`
)

func ParseBashScript(src string) ScriptFacts {
	facts := ScriptFacts{Lines: strings.Split(stripLineContinuations(src), "\n")}
	if exceedsGuardLimit(src) {
		facts.TooLarge = true
		return facts
	}
	if strings.IndexByte(src, 0) >= 0 {
		facts.HasUnseenCode = true
		return facts
	}
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(src), "")
	if err != nil || file == nil {
		facts.HasUnseenCode = true
		if err != nil && strings.Contains(err.Error(), "reached EOF without closing quote") {
			facts.UnclosedQuote = true
		}
		return facts
	}
	starts := commandStarts(file)
	facts.Lines = strings.Split(stripLineContinuations(breakLines(src, starts)), "\n")
	facts.CodeLines = buildCodeLines(src, file, starts)
	b := &astBuilder{src: src, printer: syntax.NewPrinter()}
	facts.Events = b.walkStmts(file.Stmts)
	facts.SubstEvents = b.substEvents
	facts.Substitutions = b.substText
	facts.HasUnseenCode = b.hasUnseenCode
	return facts
}

func exceedsGuardLimit(src string) bool {
	if len(src) > maxGuardTotalBytes {
		return true
	}
	total := 0
	for line := range strings.SplitSeq(src, "\n") {
		if len(line) > maxGuardLineBytes {
			return true
		}
		total += len(line)
		if total > maxGuardTotalBytes {
			return true
		}
	}
	return false
}

type byteRange struct {
	start uint
	end   uint
}

// commandStarts returns, in order, the offset of each operator that ends one
// command and starts the next. Command substitutions count as part of a word.
func commandStarts(file *syntax.File) []uint {
	var starts []uint
	syntax.Walk(file, func(node syntax.Node) bool {
		var operator syntax.Pos
		switch n := node.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.Stmt:
			operator = n.Semicolon
		case *syntax.BinaryCmd:
			operator = n.OpPos
		case *syntax.CaseItem:
			operator = n.OpPos
		}
		if operator.IsValid() {
			starts = append(starts, operator.Offset())
		}
		return true
	})
	slices.Sort(starts)
	return starts
}

func breakLines(src string, starts []uint) string {
	var out strings.Builder
	var pos uint
	for _, start := range starts {
		out.WriteString(src[pos:start])
		out.WriteByte('\n')
		pos = start
	}
	out.WriteString(src[pos:])
	return out.String()
}

func buildCodeLines(src string, file *syntax.File, starts []uint) []string {
	var ranges []byteRange
	for _, start := range starts {
		ranges = append(ranges, byteRange{start, start})
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.SglQuoted:
			if n.Left.IsValid() && n.Right.IsValid() && n.Right.Offset() > n.Left.Offset()+1 {
				ranges = append(ranges, byteRange{n.Left.Offset() + 1, n.Right.Offset()})
			}
			return false
		case *syntax.DblQuoted:
			if n.Left.IsValid() && n.Right.IsValid() && n.Right.Offset() > n.Left.Offset()+1 {
				ranges = append(ranges, byteRange{n.Left.Offset() + 1, n.Right.Offset()})
			}
			return false
		case *syntax.Redirect:
			if n.Hdoc != nil && n.Hdoc.Pos().IsValid() && n.Hdoc.End().IsValid() {
				ranges = append(ranges, byteRange{n.Hdoc.Pos().Offset(), n.Hdoc.End().Offset()})
			}
		}
		return true
	})
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	n := uint(len(src))
	var out strings.Builder
	out.Grow(len(src))
	var pos uint
	for _, r := range ranges {
		if r.start > n {
			break
		}
		if r.start > pos {
			out.WriteString(src[pos:r.start])
		}
		if r.start == r.end {
			out.WriteByte('\n')
		}
		end := min(r.end, n)
		if end > pos {
			for i := max(pos, r.start); i < end; i++ {
				if src[i] == '\n' {
					out.WriteByte('\n')
				}
			}
			pos = end
		}
	}
	if pos < n {
		out.WriteString(src[pos:])
	}
	return strings.Split(out.String(), "\n")
}

type astBuilder struct {
	src           string
	printer       *syntax.Printer
	substEvents   [][]ScriptEvent
	substText     []string
	hasUnseenCode bool
}

func (b *astBuilder) walkStmts(stmts []*syntax.Stmt) []ScriptEvent {
	var out []ScriptEvent
	for _, st := range stmts {
		out = append(out, b.walkStmt(st)...)
	}
	return out
}

func (b *astBuilder) walkStmt(st *syntax.Stmt) []ScriptEvent {
	if st == nil {
		return nil
	}
	var out []ScriptEvent
	redirs := b.convertRedirects(st.Redirs)
	switch st.Cmd.(type) {
	case *syntax.CallExpr, *syntax.DeclClause:
	default:
		if len(redirs) > 0 {
			out = append(out, ScriptEvent{Kind: EventCommand, Redirects: redirs})
		}
	}
	switch cmd := st.Cmd.(type) {
	case *syntax.CallExpr:
		for _, a := range cmd.Assigns {
			b.scanNode(a)
		}
		words := make([]Word, 0, len(cmd.Args))
		for _, arg := range cmd.Args {
			words = append(words, b.convertWord(arg))
		}
		out = append(out, ScriptEvent{Kind: EventCommand, Words: words, Redirects: redirs})
	case *syntax.Subshell:
		out = append(out, ScriptEvent{Kind: EventSubshellEnter})
		out = append(out, b.walkStmts(cmd.Stmts)...)
		out = append(out, ScriptEvent{Kind: EventSubshellExit})
	case *syntax.Block:
		out = append(out, b.walkStmts(cmd.Stmts)...)
	case *syntax.BinaryCmd:
		out = append(out, b.walkStmt(cmd.X)...)
		out = append(out, b.walkStmt(cmd.Y)...)
	case *syntax.IfClause:
		out = append(out, b.walkIf(cmd)...)
	case *syntax.WhileClause:
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.walkStmts(cmd.Cond)...)
		out = append(out, b.walkStmts(cmd.Do)...)
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	case *syntax.ForClause:
		b.scanNode(cmd.Loop)
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.walkStmts(cmd.Do)...)
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	case *syntax.CaseClause:
		b.scanNode(cmd.Word)
		for _, item := range cmd.Items {
			out = append(out, ScriptEvent{Kind: EventBranchEnter})
			out = append(out, b.walkStmts(item.Stmts)...)
			out = append(out, ScriptEvent{Kind: EventBranchExit})
		}
	case *syntax.TimeClause:
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "time"}}})
		out = append(out, b.walkStmt(cmd.Stmt)...)
	case *syntax.DeclClause:
		for _, a := range cmd.Args {
			b.scanNode(a)
		}
		name := "declare"
		if cmd.Variant != nil {
			name = cmd.Variant.Value
		}
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: name}}, Redirects: redirs})
	case *syntax.FuncDecl:
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "function"}}})
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.walkStmt(cmd.Body)...)
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	case *syntax.CoprocClause:
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "coproc"}}})
		out = append(out, ScriptEvent{Kind: EventSubshellEnter})
		out = append(out, b.walkStmt(cmd.Stmt)...)
		out = append(out, ScriptEvent{Kind: EventSubshellExit})
	case nil:
	default:
		b.scanNode(cmd)
	}
	return out
}

func (b *astBuilder) walkIf(ic *syntax.IfClause) []ScriptEvent {
	var out []ScriptEvent
	out = append(out, b.walkStmts(ic.Cond)...)
	out = append(out, ScriptEvent{Kind: EventBranchEnter})
	out = append(out, b.walkStmts(ic.Then)...)
	out = append(out, ScriptEvent{Kind: EventBranchExit})
	if ic.Else != nil {
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.walkIf(ic.Else)...)
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	}
	return out
}

func (b *astBuilder) convertRedirects(redirs []*syntax.Redirect) []Redirect {
	reFdDup := regexp.MustCompile(patFdDup)
	var out []Redirect
	for _, r := range redirs {
		target := b.convertWord(r.Word)
		switch r.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrInOut:
			if !target.HasExpansion && !wordIsQuoted(r.Word) && target.Value == "!" {
				b.hasUnseenCode = true
			}
			out = append(out, Redirect{Target: target, IsWrite: true})
		case syntax.DplOut:
			if !target.HasExpansion && !wordIsQuoted(r.Word) && target.Value == "!" {
				b.hasUnseenCode = true
			}
			if target.HasExpansion || !reFdDup.MatchString(target.Value) {
				out = append(out, Redirect{Target: target, IsWrite: true})
			}
		case syntax.Hdoc, syntax.DashHdoc:
			if !b.heredocClosed(r, target.Value) {
				b.hasUnseenCode = true
			}
			if !wordIsQuoted(r.Word) && r.Hdoc != nil {
				if containsCmdSubst(r.Hdoc) {
					b.hasUnseenCode = true
				}
				b.scanNode(r.Hdoc)
			}
			if r.Hdoc != nil {
				out = append(out, Redirect{Text: b.src[r.Hdoc.Pos().Offset():min(int(r.Hdoc.End().Offset()), len(b.src))]})
			}
		case syntax.WordHdoc:
			out = append(out, Redirect{Text: target.Value})
		}
	}
	return out
}

func (b *astBuilder) heredocClosed(r *syntax.Redirect, delim string) bool {
	if delim == "" {
		return false
	}
	matches := func(line string) bool {
		if r.Op == syntax.DashHdoc {
			line = strings.TrimLeft(line, "\t")
		}
		return line == delim
	}
	if r.Hdoc != nil && r.Hdoc.End().IsValid() {
		end := min(int(r.Hdoc.End().Offset()), len(b.src))
		trimmed := strings.TrimSuffix(strings.TrimSuffix(b.src[:end], "\n"), "\r")
		lastLine := trimmed[strings.LastIndexByte(trimmed, '\n')+1:]
		if matches(lastLine) {
			return true
		}
		if end < len(b.src) {
			nextLine, _, _ := strings.Cut(b.src[end:], "\n")
			return matches(strings.TrimSuffix(nextLine, "\r"))
		}
		return false
	}
	if r.Word == nil || !r.Word.End().IsValid() {
		return false
	}
	start := int(r.Word.End().Offset())
	if start >= len(b.src) {
		return false
	}
	_, afterNL, ok := strings.Cut(b.src[start:], "\n")
	if !ok {
		return false
	}
	for line := range strings.SplitSeq(afterNL, "\n") {
		if matches(strings.TrimSuffix(line, "\r")) {
			return true
		}
	}
	return false
}

func wordIsQuoted(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	for _, p := range w.Parts {
		switch v := p.(type) {
		case *syntax.SglQuoted, *syntax.DblQuoted:
			return true
		case *syntax.Lit:
			if strings.ContainsRune(v.Value, '\\') {
				return true
			}
		}
	}
	return false
}

func containsCmdSubst(node syntax.Node) bool {
	found := false
	syntax.Walk(node, func(n syntax.Node) bool {
		if found {
			return false
		}
		switch n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			found = true
			return false
		}
		return true
	})
	return found
}

func (b *astBuilder) convertWord(w *syntax.Word) Word {
	if w == nil {
		return Word{}
	}
	var buf strings.Builder
	var res Word
	for _, p := range w.Parts {
		b.appendWordPart(p, false, &buf, &res)
	}
	res.Value = buf.String()
	if start, end := int(w.Pos().Offset()), int(w.End().Offset()); start < end && end <= len(b.src) {
		res.Source = b.src[start:end]
	}
	return res
}

func (b *astBuilder) appendWordPart(part syntax.WordPart, inDbl bool, buf *strings.Builder, res *Word) {
	switch p := part.(type) {
	case *syntax.Lit:
		if !inDbl && strings.ContainsAny(p.Value, "$*?[{") {
			res.HasExpansion = true
		}
		buf.WriteString(unescapeLit(p.Value, inDbl))
	case *syntax.SglQuoted:
		buf.WriteString(p.Value)
	case *syntax.DblQuoted:
		for _, inner := range p.Parts {
			b.appendWordPart(inner, true, buf, res)
		}
	case *syntax.CmdSubst:
		res.HasExpansion = true
		res.HasCmdSubst = true
		b.recordCmdSubst(p)
		buf.WriteString("$()")
	case *syntax.ProcSubst:
		res.HasExpansion = true
		b.recordStmts(p.Stmts)
	case *syntax.ParamExp:
		res.HasExpansion = true
		buf.WriteByte('$')
		if p.Param != nil {
			buf.WriteString(p.Param.Value)
		}
		b.scanNode(p)
	case *syntax.ArithmExp:
		res.HasExpansion = true
		b.scanNode(p)
	case *syntax.ExtGlob, *syntax.BraceExp:
		res.HasExpansion = true
		b.scanNode(p)
	default:
		res.HasExpansion = true
		b.scanNode(p)
	}
}

func unescapeLit(s string, inDbl bool) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var buf strings.Builder
	buf.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			next := s[i+1]
			if !inDbl || next == '$' || next == '`' || next == '"' || next == '\\' || next == '\n' {
				if next != '\n' {
					buf.WriteByte(next)
				}
				i++
				continue
			}
		}
		buf.WriteByte(s[i])
	}
	return buf.String()
}

func (b *astBuilder) recordCmdSubst(cs *syntax.CmdSubst) {
	b.recordStmts(cs.Stmts)
}

func (b *astBuilder) recordStmts(stmts []*syntax.Stmt) {
	var buf bytes.Buffer
	_ = b.printer.Print(&buf, &syntax.File{Stmts: stmts})
	b.substText = append(b.substText, strings.TrimSpace(buf.String()))
	b.substEvents = append(b.substEvents, b.walkStmts(stmts))
}

func (b *astBuilder) scanNode(node syntax.Node) {
	if node == nil {
		return
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			b.recordCmdSubst(x)
			return false
		case *syntax.ProcSubst:
			b.recordStmts(x.Stmts)
			return false
		}
		return true
	})
}
