package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

type GuardDecisionKind string

const (
	DecisionAllow GuardDecisionKind = "allow"
	DecisionBlock GuardDecisionKind = "block"
	DecisionAsk   GuardDecisionKind = "ask"
)

const guardrailChangeReason = "TBD のガードレール（hooks / .tbd / workflows / .claude）を変更しようとしている。人が確認する"

type GuardDecision struct {
	Kind       GuardDecisionKind
	Checkpoint string
	Reason     string
}

type Word struct {
	Value             string
	Source            string
	HasExpansion      bool
	HasCmdSubst       bool
	HasOtherExpansion bool
	Expansions        []Expansion
	wasFilled         bool
	wasSplit          bool
	at                byteRange
	quotes            []byteRange
}

type Redirect struct {
	Target       Word
	IsWrite      bool
	Text         string
	IsHereString bool
	at           byteRange
}

type EventKind int

const (
	EventCommand EventKind = iota
	EventSubshellEnter
	EventSubshellExit
	EventBranchEnter
	EventBranchExit
	EventAssign
	EventDefine
	EventLoop
	EventSubstitution
	EventInput
	EventInputEnd
)

type ScriptEvent struct {
	Kind        EventKind
	Words       []Word
	Redirects   []Redirect
	Assignments []Assignment
	Body        []ScriptEvent
	pipeline    int
	isCertain   bool
	isProgram   bool
}

type ScriptFacts struct {
	Lines         []string
	CodeLines     []string
	Substitutions []string
	Events        []ScriptEvent
	HasUnseenCode bool
	UnknownNames  []string
	UnclosedQuote bool
	TooLarge      bool
	source        string
	parts         []sourcePart
}

type RemoteBranchKey struct {
	Dir  string
	Name string
}

type GuardInput struct {
	GOOS           string
	ToolName       string
	RawInput       string
	Command        string
	CWD            string
	FilePath       string
	Script         ScriptFacts
	DotGitDirs     map[string]bool
	RemoteBranches map[RemoteBranchKey]string
}

type GuardLookups struct {
	Dirs           []string
	RemoteBranches []RemoteBranchKey
}

const (
	patAssignment       = `^[A-Za-z_][A-Za-z0-9_]*\+?=`
	patBranchKeeps      = `^(-[a-zA-Z]*[dDmMlaru]|--(delete|move|list|all|remotes|show-current|set-upstream-to|unset-upstream|edit-description|contains|no-contains|merged|no-merged|points-at)(=|$))`
	patCheckoutCreates  = `^(-[a-zA-Z]*[bBt]|--(orphan|track)(=|$))`
	patSwitchCreates    = `^(-[a-zA-Z]*[cCt]|--(force-)?create(=|$)|--(orphan|track)(=|$))`
	patPushForces       = `^(--force$|--force-w[a-z-]*(=|$)|-[46dnquv]*f[46dfnquv]*(o|\$|$))`
	patPushValue        = `^(-[46dfnquv]*o|--(push-option|repo|receive-pack|exec|recurse-submodules))$`
	patCommitSkips      = `^-[aeiopqsvz]*n`
	patCommitValue      = `^(-[aeinopqsvz]*[mFcCt]|--(message|file|author|date|template|reedit-message|reuse-message|fixup|squash|trailer|cleanup|pathspec-from-file))$`
	patHooksPathKey     = `^(?i:core\.hooksPath)`
	patConfigValue      = `^(-f|--(file|blob|type|default|comment|value|url))$`
	patConfigWrites     = `^(-e|--(edit|unset|unset-all|add|replace-all|(remove|rename)-section))$`
	patConfigCommands   = `^(get|set|unset|list|edit|(remove|rename)-section)$`
	patConfigSections   = `^--(rem|ren)[a-z-]*$`
	patGhValue          = `^(-R|--repo)$`
	patWorktreeNoBranch = `^(--detach|-[fq]*d[dfq]*)$`
	patWorktreeValue    = `^(-[fq]*[bB]|--reason)$`
)

func isDataCommand(name string) bool {
	switch name {
	case "cat", "tee", "echo", "printf", "mkdir", "ls", "wc", "head", "tail", "cd", "pwd", "true":
		return true
	default:
		return false
	}
}

func isSearchCommand(name string) bool {
	switch name {
	case "grep", "egrep", "fgrep", "rg":
		return true
	default:
		return false
	}
}

func hasNUL(values ...string) bool {
	for _, v := range values {
		if strings.IndexByte(v, 0) >= 0 {
			return true
		}
	}
	return false
}

func ResolveGuardLookups(in GuardInput) GuardLookups {
	if hasNUL(in.Command, in.FilePath, in.CWD) {
		return GuardLookups{}
	}
	s := newEvalState(in, true)
	switch {
	case in.ToolName == "Bash":
		s.initCWD(in.CWD)
		s.walkScript(in.Script)
	case isEditTool(in.ToolName):
		addAncestorDirs(in.GOOS, s.seenDirs, resolvePath(in.GOOS, "", in.FilePath))
	}
	dirs := make([]string, 0, len(s.seenDirs))
	for d := range s.seenDirs {
		dirs = append(dirs, d)
	}
	return GuardLookups{Dirs: dirs, RemoteBranches: s.wantRemotes}
}

func DecideGuard(in GuardInput) GuardDecision {
	if hasNUL(in.Command, in.FilePath, in.CWD) {
		return blockDecision("入力に NUL バイトが含まれている")
	}
	switch {
	case in.ToolName == "Bash":
		return decideBash(in)
	case strings.HasPrefix(in.ToolName, "mcp__"):
		if regexp.MustCompile(patHumanComment).MatchString(in.RawInput) {
			return humanBlock("guard-approve", "/tbd approve・freeze・designate・unfreeze は人が GitHub に書く。エージェントは書かない")
		}
		return GuardDecision{Kind: DecisionAllow}
	case isEditTool(in.ToolName):
		resolved := resolvePath(in.GOOS, "", in.FilePath)
		if newGuardPaths(in.GOOS, in.DotGitDirs).isGuardPath(resolved) {
			return askDecision("TBD のガードレール（" + in.FilePath + "）を変更しようとしている。人が確認し、コミットには人が Reviewed-by: を付ける")
		}
		return GuardDecision{Kind: DecisionAllow}
	default:
		return GuardDecision{Kind: DecisionAllow}
	}
}

func isEditTool(name string) bool {
	switch name {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return true
	default:
		return false
	}
}

func decideBash(in GuardInput) GuardDecision {
	s := newEvalState(in, false)
	s.initCWD(in.CWD)
	s.walkScript(in.Script)

	lines := slices.Concat(in.Script.Lines, in.Script.Substitutions)
	for _, l := range s.commandLines {
		lines = append(lines, strings.Split(stripLineContinuations(l), "\n")...)
	}
	s.targetUnresolved = s.targetUnresolved || s.usesUnknownNames()
	if s.onlyDataCommands(in.Script) {
		lines = in.Script.CodeLines
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	if d, matched := checkLinePolicies(lines, s.gitFacts); matched {
		return d
	}
	if s.writesGuardrail {
		return askDecision(guardrailChangeReason)
	}
	if s.runsUnseenCode || s.targetUnresolved || in.Script.TooLarge {
		if s.visitsGuardrail || s.mentionsGuardPath(in.Command) {
			return askDecision(guardrailChangeReason)
		}
	}
	if (s.exceedsLimit || in.Script.TooLarge) && mentionsGit(in.Command) {
		return askDecision("コマンドが大きすぎて、ガードが最後まで読めない。人が中身を確認する。長い文章はファイルに書いて渡す")
	}
	return GuardDecision{Kind: DecisionAllow}
}

func mentionsGit(command string) bool {
	return regexp.MustCompile(`(?i)\b(git|gh)\b`).MatchString(strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(command))
}

type cwdFrame struct {
	cwd        string
	unresolved bool
	cdCount    int
}

// gitFacts is what the git commands of a script do, read from their arguments.
type gitFacts struct {
	createsBranch    bool
	remoteBranch     string
	skipsHooks       bool
	skipsVerify      bool
	changesHooksPath bool
	opensPR          bool
	forcesPush       bool
	branchesWorktree bool
	fetchesBranch    bool
	merges           bool
	writesCommitText bool
}

type evalState struct {
	gitFacts
	guardPaths
	humanText        *regexp.Regexp
	remoteBranches   map[RemoteBranchKey]string
	collectOnly      bool
	seenDirs         map[string]bool
	seenRemotes      map[RemoteBranchKey]bool
	wantRemotes      []RemoteBranchKey
	cwd              string
	cwdUnresolved    bool
	cdCount          int
	runsUnseenCode   bool
	exceedsLimit     bool
	targetUnresolved bool
	visitsGuardrail  bool
	writesGuardrail  bool
	writesNonData    bool
	commands         []string
	commandLines     []string
	readsCode        bool
	readsPatch       bool
	texts            []string
	codeDepth        int
	codeBytes        int
	xargsCommands    [][]Word
	mayRunElsewhere  bool
	values           map[string][][]string
	current          map[string][][]string
	journal          []variableChange
	isAnyMoment      bool
	functions        map[string]shellFunction
	activeCalls      []functionCall
	returnDirs       []string
	inputs           []string
	runsOnOtherHost  bool
	aliases          map[string]string
	unknownNames     map[string]bool
	assumedNames     map[string]bool
	ownProcess       int
	traps            [][]Word
}

func newEvalState(in GuardInput, collectOnly bool) *evalState {
	return &evalState{
		guardPaths:     newGuardPaths(in.GOOS, in.DotGitDirs),
		humanText:      regexp.MustCompile(patHumanTrailer + "|" + patHumanComment),
		remoteBranches: in.RemoteBranches,
		collectOnly:    collectOnly,
		seenDirs:       make(map[string]bool),
		seenRemotes:    make(map[RemoteBranchKey]bool),
		values:         make(map[string][][]string),
		current:        make(map[string][][]string),
		functions:      make(map[string]shellFunction),
		aliases:        make(map[string]string),
		unknownNames:   make(map[string]bool),
		assumedNames:   make(map[string]bool),
		runsUnseenCode: in.Script.HasUnseenCode,
	}
}

func (s *evalState) initCWD(cwd string) {
	if cwd == "" {
		return
	}
	s.cwd = resolvePath(s.goos, "", cwd)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, s.cwd+"/")
		return
	}
	if s.isGuardPath(s.cwd + "/") {
		s.visitsGuardrail = true
	}
}

func (s *evalState) onlyDataCommands(sc ScriptFacts) bool {
	if len(s.commands) == 0 || s.runsUnseenCode || sc.TooLarge || sc.UnclosedQuote || s.cwdUnresolved || s.targetUnresolved || s.writesNonData {
		return false
	}
	for _, name := range s.commands {
		if !isDataCommand(name) {
			return false
		}
	}
	return true
}

func (s *evalState) walkEvents(events []ScriptEvent) {
	var subshells []cwdFrame
	var branches []cwdFrame
	var traps, inputs, changes []int
	for _, ev := range events {
		switch ev.Kind {
		case EventCommand:
			s.judgeCommand(ev)
		case EventAssign:
			for _, a := range ev.Assignments {
				s.assign(a)
			}
		case EventDefine:
			s.functions[ev.Words[0].Value] = shellFunction{body: ev.Body}
		case EventLoop:
			s.walkLoop(ev.Body)
		case EventSubstitution:
			s.walkSubstitution(ev.Body)
		case EventInput:
			inputs = append(inputs, len(s.inputs))
			s.judgeCommand(ev)
		case EventInputEnd:
			s.inputs = s.inputs[:inputs[len(inputs)-1]]
			inputs = inputs[:len(inputs)-1]
		case EventSubshellEnter:
			subshells = append(subshells, cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount})
			traps = append(traps, len(s.traps))
			changes = append(changes, len(s.journal))
		case EventSubshellExit:
			if len(subshells) > 0 {
				s.judgeTraps(traps[len(traps)-1])
				traps = traps[:len(traps)-1]
				s.undoChanges(changes[len(changes)-1])
				changes = changes[:len(changes)-1]
				top := subshells[len(subshells)-1]
				subshells = subshells[:len(subshells)-1]
				s.cwd = top.cwd
				s.cwdUnresolved = top.unresolved
			}
		case EventBranchEnter:
			branches = append(branches, cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount})
			changes = append(changes, len(s.journal))
		case EventBranchExit:
			if len(branches) > 0 {
				top := branches[len(branches)-1]
				branches = branches[:len(branches)-1]
				s.joinChanges(changes[len(changes)-1])
				changes = changes[:len(changes)-1]
				if s.cdCount != top.cdCount {
					s.cwdUnresolved = true
				}
			}
		}
	}
}

// walkSubstitution judges code that runs in a copy of the shell.
func (s *evalState) walkSubstitution(body []ScriptEvent) {
	outer, traps, changes := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}, len(s.traps), len(s.journal)
	s.walkEvents(body)
	s.judgeTraps(traps)
	s.undoChanges(changes)
	s.cwd, s.cwdUnresolved, s.cdCount = outer.cwd, outer.unresolved, outer.cdCount
}

func (s *evalState) writeTarget(w Word) {
	if s.runsOnOtherHost {
		return
	}
	if w.HasExpansion || hasExpansionText(w.Value) {
		s.targetUnresolved = true
		return
	}
	target := slashPath(s.goos, w.Value)
	if !isAbsOrTilde(s.goos, target) && s.cwdUnresolved {
		s.targetUnresolved = true
		return
	}
	resolved := resolvePath(s.goos, s.cwd, target)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, resolved)
		return
	}
	if s.isGuardPath(resolved) {
		s.writesGuardrail = true
	}
	if isNonDataPath(s.goos, resolved) {
		s.writesNonData = true
	}
}

func (s *evalState) enterDirectory(w Word) {
	if w.HasExpansion || hasExpansionText(w.Value) {
		s.cwdUnresolved = true
		return
	}
	target := slashPath(s.goos, w.Value)
	if isAbsOrTilde(s.goos, target) {
		s.cwdUnresolved = false
	} else if s.cwdUnresolved {
		return
	}
	s.cwd = resolvePath(s.goos, s.cwd, target)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, s.cwd+"/")
		return
	}
	if s.isGuardPath(s.cwd + "/") {
		s.visitsGuardrail = true
	}
}

func (s *evalState) judgeOnce(ev ScriptEvent) {
	for _, r := range ev.Redirects {
		if r.IsWrite {
			s.writeTarget(r.Target)
		}
		if r.Text != "" && s.codeDepth < maxCodeDepth {
			s.texts = append(s.texts, r.Text)
		}
	}
	idx, wrappers := findCommand(s.goos, ev.Words)
	if code := prefixCode(s.goos, ev.Words, idx); code != nil {
		s.judgeShellCode(code)
	}
	s.assignWords(ev.Words[:min(idx, len(ev.Words))])
	for _, w := range wrappers {
		s.commands = append(s.commands, w.Value)
		if w.HasCmdSubst {
			s.runsUnseenCode = true
		}
	}
	if ev.Kind == EventInput {
		s.inputs = appendTexts(s.inputs, ev.Redirects)
	}
	if idx >= len(ev.Words) {
		return
	}
	cmd := ev.Words[idx]
	s.commands = append(s.commands, cmd.Value)
	if cmd.HasCmdSubst {
		s.runsUnseenCode = true
	}
	args := ev.Words[idx+1:]
	if fn, ok := s.functions[cmd.Value]; ok && !ev.isProgram && !slices.ContainsFunc(wrappers, func(w Word) bool { return w.Value != "time" }) {
		s.callFunction(cmd.Value, fn, args, ev.Redirects)
	}
	name := s.nameCommand(ev.Words[idx:])
	s.noteSetNames(name, args)
	s.noteRead(name, args, ev.Redirects)
	switch name {
	case "git":
		s.judgeGit(args, false)
	case "gh":
		s.judgeGh(args)
	case "sh", "bash", "zsh", "fish", "dash", "ksh":
		s.judgeShell(args)
	case "find":
		s.judgeFind(args)
	case "xargs":
		s.runsUnseenCode = true
		s.judgeXargs(args)
	case "cd", "pushd":
		if movesShell(cmd, wrappers, ev.Words[:idx]) {
			s.changeDirectory(args)
		}
	case "popd":
		if movesShell(cmd, wrappers, ev.Words[:idx]) {
			s.cwdUnresolved = true
			s.cdCount++
		}
	default:
		if !s.judgeFileCommand(name, args) && !s.judgeCodeCommand(name, args, ev.isCertain) {
			s.judgeWriter(name, args)
			s.judgeOperandCommand(name, args)
		}
	}
}

// judgeFileCommand judges a command that writes the files it names.
func (s *evalState) judgeFileCommand(name string, args []Word) bool {
	switch name {
	case "rm", "rmdir", "mv", "chmod", "chown", "chgrp", "truncate", "touch", "tee", "unlink", "shred":
		s.writeAllOperands(args)
	case "cp", "install", "ln":
		flags, _ := splitFlags(args, `^$`)
		if name == "ln" || name == "cp" && (anyLineMatches(flags, `^-[a-zA-Z]*[ls]`) || hasFlag(flags, "--link", "--l") || hasFlag(flags, "--symbolic-link", "--sy")) {
			s.writeAllOperands(args)
		}
		s.writeDestination(args)
	case "dd":
		for _, a := range args {
			if file, ok := strings.CutPrefix(a.Value, "of="); ok {
				s.writeTarget(Word{Value: file, HasExpansion: a.HasExpansion})
			}
		}
	case "sed":
		s.writeInPlaceFiles(args, "ef")
	case "perl":
		s.writeInPlaceFiles(args, "eE")
	default:
		return false
	}
	return true
}

// judgeCodeCommand judges a command that runs a text, or gives another command
// the text or the arguments that it runs.
func (s *evalState) judgeCodeCommand(name string, args []Word, isCertain bool) bool {
	switch name {
	case "eval":
		s.runsUnseenCode = true
		s.noteUnread(args)
		s.unknownNames[anyName] = s.unknownNames[anyName] || slices.ContainsFunc(args, func(w Word) bool { return w.HasExpansion })
		s.judgeCode(joinWords(args, wordValue))
	case "echo":
		s.texts = append(s.texts, echoedText(args))
	case "printf":
		if len(args) > 1 && args[0].Value == "-v" {
			s.addValue(args[1].Value, []string{formatPrintf(wordValues(args[2:]))})
		} else {
			s.texts = append(s.texts, formatPrintf(wordValues(args)))
		}
	case "alias":
		s.defineShellAliases(args)
	case "source", ".":
		s.readsCode = s.readsCode || len(args) > 0 && isProcessSubstitution(args[0])
		s.unknownNames[anyName] = true
	case "set":
		s.setArguments(args, isCertain)
	case "shift":
		s.shiftArguments(args, isCertain)
	case "return":
		s.returnDirs = append(s.returnDirs, s.cwd)
	case "trap":
		code := operands(args)[:min(1, len(operands(args)))]
		s.judgeTrap(code)
		s.traps = append(s.traps, code)
	default:
		return false
	}
	return true
}

// movesShell reports whether the shell itself runs cd, pushd or popd, given the
// words before it. CD, /usr/bin/cd or env cd leaves the shell in its directory,
// and command -v cd only prints what cd is.
func movesShell(cmd Word, wrappers, before []Word) bool {
	for _, w := range wrappers {
		if w.Value != "command" && w.Value != "builtin" {
			return false
		}
	}
	for _, w := range before {
		if strings.HasPrefix(w.Value, "-") && strings.ContainsAny(w.Value, "vV") {
			return false
		}
	}
	return cmd.Value == "cd" || cmd.Value == "pushd" || cmd.Value == "popd"
}

// nameCommand returns the name of the command that words run. When the command
// is spelled another way, the line rules also see the line with that name.
func (s *evalState) nameCommand(words []Word) string {
	name := commandName(s.goos, words[0].Value)
	if words[0].Source != name {
		line := []string{name}
		for _, w := range words[1:] {
			line = append(line, w.Source)
		}
		s.commandLines = append(s.commandLines, strings.Join(line, " "))
	}
	return name
}

func commandName(goos, word string) string {
	name := path.Base(slashPath(goos, word))
	if ignoresCase(goos) {
		name = strings.ToLower(name)
	}
	if goos == "windows" {
		name = strings.TrimSuffix(name, ".exe")
	}
	return name
}

func findCommand(goos string, words []Word) (int, []Word) {
	var wrappers []Word
	wrapper := ""
	i := 0
	for i < len(words) {
		w := words[i].Value
		if strings.Contains(w, "=") && regexp.MustCompile(patAssignment).MatchString(w) {
			i++
			continue
		}
		if name := commandName(goos, w); isWrapper(name) {
			wrapper = name
			wrappers = append(wrappers, words[i])
			i++
			continue
		}
		if wrapper == "rtk" && isRtkPassThrough(w) {
			wrapper = "rtk " + w
			i++
			continue
		}
		if isShellKeyword(w) {
			i++
			continue
		}
		if wrapper != "" && (strings.HasPrefix(w, "-") || (len(w) > 0 && w[0] >= '0' && w[0] <= '9')) {
			if wrapperTakesValue(wrapper, w) {
				i += 2
				continue
			}
			i++
			continue
		}
		break
	}
	return i, wrappers
}

func isWrapper(w string) bool {
	switch w {
	case "env", "command", "builtin", "exec", "nohup", "sudo", "doas", "time", "nice", "timeout", "stdbuf", "rtk":
		return true
	default:
		return false
	}
}

// isRtkPassThrough reports whether rtk runs the words after this subcommand as a command.
func isRtkPassThrough(w string) bool {
	switch w {
	case "proxy", "bypass", "run", "err", "test", "summary":
		return true
	default:
		return false
	}
}

func isShellKeyword(w string) bool {
	switch w {
	case "then", "do", "else", "elif", "if", "while", "until", "!", "{", "and", "or", "not", "begin":
		return true
	default:
		return false
	}
}

func wrapperTakesValue(wrapper, flag string) bool {
	switch wrapper {
	case "sudo":
		return len(flag) == 2 && flag[0] == '-' && strings.ContainsRune("ughpCDrtUT", rune(flag[1]))
	case "doas":
		return flag == "-u" || flag == "-C"
	case "env":
		return flag == "-u" || flag == "-C" || flag == "-S"
	case "nice":
		return flag == "-n"
	case "timeout":
		return flag == "-s" || flag == "-k"
	case "stdbuf":
		return flag == "-i" || flag == "-o" || flag == "-e"
	default:
		return false
	}
}

func operands(args []Word) []Word {
	var ops []Word
	inOpts := true
	for _, a := range args {
		if inOpts {
			if a.Value == "--" {
				inOpts = false
				continue
			}
			if len(a.Value) >= 2 && a.Value[0] == '-' {
				continue
			}
		}
		ops = append(ops, a)
	}
	return ops
}

func (s *evalState) writeAllOperands(args []Word) {
	for _, o := range operands(args) {
		s.writeTarget(o)
	}
}

func (s *evalState) writeDestination(args []Word) {
	files := operands(args)
	for i, a := range args {
		v := a.Value
		var target Word
		switch {
		case strings.HasPrefix(v, "-t") && len(v) > 2:
			target = Word{Value: strings.TrimPrefix(v, "-t"), HasExpansion: a.HasExpansion}
		case (v == "-t" || v == "--target-directory" || strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.HasSuffix(v, "t")) && i+1 < len(args):
			target = args[i+1]
		case strings.HasPrefix(v, "--target-directory="):
			target = Word{Value: strings.TrimPrefix(v, "--target-directory="), HasExpansion: a.HasExpansion}
		default:
			continue
		}
		s.writeTarget(target)
		s.writeCopiedNames(target, files)
		return
	}
	s.writeCopies(files)
}

func (s *evalState) writeInPlaceFiles(args []Word, scriptFlags string) {
	skip := false
	inPlace := false
	scriptGiven := false
	var files []Word
	for _, a := range args {
		if skip {
			skip = false
			continue
		}
		v := a.Value
		switch {
		case strings.HasPrefix(v, "--in-place"):
			inPlace = true
		case strings.HasPrefix(v, "--expression=") || strings.HasPrefix(v, "--file="):
			scriptGiven = true
		case strings.HasPrefix(v, "--"):
		case len(v) >= 2 && v[0] == '-':
			if strings.ContainsRune(v[1:], 'i') {
				inPlace = true
			}
			if strings.ContainsAny(v[1:], scriptFlags) {
				scriptGiven = true
				skip = true
			}
		default:
			files = append(files, a)
		}
	}
	if !inPlace {
		return
	}
	if !scriptGiven && len(files) > 0 {
		files = files[1:]
	}
	for _, f := range files {
		s.writeTarget(f)
	}
}

func (s *evalState) judgeGit(args []Word, xargsAppends bool) {
	outerCWD := s.cwd
	outerUnresolved := s.cwdUnresolved
	defer func() {
		s.cwd = outerCWD
		s.cwdUnresolved = outerUnresolved
	}()
	for i := 0; i < len(args); i++ {
		switch v := args[i].Value; {
		case v == "-C":
			if i+1 < len(args) {
				s.enterDirectory(args[i+1])
			} else {
				s.enterDirectory(Word{Value: "."})
			}
			i++
		case isGitFlagWithValue(v):
			if i+1 < len(args) {
				s.judgeGitSetting(args[i+1].Value)
			}
			i++
		case strings.HasPrefix(v, "--config-env="):
			s.judgeGitSetting(strings.TrimPrefix(v, "--config-env="))
		case strings.HasPrefix(v, "-") || args[i].HasExpansion:
		default:
			s.judgeGitSubcommand(v, args[i+1:], xargsAppends)
			return
		}
	}
}

func isGitFlagWithValue(flag string) bool {
	switch flag {
	case "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--attr-source", "--shallow-file":
		return true
	default:
		return false
	}
}

func (s *evalState) judgeGitSetting(setting string) {
	name, value, _ := strings.Cut(setting, "=")
	if strings.EqualFold(name, "core.hooksPath") {
		s.changesHooksPath = true
	}
	s.defineAlias(name, value)
}

func (s *evalState) judgeGitSubcommand(sub string, args []Word, xargsAppends bool) {
	takesValue := patPushValue
	if sub == "commit" {
		takesValue = patCommitValue
	}
	flags, targets := splitFlags(args, takesValue)
	if hasFlag(flags, "--no-verify", "--no-veri") {
		s.skipsVerify = true
	}
	if value, ok := s.aliases[strings.ToLower(sub)]; ok {
		s.runAlias(value, args)
	}
	switch sub {
	case "config":
		s.judgeGitConfig(args, xargsAppends)
	case "stash":
		if len(targets) > 0 && targets[0].Value == "branch" {
			s.createsBranch = true
		}
	case "rm", "mv":
		s.writeAllOperands(args)
	case "branch", "switch":
		s.judgeBranchCreation(sub, args, xargsAppends)
	case "checkout":
		s.judgeBranchCreation(sub, args, xargsAppends)
		s.judgeRestoredPaths(sub, args)
	case "restore":
		s.judgeRestoredPaths(sub, args)
	case "fetch", "pull":
		s.judgeFetch(sub, args)
	case "update-ref":
		s.judgeUpdateRef(args)
	case "symbolic-ref":
		s.judgeSymbolicRef(args)
	case "push":
		s.judgePush(args)
	case "commit":
		s.writesCommitText = true
		s.skipsHooks = s.skipsHooks || anyLineMatches(flags, patCommitSkips)
	case "interpret-trailers":
		s.writesCommitText = true
	case "apply", "am":
		s.readsPatch = s.readsPatch || !anyLineMatches(flags, patReadsPatchOnly)
	case "worktree":
		s.judgeWorktree(args)
	case "merge":
		s.merges = true
	case "rebase":
		s.judgeRebaseCommands(args)
	case "submodule", "bisect":
		if len(targets) > 1 && (targets[0].Value == "foreach" || targets[0].Value == "run") {
			first := slices.IndexFunc(args, func(w Word) bool { return w.Source == targets[1].Source })
			s.judgeShellCode(args[first:])
		}
	}
}

// abbreviates reports whether word is flag or a beginning of it that git accepts:
// one at least as long as the shortest that no other flag shares.
func abbreviates(word, flag, shortest string) bool {
	return strings.HasPrefix(word, shortest) && strings.HasPrefix(flag, word)
}

func (s *evalState) judgeGitConfig(args []Word, xargsAppends bool) {
	flags, operands := splitFlags(args, patConfigValue)
	if len(operands) > 1 && regexp.MustCompile(patConfigCommands).MatchString(operands[0].Value) {
		flags = append(flags, "--"+operands[0].Value)
		operands = operands[1:]
	}
	if len(operands) > 1 {
		s.defineAlias(operands[0].Value, operands[1].Value)
	}
	if len(operands) > 0 && strings.EqualFold(operands[0].Value, "core") && anyLineMatches(flags, patConfigSections) {
		s.changesHooksPath = true
	}
	reHooksPathKey := regexp.MustCompile(patHooksPathKey)
	if !slices.ContainsFunc(operands, func(w Word) bool { return reHooksPathKey.MatchString(w.Value) }) {
		return
	}
	reads := len(operands) == 1 && !operands[0].HasExpansion && !xargsAppends && !anyLineMatches(flags, patConfigWrites)
	s.changesHooksPath = s.changesHooksPath || !reads
}

func (s *evalState) judgeGh(args []Word) {
	flags, operands := splitFlags(args, patGhValue)
	if len(operands) > 1 && operands[0].Value == "pr" && (operands[1].Value == "create" || operands[1].Value == "new") {
		s.opensPR = true
	}
	if len(operands) > 0 && operands[0].Value == "api" {
		s.judgeGhAPI(args)
	}
	if len(operands) > 0 && operands[0].Value == "alias" {
		s.judgeGhAlias(flags, operands[1:])
	}
}

func (s *evalState) judgePush(args []Word) {
	flags, targets := splitFlags(args, patPushValue)
	if anyLineMatches(flags, patPushForces) || hasFlag(flags, "--mirror", "--m") {
		s.forcesPush = true
	}
	if len(targets) > 1 && targets[0].Value == "." {
		s.createsBranch = true
	}
	for _, t := range targets {
		if strings.HasPrefix(t.Value, "+") {
			s.forcesPush = true
		}
	}
}

func (s *evalState) judgeWorktree(args []Word) {
	if len(args) == 0 || args[0].Value != "add" {
		return
	}
	flags, _ := splitFlags(args[1:], patWorktreeValue)
	if !anyLineMatches(flags, patWorktreeNoBranch) {
		s.branchesWorktree = true
	}
}

// splitFlags separates the flags before -- from the operands. The word after a
// flag that matches takesValue is neither.
func splitFlags(args []Word, takesValue string) (flags []string, rest []Word) {
	reTakesValue := regexp.MustCompile(takesValue)
	valueNext := false
	for i, a := range args {
		switch {
		case valueNext:
			valueNext = false
		case a.Value == "--":
			return flags, append(rest, args[i+1:]...)
		case strings.HasPrefix(a.Value, "-"):
			flags = append(flags, flagText(a))
			valueNext = reTakesValue.MatchString(a.Value)
		default:
			rest = append(rest, a)
		}
	}
	return flags, rest
}

func (s *evalState) judgeBranchCreation(sub string, args []Word, xargsAppends bool) {
	inOpts := true
	valueNext := false
	named := xargsAppends
	guess := true
	var names []Word
	reBranchKeeps := regexp.MustCompile(patBranchKeeps)
	for _, a := range args {
		if valueNext {
			valueNext = false
			continue
		}
		if !inOpts {
			named = true
			names = append(names, a)
			continue
		}
		v := a.Value
		switch sub {
		case "branch":
			switch {
			case v == "--":
				inOpts = false
			case v == "--sort" || v == "--format":
				valueNext = true
			case strings.HasPrefix(v, "-"):
				if reBranchKeeps.MatchString(v) {
					return
				}
			default:
				named = true
			}
		case "checkout":
			switch {
			case v == "--":
				goto done
			case v == "--no-guess" || v == "--detach" || v == "-p" || v == "--patch":
				guess = false
			case strings.HasPrefix(v, "-"):
				if checkoutCreates(a) {
					s.createsBranch = true
					return
				}
			default:
				names = append(names, a)
			}
		case "switch":
			switch {
			case v == "--":
				inOpts = false
			case v == "--no-guess" || v == "--detach" || v == "-d":
				guess = false
			case strings.HasPrefix(v, "-"):
				if switchCreates(a) {
					s.createsBranch = true
					return
				}
			default:
				names = append(names, a)
			}
		}
	}
done:
	if sub == "branch" {
		if named {
			s.createsBranch = true
		}
		return
	}
	if guess && !xargsAppends && len(names) == 1 {
		s.checkRemoteOnlyName(names[0])
	}
}

// checkRemoteOnlyName looks a name up in the directory that is known last.
func (s *evalState) checkRemoteOnlyName(name Word) {
	if s.mayRunElsewhere || name.HasExpansion || hasExpansionText(name.Value) {
		return
	}
	dir := s.cwd
	if dir == "" {
		dir = "."
	}
	key := RemoteBranchKey{Dir: dir, Name: name.Value}
	if !s.seenRemotes[key] {
		if len(s.seenRemotes) == maxRemoteLookups {
			s.exceedsLimit = true
			return
		}
		s.seenRemotes[key] = true
		s.wantRemotes = append(s.wantRemotes, key)
	}
	if ref := s.remoteBranches[key]; ref != "" {
		s.remoteBranch = ref
	}
}

func (s *evalState) judgeXargs(args []Word) {
	i := 0
	for i < len(args) {
		v := args[i].Value
		switch v {
		case "-a", "-d", "-E", "-I", "-J", "-L", "-n", "-P", "-R", "-s", "-S",
			"--arg-file", "--delimiter", "--max-args", "--max-chars", "--max-procs", "--process-slot-var":
			i += 2
		default:
			if strings.HasPrefix(v, "-") {
				i++
				continue
			}
			goto found
		}
	}
	return
found:
	seg := args[i:]
	s.xargsCommands = append(s.xargsCommands, seg)
	idx, _ := findCommand(s.goos, seg)
	if idx < len(seg) && s.nameCommand(seg[idx:]) == "git" {
		s.judgeGit(seg[idx+1:], true)
		return
	}
	s.judgeRunCommand(seg)
}

func (s *evalState) judgeFind(args []Word) {
	start := len(args)
	for i, a := range args {
		switch a.Value {
		case "-delete":
			s.runsUnseenCode = true
		case "-exec", "-execdir", "-ok", "-okdir":
			s.runsUnseenCode = true
			start = min(start, i+1)
		case ";", "+":
			if i > start && (a.Value == ";" || args[i-1].Value == "{}") {
				s.judgeRunCommand(args[start:i])
				start = len(args)
			}
		}
	}
	s.judgeRunCommand(args[start:])
}

func (s *evalState) changeDirectory(args []Word) {
	ops := operands(args)
	target := Word{Value: "~"}
	if len(ops) > 0 {
		target = ops[0]
	}
	if !target.HasExpansion && target.Value == "-" {
		s.cwdUnresolved = true
	} else {
		s.enterDirectory(target)
	}
	s.cdCount++
}
