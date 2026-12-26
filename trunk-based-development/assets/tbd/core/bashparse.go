package core

import (
	"bytes"
	"cmp"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const (
	maxGuardLineBytes  = 16384
	maxGuardTotalBytes = 65536
	maxNesting         = 32
	maxReadAgain       = 4
	patFdDup           = `^([0-9]+-?|-)$`
)

func ParseBashScript(src string) ScriptFacts {
	return parseBash(src, false)
}

// parseBash reads a script. Words of code inside the script (isInner) do not
// say where they stand: their offsets belong to another text.
func parseBash(src string, isInner bool) ScriptFacts {
	facts := ScriptFacts{Lines: strings.Split(stripLineContinuations(src), "\n")}
	if exceedsGuardLimit(src) {
		facts.TooLarge = true
		return facts
	}
	if strings.IndexByte(src, 0) >= 0 {
		facts.HasUnseenCode, facts.IsUnparsed = true, true
		return facts
	}
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(src), "")
	if err != nil || file == nil {
		facts.HasUnseenCode, facts.IsUnparsed = true, true
		b := &astBuilder{printer: syntax.NewPrinter(), isInner: true, isReadonly: map[string]bool{}}
		for _, part := range readableParts(parser, src, file, err) {
			b.src = part.src
			facts.Events = append(facts.Events, b.walkStmts(part.file.Stmts)...)
		}
		facts.UnknownNames, facts.sharesFunctions, facts.TooLarge = b.unknownNames, b.sharesFunctions, b.exceedsBraces || b.nestsTooDeep
		return facts
	}
	starts, code := commandStarts(file), blankComments(src)
	facts.Lines = strings.Split(stripLineContinuations(breakLines(code, starts)), "\n")
	facts.CodeLines = buildCodeLines(code, file, starts)
	if !isInner {
		facts.source = code
		facts.parts = sourceParts(src, file)
	}
	b := &astBuilder{src: src, printer: syntax.NewPrinter(), isInner: isInner, isReadonly: map[string]bool{}}
	facts.Events = b.walkStmts(file.Stmts)
	facts.Substitutions = b.substText
	facts.HasUnseenCode = b.hasUnseenCode || hasSubscriptCode(src, file)
	facts.UnknownNames = b.unknownNames
	facts.sharesFunctions = b.sharesFunctions
	facts.TooLarge = b.exceedsBraces || b.nestsTooDeep
	return facts
}

type readablePart struct {
	src  string
	file *syntax.File
}

// readableParts returns what stands in front of an error in a script, and behind
// it. A shell runs the commands in front of an error, and another shell than bash
// can know what looks like an error here.
func readableParts(parser *syntax.Parser, src string, file *syntax.File, err error) []readablePart {
	at := min(errorOffset(err), len(src))
	ends := []int{at}
	if file != nil {
		for _, stmt := range slices.Backward(file.Stmts[max(0, len(file.Stmts)-maxReadAgain):]) {
			ends = append(ends, min(int(stmt.End().Offset()), at), min(int(stmt.Pos().Offset()), at))
		}
	}
	var parts []readablePart
	isPart := func(part string) bool {
		file, err := parser.Parse(strings.NewReader(part), "")
		if err == nil {
			parts = append(parts, readablePart{part, file})
		}
		return err == nil
	}
	for _, end := range ends {
		if isBetweenCommands(src, end) && isPart(src[:end]) {
			break
		}
	}
	rest := src[at:]
	for range maxReadAgain {
		var isMore bool
		if _, rest, isMore = strings.Cut(rest, "\n"); !isMore {
			break
		}
		if isPart(rest) {
			break
		}
	}
	return parts
}

// isBetweenCommands reports whether a command ends in front of a place in a
// script, or starts there.
func isBetweenCommands(src string, at int) bool {
	before, after := strings.TrimRight(src[:at], " \t"), strings.TrimLeft(src[at:], " \t")
	return before == "" || strings.ContainsAny(before[len(before)-1:], "\n;&") || after != "" && strings.ContainsAny(after[:1], "\n;&")
}

func errorOffset(err error) int {
	var wrong syntax.ParseError
	var unsupported syntax.LangError
	switch {
	case errors.As(err, &wrong):
		return int(wrong.Pos.Offset())
	case errors.As(err, &unsupported):
		return int(unsupported.Pos.Offset())
	default:
		return 0
	}
}

// hasSubscriptCode reports whether a quoted text has a command inside the
// subscript of a variable. A shell runs it when it calculates with the text.
func hasSubscriptCode(src string, file *syntax.File) bool {
	reCode := regexp.MustCompile(patSubscriptCode)
	if !strings.Contains(src, "[") || !reCode.MatchString(src) {
		return false
	}
	found := false
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.SglQuoted:
			found = found || regexp.MustCompile(`^[^{]*`+patSubscriptCode).MatchString(n.Value)
		case *syntax.Redirect:
			return n.Hdoc == nil
		case *syntax.Lit:
			found = found || strings.Contains(n.Value, `\`) && reCode.MatchString(n.Value)
		}
		return true
	})
	return found
}

// blankComments returns a script with spaces in the place of its comments.
func blankComments(src string) string {
	if !strings.Contains(src, "#") {
		return src
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true)).Parse(strings.NewReader(src), "")
	if err != nil {
		return src
	}
	text := []byte(src)
	syntax.Walk(file, func(node syntax.Node) bool {
		if c, ok := node.(*syntax.Comment); ok {
			at := text[c.Pos().Offset():min(c.End().Offset(), uint(len(text)))]
			copy(at, bytes.Repeat([]byte(" "), len(at)))
		}
		return true
	})
	return string(text)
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
	substitutions []ScriptEvent
	substText     []string
	hasUnseenCode bool
	maybeDepth    int
	branchDepth   int
	unknownNames  []string

	sharesFunctions bool
	isReadonly      map[string]bool
	isInner         bool
	isInFunction    bool
	namesOnly       bool
	isPattern       bool
	pipeline        int
	pipelines       int
	braceWords      int
	exceedsBraces   bool
	nesting         int
	nestsTooDeep    bool

	fallbackAssigns []Assignment
}

// walkList walks commands that |, && and || join. The parser nests a list to the
// left. The commands of a pipeline share a number, also with the commands of a
// pipeline inside it. In zsh the last one runs in the shell itself.
func (b *astBuilder) walkList(cmd *syntax.BinaryCmd) []ScriptEvent {
	links := listLinks(cmd)
	events := make([]ScriptEvent, 0, 8*len(links))
	for _, link := range links {
		switch link.Op {
		case syntax.AndStmt:
		case syntax.OrStmt:
			events = append(events, ScriptEvent{Kind: EventBranchEnter})
		default:
			events = append(events, ScriptEvent{Kind: EventPipeline}, ScriptEvent{Kind: EventSubshellEnter})
		}
	}
	outer, first := b.pipeline, links[len(links)-1]
	defer func() { b.pipeline = outer }()
	if joinsPipeline(first) {
		if outer == 0 {
			b.pipelines++
			b.pipeline = b.pipelines
		}
		events = append(events, b.maybe(func() []ScriptEvent { return b.walkStmt(first.X) })...)
	} else {
		events = append(events, b.walkStmt(first.X)...)
	}
	successes := 0
	for i, link := range slices.Backward(links) {
		if !joinsPipeline(link) {
			b.pipeline = outer
		}
		switch link.Op {
		case syntax.AndStmt:
			// each command sees what the ones before it did, and behind the
			// list any of them may have been the last
			events = append(events, ScriptEvent{Kind: EventBranchEnter, isAfterSuccess: true})
			events = append(events, b.maybe(func() []ScriptEvent { return b.walkStmt(link.Y) })...)
			if successes++; i > 0 && links[i-1].Op == syntax.AndStmt {
				continue
			}
			for ended := range successes {
				events = append(events, ScriptEvent{Kind: EventBranchExit, isFinal: ended == 0 && b.isFinal(link.Y)})
			}
			successes = 0
		case syntax.OrStmt:
			events = append(events, ScriptEvent{Kind: EventElse})
			events = append(events, b.maybe(func() []ScriptEvent { return b.walkStmt(link.Y) })...)
			events = append(events, ScriptEvent{Kind: EventBranchExit, isFinal: b.isFinal(link.Y)})
		default:
			events = append(events, ScriptEvent{Kind: EventSubshellExit}, ScriptEvent{Kind: EventPipe}, ScriptEvent{Kind: EventBranchEnter})
			events = append(events, b.maybe(func() []ScriptEvent { return b.walkStmt(link.Y) })...)
			events = append(events, ScriptEvent{Kind: EventBranchExit}, ScriptEvent{Kind: EventInputEnd})
		}
	}
	return events
}

func joinsPipeline(link *syntax.BinaryCmd) bool {
	return link.Op != syntax.AndStmt && link.Op != syntax.OrStmt
}

// listLinks returns the operators of a list from the last one to the first one.
func listLinks(cmd *syntax.BinaryCmd) []*syntax.BinaryCmd {
	cmd = leftToRight(cmd)
	links := []*syntax.BinaryCmd{cmd}
	for {
		st := cmd.X
		inner, ok := st.Cmd.(*syntax.BinaryCmd)
		if !ok || len(st.Redirs) > 0 || st.Negated || st.Background || st.Coprocess {
			return links
		}
		cmd = inner
		links = append(links, cmd)
	}
}

// leftToRight returns a list in the order in which the shell reads it. The parser
// takes `a && f() { b; } || c` as `a && (f() { b; } || c)`.
func leftToRight(cmd *syntax.BinaryCmd) *syntax.BinaryCmd {
	var before, last *syntax.Stmt
	var link syntax.BinCmdOperator
	join := func(x *syntax.Stmt, op syntax.BinCmdOperator, y *syntax.Stmt) *syntax.Stmt {
		return &syntax.Stmt{Position: x.Position, Cmd: &syntax.BinaryCmd{Op: op, X: x, Y: y}}
	}
	for i, part := range partsOf(cmd) {
		switch {
		case i == 0:
			last = part.command
		case part.op != syntax.AndStmt && part.op != syntax.OrStmt:
			last = join(last, part.op, part.command)
		case before == nil:
			before, link, last = last, part.op, part.command
		default:
			before, link, last = join(before, link, last), part.op, part.command
		}
	}
	if before != nil {
		last = join(before, link, last)
	}
	return last.Cmd.(*syntax.BinaryCmd)
}

// listPart is a command of a list with the operator in front of it.
type listPart struct {
	op      syntax.BinCmdOperator
	command *syntax.Stmt
}

func partsOf(cmd *syntax.BinaryCmd) []listPart {
	var parts []listPart
	var add func(op syntax.BinCmdOperator, st *syntax.Stmt)
	add = func(op syntax.BinCmdOperator, st *syntax.Stmt) {
		list, isList := st.Cmd.(*syntax.BinaryCmd)
		if fn, ok := st.Cmd.(*syntax.FuncDecl); ok {
			if body, ok := fn.Body.Cmd.(*syntax.BinaryCmd); ok {
				list, isList = liftFunction(fn, body), true
			}
		}
		if !isList || len(st.Redirs) > 0 || st.Negated || st.Background || st.Coprocess {
			parts = append(parts, listPart{op, st})
			return
		}
		add(op, list.X)
		add(list.Op, list.Y)
	}
	add(cmd.Op, cmd.X)
	add(cmd.Op, cmd.Y)
	return parts
}

// isFinal reports whether no command behind a statement runs after it. Outside
// of a function return only prints an error.
func (b *astBuilder) isFinal(st *syntax.Stmt) bool {
	switch cmd := st.Cmd.(type) {
	case *syntax.CallExpr:
		return !st.Background && len(cmd.Args) > 0 && (cmd.Args[0].Lit() == "exit" || cmd.Args[0].Lit() == "return" && b.isInFunction)
	case *syntax.Block:
		return !st.Background && b.areFinal(cmd.Stmts)
	default:
		return false
	}
}

func (b *astBuilder) areFinal(stmts []*syntax.Stmt) bool {
	return len(stmts) > 0 && b.isFinal(stmts[len(stmts)-1])
}

// walkApart walks a command that runs in a process of its own. Its cd and its
// variables do not reach the commands behind it.
func (b *astBuilder) walkApart(st *syntax.Stmt) []ScriptEvent {
	events := []ScriptEvent{{Kind: EventSubshellEnter}}
	events = append(events, b.maybe(func() []ScriptEvent { return b.walkStmt(st) })...)
	return append(events, ScriptEvent{Kind: EventSubshellExit})
}

// maybe walks a part of the script that may not run, or runs in a process of its own.
func (b *astBuilder) maybe(walk func() []ScriptEvent) []ScriptEvent {
	b.maybeDepth++
	b.branchDepth++
	defer func() {
		b.maybeDepth--
		b.branchDepth--
	}()
	return walk()
}

// walkFunctionBody walks code that may not run, but that runs in order when it does.
func (b *astBuilder) walkFunctionBody(body *syntax.Stmt) []ScriptEvent {
	outer, outerFunction := b.branchDepth, b.isInFunction
	defer func() { b.branchDepth, b.isInFunction = outer, outerFunction }()
	return b.maybe(func() []ScriptEvent {
		b.branchDepth, b.isInFunction = 0, true
		return b.walkStmt(body)
	})
}

func (b *astBuilder) walkStmts(stmts []*syntax.Stmt) []ScriptEvent {
	var out []ScriptEvent
	for i, st := range stmts {
		events := b.walkStmt(st)
		if i == 0 {
			out = events
			continue
		}
		out = append(out, events...)
	}
	return out
}

func (b *astBuilder) walkStmt(st *syntax.Stmt) []ScriptEvent {
	if st == nil {
		return nil
	}
	b.nesting++
	defer func() { b.nesting-- }()
	if b.nesting > maxNesting {
		b.nestsTooDeep = true
		return nil
	}
	if st.Background || st.Coprocess {
		apart := *st
		apart.Background, apart.Coprocess = false, false
		return b.walkApart(&apart)
	}
	before := len(b.substitutions)
	redirs := b.convertRedirects(st.Redirs)
	events := b.walkCommand(st, redirs)
	switch st.Cmd.(type) {
	case *syntax.CallExpr, *syntax.DeclClause:
	default:
		if len(redirs) > 0 {
			events = slices.Insert(events, 0, ScriptEvent{Kind: EventInput, Redirects: redirs})
			events = append(events, ScriptEvent{Kind: EventInputEnd})
		}
	}
	if st.Negated {
		events = append(events, ScriptEvent{Kind: EventNegation})
	}
	if len(b.substitutions) == before {
		return events
	}
	return append(b.takeSubstitutions(before), events...)
}

// takeSubstitutions returns the substitutions that were read since before.
// They run ahead of the command whose words hold them.
func (b *astBuilder) takeSubstitutions(before int) []ScriptEvent {
	taken := slices.Clone(b.substitutions[before:])
	b.substitutions = b.substitutions[:before]
	return taken
}

func (b *astBuilder) walkCommand(st *syntax.Stmt, redirs []Redirect) []ScriptEvent {
	var out []ScriptEvent
	switch cmd := st.Cmd.(type) {
	case *syntax.CallExpr:
		assignments := b.convertAssigns(cmd.Assigns)
		for i := range assignments {
			assignments[i].IsMaybe = assignments[i].IsMaybe || len(cmd.Args) > 0
			assignments[i].Replaces = assignments[i].Replaces && len(cmd.Args) == 0
		}
		words := b.convertWords(cmd.Args)
		assignments = append(assignments, b.fallbackAssigns...)
		b.fallbackAssigns = nil
		out = append(out, ScriptEvent{Kind: EventCommand, Words: words, Redirects: redirs, Assignments: assignments, pipeline: b.pipeline, isCertain: b.branchDepth == 0})
	case *syntax.Subshell:
		out = append(out, ScriptEvent{Kind: EventSubshellEnter})
		out = append(out, b.maybe(func() []ScriptEvent { return b.walkStmts(cmd.Stmts) })...)
		out = append(out, ScriptEvent{Kind: EventSubshellExit})
	case *syntax.Block:
		out = append(out, b.walkStmts(cmd.Stmts)...)
	case *syntax.BinaryCmd:
		return b.walkList(cmd)
	case *syntax.IfClause:
		out = append(out, b.walkIf(cmd)...)
	case *syntax.WhileClause:
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.walkLoop(cmd.Cond, cmd.Do))
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	case *syntax.ForClause:
		return b.walkFor(cmd)
	case *syntax.CaseClause:
		b.scanNode(cmd.Word)
		for _, item := range cmd.Items {
			for _, pattern := range item.Patterns {
				b.scanNode(pattern)
			}
			out = append(out, ScriptEvent{Kind: EventBranchEnter})
			out = append(out, b.maybe(func() []ScriptEvent { return b.walkStmts(item.Stmts) })...)
			out = append(out, ScriptEvent{Kind: EventBranchExit, isFinal: b.areFinal(item.Stmts)})
		}
	case *syntax.TimeClause:
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "time"}}})
		out = append(out, b.walkStmt(cmd.Stmt)...)
	case *syntax.DeclClause:
		name := "declare"
		if cmd.Variant != nil {
			name = cmd.Variant.Value
		}
		assignments := b.convertDeclaration(name, cmd.Args)
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: name}}, Redirects: redirs, Assignments: assignments})
	case *syntax.FuncDecl:
		return b.walkFunction(cmd)
	case *syntax.CoprocClause:
		out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "coproc"}}})
		out = append(out, b.walkApart(cmd.Stmt)...)
	case nil:
	default:
		b.scanNode(cmd)
	}
	return out
}

func (b *astBuilder) walkFor(cmd *syntax.ForClause) []ScriptEvent {
	var out []ScriptEvent
	if loop, ok := cmd.Loop.(*syntax.WordIter); ok && loop.Name != nil {
		items := Assignment{Name: loop.Name.Value, EachWord: true}
		for _, w := range loop.Items {
			items.Words = append(items.Words, b.convertWords([]*syntax.Word{w})...)
			items.Replaces = items.Replaces || b.branchDepth == 0 && isLiteral(w)
		}
		if len(loop.Items) == 0 {
			all := Expansion{End: len("$@"), Name: argumentList, Quoted: true, EachField: true, IsPlain: true}
			items.Words = []Word{{Value: "$@", HasExpansion: true, Expansions: []Expansion{all}}}
		}
		out = append(out, ScriptEvent{Kind: EventAssign, Assignments: []Assignment{items}})
	}
	before := len(b.substitutions)
	if _, ok := cmd.Loop.(*syntax.CStyleLoop); ok {
		b.scanNode(cmd.Loop)
	}
	counts := b.takeSubstitutions(before)
	out = append(out, ScriptEvent{Kind: EventBranchEnter})
	loop := b.walkLoop(cmd.Do)
	loop.Body = append(counts, loop.Body...)
	out = append(out, loop)
	out = append(out, ScriptEvent{Kind: EventBranchExit})
	return out
}

func (b *astBuilder) walkFunction(cmd *syntax.FuncDecl) []ScriptEvent {
	var out []ScriptEvent
	if list, ok := cmd.Body.Cmd.(*syntax.BinaryCmd); ok {
		return b.walkList(liftFunction(cmd, list))
	}
	body := b.walkFunctionBody(cmd.Body)
	out = append(out, ScriptEvent{Kind: EventCommand, Words: []Word{{Value: "function"}}})
	if cmd.Name != nil {
		out = append(out, ScriptEvent{Kind: EventDefine, Words: []Word{{Value: cmd.Name.Value}}, Body: body, isCertain: b.branchDepth == 0})
	}
	out = append(out, ScriptEvent{Kind: EventBranchEnter})
	out = append(out, body...)
	out = append(out, ScriptEvent{Kind: EventBranchExit})
	return out
}

// liftFunction parts the body of a function from the commands behind it: the
// parser takes `f() { a; } && b` as a function with the body `{ a; } && b`.
func liftFunction(fn *syntax.FuncDecl, body *syntax.BinaryCmd) *syntax.BinaryCmd {
	list := *body
	inner := *fn
	inner.Body = body.X
	list.X = &syntax.Stmt{Position: body.X.Position, Cmd: &inner}
	return &list
}

// walkLoop keeps the body of a loop together, because each pass sees what the
// pass before it left.
func (b *astBuilder) walkLoop(parts ...[]*syntax.Stmt) ScriptEvent {
	loop := ScriptEvent{Kind: EventLoop}
	for _, stmts := range parts {
		loop.Body = append(loop.Body, b.maybe(func() []ScriptEvent { return b.walkStmts(stmts) })...)
	}
	return loop
}

func (b *astBuilder) convertAssigns(assigns []*syntax.Assign) []Assignment {
	var out []Assignment
	for _, a := range assigns {
		if a.Name == nil {
			out = append(out, b.convertDeclaredWord(a)...)
			continue
		}
		var words []Word
		switch {
		case a.Array != nil:
			for _, elem := range a.Array.Elems {
				b.scanIndex(elem.Index)
				words = append(words, b.convertWords([]*syntax.Word{elem.Value})...)
			}
		case a.Value != nil:
			words = append(words, b.convertWord(a.Value))
		}
		b.scanIndex(a.Index)
		if a.Append || a.Index != nil {
			b.unknownNames = append(b.unknownNames, a.Name.Value)
		}
		out = append(out, Assignment{
			Name: a.Name.Value, Words: words, Appends: a.Append, isList: a.Array != nil, IsMaybe: b.maybeDepth > 0,
			Replaces: b.branchDepth == 0 && a.Index == nil && !a.Naked && !b.isReadonly[a.Name.Value] && !slices.ContainsFunc(words, isComputed),
		})
	}
	return out
}

// scanIndex reads the substitutions in the index of an array.
func (b *astBuilder) scanIndex(index syntax.ArithmExpr) {
	if index != nil {
		b.scanNode(index)
	}
}

// isComputed reports whether a program or an operator makes a part of a word.
func isComputed(w Word) bool {
	return w.HasOtherExpansion || slices.ContainsFunc(w.Expansions, func(e Expansion) bool { return e.isOutput })
}

// convertDeclaredWord reads the assignment in a word such as "D=$X", an
// argument of declare. A name that is computed can be the name of any variable.
func (b *astBuilder) convertDeclaredWord(a *syntax.Assign) []Assignment {
	if a.Value == nil {
		return nil
	}
	w := b.convertWord(a.Value)
	name, value, ok := strings.Cut(w.Value, "=")
	computed := len(w.Expansions) > 0 && w.Expansions[0].Start <= len(name) || w.HasOtherExpansion && !ok
	switch {
	case computed:
		b.unknownNames = append(b.unknownNames, anyName)
		return []Assignment{{Words: []Word{w}, isText: true}}
	case !ok:
		return nil
	case w.HasExpansion:
		b.unknownNames = append(b.unknownNames, name)
		return []Assignment{{Words: []Word{w}, isText: true}}
	}
	return []Assignment{{Name: name, Words: []Word{{Value: value}}, IsMaybe: b.maybeDepth > 0}}
}

// convertDeclaration reads the arguments of declare, local, export and their
// kin. The flags -n, -i, -l, -u and -A change what a variable gives back.
func (b *astBuilder) convertDeclaration(command string, args []*syntax.Assign) []Assignment {
	var valued []*syntax.Assign
	var names []string
	changesValues, locksValues, isReference := false, command == "readonly", false
	for _, a := range args {
		flag := ""
		if a.Name == nil && a.Value != nil {
			flag = a.Value.Lit()
			b.sharesFunctions = b.sharesFunctions || flag == "" || strings.HasPrefix(flag, "-") && strings.Contains(flag, "f")
		}
		changesValues = changesValues || strings.HasPrefix(flag, "-") && strings.ContainsAny(flag, "niluA")
		locksValues = locksValues || strings.HasPrefix(flag, "-") && strings.Contains(flag, "r")
		isReference = isReference || strings.HasPrefix(flag, "-") && strings.Contains(flag, "n") && command != "export"
		if a.Name != nil {
			names = append(names, a.Name.Value)
		}
		if a.Name == nil || !a.Naked || command != "export" && command != "readonly" {
			valued = append(valued, a)
		}
	}
	if changesValues {
		b.unknownNames = append(b.unknownNames, names...)
	}
	assignments := b.convertAssigns(valued)
	for i := range assignments {
		assignments[i].isReference = isReference
	}
	if locksValues {
		for _, name := range names {
			b.isReadonly[name] = true
		}
	}
	return assignments
}

func (b *astBuilder) walkIf(ic *syntax.IfClause) []ScriptEvent {
	out := b.walkStmts(ic.Cond)
	branches := 0
	for {
		out = append(out, ScriptEvent{Kind: EventBranchEnter, isAfterSuccess: true})
		out = append(out, b.maybe(func() []ScriptEvent { return b.walkStmts(ic.Then) })...)
		out = append(out, ScriptEvent{Kind: EventBranchExit, isFinal: b.areFinal(ic.Then)})
		if ic = ic.Else; ic == nil {
			break
		}
		branches++
		out = append(out, ScriptEvent{Kind: EventBranchEnter})
		out = append(out, b.maybe(func() []ScriptEvent { return b.walkStmts(ic.Cond) })...)
	}
	for range branches {
		out = append(out, ScriptEvent{Kind: EventBranchExit})
	}
	return out
}

func (b *astBuilder) convertRedirects(redirs []*syntax.Redirect) []Redirect {
	var out []Redirect
	for _, r := range redirs {
		target := b.convertWord(r.Word)
		isOther := r.N != nil && r.N.Value != "0"
		switch r.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrInOut:
			if isOverwriteMark(r.Word) || r.Op == syntax.RdrInOut && !isOther {
				b.hasUnseenCode = true
			}
			out = append(out, Redirect{Target: target, IsWrite: true, appends: r.Op == syntax.AppOut || r.Op == syntax.AppAll, isErrorOutput: r.N != nil && r.N.Value != "1"})
		case syntax.DplOut:
			if isOverwriteMark(r.Word) {
				b.hasUnseenCode = true
			}
			if target.HasExpansion || !regexp.MustCompile(patFdDup).MatchString(target.Value) {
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
				at := byteRange{r.Hdoc.Pos().Offset(), min(r.Hdoc.End().Offset(), uint(len(b.src)))}
				text := Redirect{Text: heredocText(b.src[at.start:at.end], target.Value, r.Op == syntax.DashHdoc), isOtherInput: isOther}
				if !wordIsQuoted(r.Word) {
					text.Text = unescapeHeredoc(text.Text)
					text.heredoc = b.convertHeredoc(r.Hdoc, r.Op == syntax.DashHdoc)
					text.heredoc.Value = heredocText(text.heredoc.Value, target.Value, false)
				}
				if !b.isInner {
					text.at = at
				}
				out = append(out, text)
			}
		case syntax.RdrIn:
			if code, ok := inputCode(r.Word); ok {
				output := Expansion{End: len("$()"), Name: outputName(b.printStmts(code)), Quoted: true, isOutput: true}
				out = append(out, Redirect{Target: Word{Value: "$()", HasExpansion: true, Expansions: []Expansion{output}}, IsHereString: true})
			} else {
				out = append(out, Redirect{Target: target, isInputFile: true, isOtherInput: isOther})
			}
		case syntax.WordHdoc:
			out = append(out, Redirect{Target: target, Text: target.Value, IsHereString: true, isOtherInput: isOther, at: target.at})
		case syntax.DplIn:
			out = append(out, Redirect{Target: target, isOtherInput: isOther})
		}
	}
	return out
}

// convertHeredoc reads the text that a here-document has when the shell fills in
// its variables.
func (b *astBuilder) convertHeredoc(text *syntax.Word, isDash bool) Word {
	inner := &astBuilder{src: b.src, printer: b.printer, isInner: true, namesOnly: true}
	var buf strings.Builder
	var res Word
	for i, part := range text.Parts {
		if lit, ok := part.(*syntax.Lit); ok {
			value := lit.Value
			if isDash {
				value = trimLineTabs(value, i == 0)
			}
			buf.WriteString(unescapeHeredoc(value))
			continue
		}
		inner.appendWordPart(part, true, &buf, &res)
	}
	res.Value = buf.String()
	return res
}

// heredocText returns the lines of a here-document. The parser can leave the
// closing line and, with <<-, the tabs in front of the lines.
func heredocText(text, delim string, isDash bool) string {
	if isDash {
		text = trimLineTabs(text, true)
	}
	lines := strings.TrimRight(text, "\r\n")
	if start := strings.LastIndexByte(lines, '\n') + 1; strings.TrimLeft(lines[start:], "\t") == delim {
		return text[:start]
	}
	return text
}

func trimLineTabs(text string, startsLine bool) string {
	if startsLine {
		text = strings.TrimLeft(text, "\t")
	}
	return regexp.MustCompile(`\n\t+`).ReplaceAllString(text, "\n")
}

func unescapeHeredoc(text string) string {
	return strings.NewReplacer(`\\`, `\`, `\$`, "$", "\\`", "`", "\\\n", "").Replace(text)
}

// inputCode returns the commands of < <(commands).
func inputCode(w *syntax.Word) ([]*syntax.Stmt, bool) {
	if len(w.Parts) != 1 {
		return nil, false
	}
	p, ok := w.Parts[0].(*syntax.ProcSubst)
	if !ok {
		return nil, false
	}
	return p.Stmts, true
}

// isOverwriteMark reports whether another shell takes the word behind > as a
// part of the operator: >! in zsh, >? in fish.
func isOverwriteMark(target *syntax.Word) bool {
	return target.Lit() == "!" || target.Lit() == "?"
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

// convertWords reads words where the shell expands braces.
func (b *astBuilder) convertWords(args []*syntax.Word) []Word {
	words := make([]Word, 0, len(args))
	for _, arg := range args {
		if arg == nil {
			words = append(words, Word{})
			continue
		}
		expanded, ok := expandBraces(arg, maxBraceWords-b.braceWords)
		b.exceedsBraces = b.exceedsBraces || !ok
		if expanded[0] == arg {
			words = append(words, b.convertWord(arg))
			continue
		}
		b.braceWords += len(expanded)
		for _, w := range expanded {
			if len(w.Parts) > 0 {
				words = append(words, b.convertExpanded(w, arg))
			}
		}
	}
	return words
}

// convertExpanded reads a word that the braces of another word make.
func (b *astBuilder) convertExpanded(w, origin *syntax.Word) Word {
	res := b.convertParts(w.Parts)
	var source bytes.Buffer
	_ = b.printer.Print(&source, w)
	res.Source = source.String()
	if !b.isInner {
		res.at = byteRange{origin.Pos().Offset(), origin.End().Offset()}
		res.quotes = quotedParts(origin)
	}
	return res
}

func (b *astBuilder) convertParts(parts []syntax.WordPart) Word {
	var buf strings.Builder
	var res Word
	for _, p := range parts {
		b.appendWordPart(p, false, &buf, &res)
	}
	res.Value = buf.String()
	return res
}

func (b *astBuilder) convertWord(w *syntax.Word) Word {
	if w == nil {
		return Word{}
	}
	res := b.convertParts(w.Parts)
	if w.Lit() == "[" {
		res = Word{Value: "["}
	}
	if start, end := w.Pos().Offset(), w.End().Offset(); start < end && end <= uint(len(b.src)) {
		res.Source = b.src[start:end]
		if !b.isInner {
			res.at = byteRange{start, end}
			res.quotes = quotedParts(w)
		}
	}
	return res
}

func (b *astBuilder) appendWordPart(part syntax.WordPart, inDbl bool, buf *strings.Builder, res *Word) {
	hadExpansion := res.HasExpansion
	res.HasExpansion = false
	_, isQuoted := part.(*syntax.DblQuoted)
	defer func() {
		res.wasSplit = res.wasSplit || res.HasExpansion && !inDbl && !isQuoted
		res.HasExpansion = res.HasExpansion || hadExpansion
	}()
	switch p := part.(type) {
	case *syntax.Lit:
		switch {
		case b.isPattern && inDbl:
			buf.WriteString(quotePattern(unescapeLit(p.Value, inDbl)))
			return
		case b.isPattern:
			buf.WriteString(p.Value)
			return
		case !inDbl && strings.ContainsAny(p.Value, "$*?[{"):
			res.HasExpansion = true
			res.HasOtherExpansion = true
		}
		buf.WriteString(unescapeLit(p.Value, inDbl))
	case *syntax.SglQuoted:
		value := p.Value
		if p.Dollar {
			value, _, _ = strings.Cut(unescape(value), "\x00")
		}
		if b.isPattern {
			value = quotePattern(value)
		}
		buf.WriteString(value)
	case *syntax.DblQuoted:
		for _, inner := range p.Parts {
			b.appendWordPart(inner, true, buf, res)
		}
	case *syntax.CmdSubst:
		res.HasExpansion = true
		res.HasCmdSubst = true
		output := Expansion{Start: buf.Len(), End: buf.Len() + len("$()"), Quoted: inDbl}
		buf.WriteString("$()")
		name := b.recordStmts(p.Stmts)
		if makesTempFile(p) {
			output.Fallbacks, output.IsPlain = [][]string{{"/tmp/mktemp.txt"}}, true
		} else {
			output.Name, output.isOutput = name, true
		}
		res.Expansions = append(res.Expansions, output)
	case *syntax.ExtGlob:
		res.HasExpansion = true
		res.HasOtherExpansion = true
		buf.WriteString(p.Op.String() + p.Pattern.Value + ")")
	case *syntax.ProcSubst:
		res.HasExpansion = true
		res.HasOtherExpansion = true
		b.recordStmts(p.Stmts)
	case *syntax.ParamExp:
		b.appendParameter(p, inDbl, buf, res)
	case *syntax.ArithmExp:
		appendNumber(inDbl, buf, res)
		b.scanNode(p)
	default:
		res.HasExpansion = true
		res.HasOtherExpansion = true
		res.unknown = append(res.unknown, [2]int{buf.Len(), buf.Len() + 1})
		buf.WriteByte('$')
		b.scanNode(p)
	}
}

// calculated stands for each number that only the run knows.
const calculated = "1000003"

func appendNumber(inDbl bool, buf *strings.Builder, res *Word) {
	res.HasExpansion = true
	start := buf.Len()
	buf.WriteString(calculated)
	res.Expansions = append(res.Expansions, Expansion{Start: start, End: buf.Len(), Fallbacks: [][]string{{calculated}}, Quoted: inDbl, IsPlain: true})
}

// isNumber reports whether an expansion gives a number: ${#x}, $#, $?, $$ or $!.
func isNumber(p *syntax.ParamExp) bool {
	if p.Param == nil || p.Excl {
		return false
	}
	isPlain := p.Exp == nil && p.Slice == nil && p.Repl == nil
	return p.Length || isPlain && slices.Contains([]string{"#", "?", "$", "!"}, p.Param.Value)
}

func (b *astBuilder) appendParameter(p *syntax.ParamExp, inDbl bool, buf *strings.Builder, res *Word) {
	if isNumber(p) {
		appendNumber(inDbl, buf, res)
		b.scanNode(p)
		return
	}
	res.HasExpansion = true
	start := buf.Len()
	buf.WriteByte('$')
	if p.Param != nil {
		buf.WriteString(p.Param.Value)
		eachField := p.Param.Value == "@" || indexText(p) == "@"
		res.wasSplit = res.wasSplit || eachField
		if isIndirect := p.Excl && p.Names == 0 && p.Index == nil; !p.Length && (!p.Excl || isIndirect) {
			operator, isExact := b.convertOperator(p)
			res.Expansions = append(res.Expansions, Expansion{
				Start: start, End: buf.Len(), Name: p.Param.Value, Fallbacks: fallbackTexts(p), Quoted: inDbl,
				EachField: eachField, IsPlain: isPlainExpansion(p, isExact),
				isIndirect: isIndirect, operator: operator, key: b.expansionText(p),
			})
			if p.Exp != nil && (p.Exp.Op == syntax.AssignUnset || p.Exp.Op == syntax.AssignUnsetOrNull) {
				b.unknownNames = append(b.unknownNames, p.Param.Value)
				words := operator.operands
				if values := fallbackTexts(p); values != nil {
					words = []Word{{Value: values[0][0]}}
				}
				b.fallbackAssigns = append(b.fallbackAssigns, Assignment{Name: p.Param.Value, Words: words})
			}
		} else {
			res.unknown = append(res.unknown, [2]int{start, buf.Len()})
		}
	}
	b.scanNode(p)
}

// expansionText returns the source of an expansion that is more than a name.
func (b *astBuilder) expansionText(p *syntax.ParamExp) string {
	start, end := p.Pos().Offset(), p.End().Offset()
	if p.Short || start >= end || end > uint(len(b.src)) {
		return ""
	}
	return b.src[start:end]
}

// isPlainExpansion reports whether only the value of its variable decides what
// an expansion gives: $x, ${x}, ${x:-word}, ${x:?word}, ${a[@]} and ${x%.md}.
func isPlainExpansion(p *syntax.ParamExp, isExact bool) bool {
	if p.Excl || p.Width || p.IsSet || p.Names != 0 || p.Index != nil && indexText(p) != "@" {
		return false
	}
	switch {
	case isExact || p.Exp == nil && p.Slice == nil && p.Repl == nil:
		return true
	case p.Exp == nil:
		return false
	case p.Exp.Op == syntax.ErrorUnset || p.Exp.Op == syntax.ErrorUnsetOrNull:
		return true
	default:
		return fallbackTexts(p) != nil && (p.Exp.Op == syntax.DefaultUnset || p.Exp.Op == syntax.DefaultUnsetOrNull)
	}
}

func indexText(p *syntax.ParamExp) string {
	if w, ok := p.Index.(*syntax.Word); ok {
		return w.Lit()
	}
	return ""
}

// fallbackTexts returns the word of ${name:-word}, ${name:=word} and ${name:+word}.
func fallbackTexts(p *syntax.ParamExp) [][]string {
	if p.Exp == nil || p.Exp.Word == nil {
		return nil
	}
	switch p.Exp.Op {
	case syntax.AlternateUnset, syntax.AlternateUnsetOrNull, syntax.DefaultUnset, syntax.DefaultUnsetOrNull,
		syntax.AssignUnset, syntax.AssignUnsetOrNull:
		if fields := literalFields([]*syntax.Word{p.Exp.Word}); fields != nil {
			return [][]string{fields}
		}
	}
	return nil
}

// makesTempFile reports whether a substitution is mktemp or mktemp -d.
func makesTempFile(cs *syntax.CmdSubst) bool {
	if len(cs.Stmts) != 1 {
		return false
	}
	call, ok := cs.Stmts[0].Cmd.(*syntax.CallExpr)
	return ok && len(call.Args) > 0 && call.Args[0].Lit() == "mktemp" &&
		(len(call.Args) == 1 || len(call.Args) == 2 && call.Args[1].Lit() == "-d")
}

func literalFields(words []*syntax.Word) []string {
	fields := make([]string, 0, len(words))
	for _, w := range words {
		if !isLiteral(w) {
			return nil
		}
		expanded, _ := expandBraces(w, maxBraceWords)
		for _, field := range expanded {
			fields = append(fields, (&astBuilder{}).convertParts(field.Parts).Value)
		}
	}
	return fields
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

// recordStmts records commands that run in a substitution. It returns the name
// under which the judge keeps what they print.
func (b *astBuilder) recordStmts(stmts []*syntax.Stmt) string {
	text := b.printStmts(stmts)
	if b.namesOnly {
		return outputName(text)
	}
	b.substText = append(b.substText, text)
	name := outputName(text)
	b.substitutions = append(b.substitutions, ScriptEvent{Kind: EventSubstitution, Words: []Word{{Value: name}}, Body: b.walkStmts(stmts)})
	return name
}

func (b *astBuilder) printStmts(stmts []*syntax.Stmt) string {
	var buf bytes.Buffer
	_ = b.printer.Print(&buf, &syntax.File{Stmts: stmts})
	return strings.TrimSpace(buf.String())
}

// outputName is no name that a script can give to a variable.
func outputName(code string) string { return "$(" + code + ")" }

func (b *astBuilder) scanNode(node syntax.Node) {
	if node == nil || b.namesOnly {
		return
	}
	syntax.Walk(node, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst:
			b.recordStmts(x.Stmts)
			return false
		case *syntax.ProcSubst:
			b.recordStmts(x.Stmts)
			return false
		case *syntax.LetClause:
			for _, expr := range x.Exprs {
				b.noteCalculated(expr)
			}
		case *syntax.BinaryArithm:
			switch x.Op {
			case syntax.Eql, syntax.Neq, syntax.Leq, syntax.Geq:
			default:
				if strings.HasSuffix(x.Op.String(), "=") {
					b.noteCalculated(x.X)
				}
			}
		case *syntax.UnaryArithm:
			if x.Op == syntax.Inc || x.Op == syntax.Dec {
				b.noteCalculated(x.X)
			}
		}
		return true
	})
}

// noteCalculated records that arithmetic gives a variable its value. The
// expression is its name, or a quoted text that starts with it.
func (b *astBuilder) noteCalculated(expr syntax.ArithmExpr) {
	if w, ok := expr.(*syntax.Word); ok {
		name := regexp.MustCompile(`^[A-Za-z_]\w*`).FindString(b.convertParts(w.Parts).Value)
		b.unknownNames = append(b.unknownNames, cmp.Or(name, anyName))
	}
}

func isLiteral(w *syntax.Word) bool {
	literal := true
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n.(type) {
		case nil, *syntax.Word, *syntax.Lit, *syntax.SglQuoted, *syntax.DblQuoted:
		default:
			literal = false
		}
		return literal
	})
	return literal
}
