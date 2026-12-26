package core

import (
	"cmp"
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
	known             string
	unknown           [][2]int
	at                byteRange
	quotes            []byteRange
}

type Redirect struct {
	Target        Word
	appends       bool
	isErrorOutput bool
	isInputFile   bool
	isOtherInput  bool
	heredoc       Word
	IsWrite       bool
	Text          string
	IsHereString  bool
	at            byteRange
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
	EventElse
	EventPipeline
	EventPipe
	EventNegation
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
	isFinal     bool

	isAfterSuccess bool
}

type ScriptFacts struct {
	Lines         []string
	CodeLines     []string
	Substitutions []string
	Events        []ScriptEvent
	HasUnseenCode bool
	UnknownNames  []string

	sharesFunctions bool
	IsUnparsed      bool
	TooLarge        bool
	source          string
	parts           []sourcePart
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
	Directories    map[string]bool
	RemoteBranches map[RemoteBranchKey]string
	// UncheckedBranches are the names for which git gave no answer.
	UncheckedBranches map[RemoteBranchKey]bool
	RailFiles         map[string][]string
}

type GuardLookups struct {
	Dirs           []string
	RemoteBranches []RemoteBranchKey
	Repositories   []string
}

const (
	noFlagTakesValue    = ""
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
	patConfigReads      = `^(-[flz]+|--(get|get-all|get-regexp|get-urlmatch|list|show-origin|show-scope|show-names|name-only|null|global|system|local|worktree|file|blob|includes|no-includes|type|bool|int|path|default|all|regexp|value|fixed-value|url)(=.*)?)$`
	patConfigCommands   = `^(get|set|unset|list|edit|(remove|rename)-section)$`
	patConfigSections   = `^--(rem|ren)[a-z-]*$`
	patConfigInclude    = `^(?i:include(if\..*)?\.path)$`
	patConfigElsewhere  = `^--(global|system)$`
	patCleanValue       = `^-([a-zA-Z]*e|-exclude)$`
	patCleanShows       = `^-([a-zA-Z]*n|-dry-run)`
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
	return GuardLookups{Dirs: dirs, RemoteBranches: s.wantRemotes, Repositories: s.searched}
}

// ResolveKnownLookups returns the branches and the repositories to look up when
// the shell knows which of the directories exist.
func ResolveKnownLookups(in GuardInput, first GuardLookups) GuardLookups {
	if len(first.RemoteBranches) == 0 && len(first.Repositories) == 0 {
		return GuardLookups{}
	}
	return ResolveGuardLookups(in)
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

	var codeLines []string
	for _, l := range s.commandLines {
		codeLines = append(codeLines, strings.Split(stripLineContinuations(l), "\n")...)
	}
	lines := slices.Concat(in.Script.Lines, in.Script.Substitutions, codeLines, s.editedTexts)
	if s.onlyDataCommands(in.Script) {
		lines = in.Script.CodeLines
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	searched := lines
	if !s.runsUnseenCode && !s.exceedsLimit && !s.readsCode && !in.Script.TooLarge && !s.changesTools() {
		searched = append(s.linesToSearch(in.Script), codeLines...)
	}
	if d, matched := checkLinePolicies(lines, searched, s.gitFacts); matched {
		return d
	}
	if s.writesGuardrail {
		return askDecision(guardrailChangeReason)
	}
	if s.runsUnseenCode || s.targetUnresolved || in.Script.TooLarge {
		if s.visitsGuardrail || s.mentionsGuardPath(strings.Join(in.Script.Lines, "\n")) {
			return askDecision(guardrailChangeReason)
		}
	}
	if (s.exceedsLimit || in.Script.TooLarge) && mentionsGit(in.Command) {
		return askDecision("コマンドが大きすぎて、ガードが最後まで読めない。人が中身を確認する。長い文章はファイルに書いて渡す")
	}
	if s.hidesGit {
		return askDecision("シェルの構文として読めず、git の操作を確かめられない。引用符や括弧の閉じ忘れを直してから実行する")
	}
	return GuardDecision{Kind: DecisionAllow}
}

func mentionsGit(command string) bool {
	return regexp.MustCompile(`(?i)\b(git|gh)\b`).MatchString(strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(command))
}

// gitFacts is what the git commands of a script do, read from their arguments.
type gitFacts struct {
	createsBranch    bool
	remoteBranch     string
	uncheckedBranch  string
	skipsHooks       bool
	skipsVerify      bool
	changesHooksPath bool
	opensPR          bool
	forcesPush       bool
	branchesWorktree bool
	fetchesBranch    bool
	merges           bool
	writesCommitText bool
	releases         bool
}

type evalState struct {
	gitFacts
	guardPaths
	workDirs
	variableNames
	compiledPatterns
	humanText        *regexp.Regexp
	remoteBranches   map[RemoteBranchKey]string
	unchecked        map[RemoteBranchKey]bool
	collectOnly      bool
	directories      map[string]bool
	lastChange       *directoryChange
	seenDirs         map[string]bool
	seenRemotes      map[RemoteBranchKey]bool
	wantRemotes      []RemoteBranchKey
	railFiles        map[string][]string
	searched         []string
	railsFound       map[string][]foundFile
	runsUnseenCode   bool
	otherCommands    int
	exceedsLimit     bool
	hidesGit         bool
	targetUnresolved bool
	visitsGuardrail  bool
	writesGuardrail  bool
	writesNonData    bool
	commands         []string
	commandLines     []string
	readsCode        bool
	readsTool        bool
	readsPatch       bool
	texts            []string
	printed          []string
	knownOutputs     map[string]bool
	editedTexts      []string
	listed           map[string]bool
	home             string
	written          writtenFiles
	codeDepth        int
	codeBytes        int
	xargsRuns        []xargsRun
	pipelines        int
	mayRunElsewhere  bool
	values           map[string][][]string
	current          map[string][][]string
	journal          []variableChange
	isAnyMoment      bool
	functions        map[string][]shellFunction
	hasOtherFunction bool
	activeCalls      []functionCall
	returnDirs       []workDirs
	inputs           []string
	ownInputs        []Redirect
	knowsInput       bool
	hasOwnInput      bool
	passesInput      bool
	knowsArguments   bool
	guessesOutput    bool
	dropsPatterns    bool
	openBodies       int
	isLoopWord       map[string]bool
	loopDepth        int
	hasUnknownBody   bool
	hasUnseenCalls   bool
	aliases          map[string]string
	unknownNames     map[string]bool
	ownProcess       int
	processStart     int
	traps            [][]Word
}

func newEvalState(in GuardInput, collectOnly bool) *evalState {
	s := &evalState{
		guardPaths:    newGuardPaths(in.GOOS, in.DotGitDirs),
		variableNames: newVariableNames(),

		compiledPatterns: make(compiledPatterns),

		written:        newWrittenFiles(),
		listed:         make(map[string]bool),
		knownOutputs:   make(map[string]bool),
		humanText:      regexp.MustCompile(patHumanTrailer + "|" + patHumanComment),
		directories:    in.Directories,
		remoteBranches: in.RemoteBranches,
		unchecked:      in.UncheckedBranches,
		railFiles:      in.RailFiles,
		railsFound:     make(map[string][]foundFile),
		collectOnly:    collectOnly,
		seenDirs:       make(map[string]bool),
		seenRemotes:    make(map[RemoteBranchKey]bool),
		values:         make(map[string][][]string),
		current:        make(map[string][][]string),
		functions:      make(map[string][]shellFunction),
		aliases:        make(map[string]string),
		unknownNames:   make(map[string]bool),
		isLoopWord:     make(map[string]bool),
		runsUnseenCode: in.Script.HasUnseenCode,
		hasOwnInput:    true,
		hidesGit:       in.Script.IsUnparsed && mentionsGit(in.Command),
	}
	for name, values := range environment() {
		s.values[name], s.current[name] = values, values
	}
	return s
}

// compiledPatterns holds the patterns that many commands of a script need.
type compiledPatterns map[string]*regexp.Regexp

// compiled returns a pattern, and compiles it only once.
func (p compiledPatterns) compiled(pattern string) *regexp.Regexp {
	re, isKnown := p[pattern]
	if !isKnown {
		re = regexp.MustCompile(pattern)
		p[pattern] = re
	}
	return re
}

func (s *evalState) onlyDataCommands(sc ScriptFacts) bool {
	if len(s.commands) == 0 || s.runsUnseenCode || sc.TooLarge || s.cwdUnresolved || s.targetUnresolved || s.writesNonData {
		return false
	}
	for _, name := range s.commands {
		if !isDataCommand(name) {
			return false
		}
	}
	return true
}

// judgeOnce judges a command whose values are filled in, and keeps what it
// prints into a file.
func (s *evalState) judgeOnce(ev ScriptEvent) {
	printed := len(s.printed)
	ev.Redirects = slices.Clone(ev.Redirects)
	for i, r := range ev.Redirects {
		if r.isInputFile {
			ev.Redirects[i].Text = strings.Join(s.textsIn(r.Target), "\n")
		}
	}
	s.judgeFilled(ev)
	if ev.Kind != EventInput {
		s.keepWritten(ev.Redirects, printed, ev.isCertain)
	}
}

func (s *evalState) judgeFilled(ev ScriptEvent) {
	if !ev.isProgram {
		outer := s.ownInputs
		defer func() { s.ownInputs = outer }()
		s.ownInputs = ev.Redirects
	}
	for _, r := range ev.Redirects {
		if r.IsWrite {
			r.Target.wasSplit = false
			s.writeTarget(r.Target)
		}
		if r.Text != "" && s.codeDepth < maxCodeDepth {
			s.print(r.Text)
		}
	}
	idx, wrappers := findCommand(s.goos, ev.Words)
	if code := prefixCode(s.goos, ev.Words, idx); code != nil {
		s.judgeShellCode(code)
	}
	s.assignWords(ev.Words[:min(idx, len(ev.Words))])
	if dir, ok := wrapperDirectory(s.goos, ev.Words[:min(idx, len(ev.Words))]); ok {
		outer := s.workDirs
		defer func() { s.workDirs = outer }()
		s.enterDirectory(dir)
	}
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
		s.replaceInput(wrappers, ev.Redirects)
		return
	}
	cmd := ev.Words[idx]
	s.commands = append(s.commands, cmd.Value)
	if cmd.HasCmdSubst {
		s.runsUnseenCode = true
	}
	args := ev.Words[idx+1:]
	if printsCommand(ev.Words[:idx]) {
		return
	}
	if !ev.isProgram && !slices.ContainsFunc(wrappers, func(w Word) bool { return w.Value != "time" }) {
		s.callFunctions(cmd.Value, args, ev.Redirects)
	}
	name := s.nameCommand(ev.Words, idx)
	s.noteOtherCommand(cmd, name, args)
	s.noteSetNames(name, args)
	s.noteRead(name, args, ev.Redirects)
	s.passFilesOn(name, args, ev.Redirects)
	s.printResult(name, args)
	s.judgeForeignCode(name, args)
	if strings.Contains(cmd.Value, "/") {
		s.runFile(cmd, args, false)
	}
	switch name {
	case "git":
		s.judgeGit(args, false)
	case "gh":
		s.judgeGh(args)
	case "sh", "bash", "zsh", "fish", "dash", "ksh":
		s.judgeShell(args)
	case "find":
		s.judgeFind(args)
	case "fd", "fdfind":
		s.judgeFd(args)
	case "xargs":
		s.judgeXargs(args)
	case "parallel":
		s.judgeParallel(args)
	case "at", "batch", "crontab":
		s.judgeShell(nil)
	case "cd", "pushd", "popd":
		if movesShell(cmd, wrappers) {
			s.moveShell(cmd.Value, args)
		}
	case "dirs":
		s.left = nil
	default:
		if !s.judgeFileCommand(name, args) && !s.judgeCodeCommand(name, args, ev.isCertain) {
			s.judgeWriter(name, args)
			s.writeOutput(name, args)
			s.judgeTexts(name, args)
			s.judgeOperandCommand(name, args)
		}
	}
}

// judgeFileCommand judges a command that writes the files it names.
func (s *evalState) judgeFileCommand(name string, args []Word) bool {
	switch name {
	case "rm", "rmdir", "mv", "chmod", "chown", "chgrp", "truncate", "touch", "tee", "unlink", "shred", "rimraf", "trash", "trash-put":
		flags, trees := splitFlags(args, noFlagTakesValue)
		if (name == "chown" || name == "chgrp") && !hasFlag(flags, "--reference", "--ref") {
			trees = trees[min(1, len(trees)):]
		}
		s.writeAllOperands(trees)
		if name == "mv" {
			trees = trees[:max(0, len(trees)-1)]
			s.changeTrees([]string{name}, trees, name)
		}
		s.changeTrees(flags, trees, patChangesTree)
	case "cp", "install", "ln":
		flags, _ := splitFlags(args, noFlagTakesValue)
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
		s.judgeSedScripts(args)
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
		before := s.otherCommands
		s.noteUnread(args)
		s.unknownNames[anyName] = s.unknownNames[anyName] || slices.ContainsFunc(args, func(w Word) bool { return w.HasExpansion })
		s.judgeCode(joinWords(args, wordValue))
		s.runsUnseenCode = s.runsUnseenCode || s.otherCommands > before
	case "echo":
		s.print(echoedText(args) + "\n")
	case "printf":
		if len(args) > 1 && args[0].Value == "-v" {
			s.addValue(args[1].Value, []string{formatPrintf(wordValues(args[2:]))})
		} else {
			s.print(formatPrintf(wordValues(args)))
		}
	case "alias":
		s.defineShellAliases(args)
	case "source", ".":
		s.hasUnseenCalls = true
		s.readsCode = s.readsCode || len(args) > 0 && (isProcessSubstitution(args[0]) || isStandardInput(args[0].Value))
		if len(args) > 0 {
			s.runFile(args[0], args[1:], true)
		}
		s.unknownNames[anyName] = true
	case "set":
		s.setArguments(args, isCertain)
	case "shopt", "setopt":
		s.noteGlobOptions(args)
	case "shift":
		s.shiftArguments(args, isCertain)
	case "return":
		s.returnDirs = append(s.returnDirs, s.workDirs)
	case "unset":
		s.unsetFunctions(args)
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
// commands in front of it. CD, /usr/bin/cd or env cd leaves the shell where it is.
func movesShell(cmd Word, wrappers []Word) bool {
	for _, w := range wrappers {
		if w.Value != "command" && w.Value != "builtin" {
			return false
		}
	}
	return cmd.Value == "cd" || cmd.Value == "pushd" || cmd.Value == "popd"
}

// printsCommand reports whether the words before a command are command -v or
// command -V, which only say what the command is.
func printsCommand(before []Word) bool {
	at := slices.IndexFunc(before, func(w Word) bool { return w.Value == "command" })
	return at >= 0 && at+1 < len(before) && strings.HasPrefix(before[at+1].Value, "-") && strings.ContainsAny(before[at+1].Value, "vV")
}

// nameCommand returns the name of the command that words run. When the command
// is spelled another way, the line rules also see the line with that name.
func (s *evalState) nameCommand(words []Word, idx int) string {
	name := nameAt(s.goos, words, idx)
	if words[idx].Source != name {
		line := []string{name}
		for _, w := range words[idx+1:] {
			line = append(line, w.Source)
		}
		s.commandLines = append(s.commandLines, strings.Join(line, " "))
	}
	return name
}

// nameAt returns the name of the command at idx, where findCommand found it.
func nameAt(goos string, words []Word, idx int) string {
	name := commandName(goos, words[idx].Value)
	if idx > 0 && commandName(goos, words[idx-1].Value) == "rtk" && isRtkReader(name) {
		return "cat"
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

// isRtkReader reports whether a subcommand of rtk shows files, as cat does.
func isRtkReader(w string) bool {
	switch w {
	case "read", "json", "log", "smart", "deps":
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
		return flag == "--chdir" || len(flag) == 2 && flag[0] == '-' && strings.ContainsRune("ughpCDrtUT", rune(flag[1]))
	case "doas":
		return flag == "-u" || flag == "-C"
	case "env":
		return flag == "-u" || flag == "-C" || flag == "-S" || flag == "--chdir"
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

// scriptOption returns the letter of an option that takes a script or its file,
// and the script when it is glued to the letter. What follows -i is a suffix.
func scriptOption(option, letters string) (letter byte, script string, isNext bool) {
	if !strings.HasPrefix(option, "-") || strings.HasPrefix(option, "--") {
		return 0, "", false
	}
	at := strings.IndexAny(option, letters)
	if i := strings.IndexByte(option, 'i'); at < 0 || i >= 0 && i < at {
		return 0, "", false
	}
	return option[at], option[at+1:], at == len(option)-1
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
			if letter, _, isNext := scriptOption(v, scriptFlags); letter != 0 {
				scriptGiven = true
				skip = isNext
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
	outer := s.workDirs
	defer func() { s.workDirs = outer }()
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
	if strings.EqualFold(name, "core.hooksPath") || regexp.MustCompile(patConfigInclude).MatchString(name) {
		s.changesHooksPath = true
	}
	s.defineAlias(name, value)
	if s.compiled(patGitTool).MatchString(name) {
		s.judgeTool(value)
	}
}

// canRunHooks reports whether a subcommand of git, or an alias, may run a hook
// that --no-verify turns off.
func canRunHooks(sub string) bool {
	switch sub {
	case "add", "blame", "cat-file", "describe", "diff", "for-each-ref", "grep", "log", "ls-files", "notes", "rev-list", "rev-parse", "shortlog", "show", "stash", "status", "tag":
		return false
	default:
		return true
	}
}

func (s *evalState) judgeGitSubcommand(sub string, args []Word, xargsAppends bool) {
	takesValue := patPushValue
	if sub == "commit" {
		takesValue = patCommitValue
	}
	flags, targets := splitFlags(args, takesValue)
	if hasFlag(flags, "--no-verify", "--no-veri") && canRunHooks(sub) {
		s.skipsVerify = true
	}
	if value, ok := s.aliases[strings.ToLower(sub)]; ok {
		s.runAlias(value, args)
	}
	if showsHelp(sub, args) {
		return
	}
	s.judgeGitTools(sub, args)
	switch sub {
	case "config":
		s.judgeGitConfig(args, xargsAppends)
	case "stash":
		if len(targets) > 0 && targets[0].Value == "branch" {
			s.createsBranch = true
		}
	case "branch", "switch":
		s.judgeBranchCreation(sub, args, xargsAppends)
	case "checkout":
		s.judgeBranchCreation(sub, args, xargsAppends)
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
	default:
		s.judgeGitFiles(sub, args)
	}
}

// showsHelp reports whether a subcommand of git only explains itself.
func showsHelp(sub string, args []Word) bool {
	if sub == "worktree" && len(args) > 1 {
		args = args[1:]
	}
	return len(args) == 1 && (args[0].Value == "-h" || args[0].Value == "--help")
}

// abbreviates reports whether word is flag or a beginning of it that git accepts:
// one at least as long as the shortest that no other flag shares.
func abbreviates(word, flag, shortest string) bool {
	return strings.HasPrefix(word, shortest) && strings.HasPrefix(flag, word)
}

func (s *evalState) judgeGitConfig(args []Word, xargsAppends bool) {
	flags, operands := configArguments(args)
	if len(operands) > 1 {
		s.defineAlias(operands[0].Value, operands[1].Value)
		if s.compiled(patGitTool).MatchString(operands[0].Value) {
			s.judgeTool(operands[1].Value)
		}
		s.changesHooksPath = s.changesHooksPath || regexp.MustCompile(patConfigInclude).MatchString(operands[0].Value) && !anyLineMatches(flags, patConfigElsewhere)
	}
	if len(operands) > 0 && strings.EqualFold(operands[0].Value, "core") && anyLineMatches(flags, patConfigSections) {
		s.changesHooksPath = true
	}
	reHooksPathKey := regexp.MustCompile(patHooksPathKey)
	if !slices.ContainsFunc(operands, func(w Word) bool { return reHooksPathKey.MatchString(w.Value) }) {
		return
	}
	reads := len(operands) == 1 && !xargsAppends && readsConfig(flags, operands)
	s.changesHooksPath = s.changesHooksPath || !reads
	if reads {
		s.print(".githooks\n")
	}
}

// configArguments parts the arguments of git config. The subcommand of its new
// form counts as a flag: git config get x is git config --get x.
func configArguments(args []Word) (flags []string, operands []Word) {
	flags, operands = splitFlags(args, patConfigValue)
	if len(operands) > 0 && regexp.MustCompile(patConfigCommands).MatchString(operands[0].Value) {
		return append(flags, "--"+operands[0].Value), operands[1:]
	}
	return flags, operands
}

// readsConfig reports whether git config only prints. A flag that is not known
// to read counts as a write.
func readsConfig(flags []string, operands []Word) bool {
	reReads := regexp.MustCompile(patConfigReads)
	return len(operands) <= 1 && !slices.ContainsFunc(operands, func(w Word) bool { return w.HasExpansion }) &&
		!slices.ContainsFunc(flags, func(f string) bool { return !reReads.MatchString(f) })
}

func (s *evalState) judgeGh(args []Word) {
	flags, operands := splitFlags(args, patGhValue)
	if len(operands) > 1 && operands[0].Value == "pr" && (operands[1].Value == "create" || operands[1].Value == "new") {
		s.opensPR = true
	}
	if len(operands) > 0 && operands[0].Value == "api" {
		s.judgeGhAPI(args)
	}
	if len(operands) > 1 && operands[1].Value == "download" {
		s.writeFlagValues(args, "DO", "--dir", "--output")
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

// splitFlags parts the flags of a command from its other words. A flag that
// matches takesValue takes the next word.
func splitFlags(args []Word, takesValue string) (flags []string, rest []Word) {
	var reTakesValue *regexp.Regexp
	rest = make([]Word, 0, len(args))
	valueNext := false
	for i, a := range args {
		switch {
		case valueNext:
			valueNext = false
		case a.Value == "--":
			return flags, append(rest, args[i+1:]...)
		case strings.HasPrefix(a.Value, "-") || strings.HasPrefix(knownText(a), "--"):
			flags = append(flags, knownText(a))
			if takesValue == noFlagTakesValue {
				continue
			}
			if reTakesValue == nil {
				reTakesValue = regexp.MustCompile(takesValue)
			}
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
	for _, dir := range s.all() {
		key := RemoteBranchKey{Dir: cmp.Or(dir, "."), Name: name.Value}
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
		if s.unchecked[key] {
			s.uncheckedBranch = name.Value
		}
	}
}

// xargsRun is a command that xargs runs, and the number of its pipeline.
type xargsRun struct {
	command  []Word
	pipeline int
}

func (s *evalState) judgeXargs(args []Word) {
	seg, placeholder := xargsCommand(args)
	if len(seg) == 0 {
		return
	}
	getsKnownFiles := s.readsKnownList() && !anyFlagMatches(args[:len(args)-len(seg)], patXargsReads) && (s.takesOnlyFiles(seg) || s.showsAll(seg))
	s.runsUnseenCode = s.runsUnseenCode || !s.runsNoCode(seg) && !getsKnownFiles
	s.targetUnresolved = s.targetUnresolved || !s.onlyReads(seg) && !getsKnownFiles
	for i := range seg {
		seg[i].Value = strings.ReplaceAll(seg[i].Value, placeholder, "{}")
	}
	s.xargsRuns = append(s.xargsRuns, xargsRun{seg, s.pipelines})
	for _, text := range s.inputs {
		if getsKnownFiles || s.listed[text] {
			s.judgeRunCommand(fillXargs(seg, text))
		}
	}
	idx, _ := findCommand(s.goos, seg)
	if idx < len(seg) && s.nameCommand(seg, idx) == "git" {
		s.judgeGit(seg[idx+1:], true)
		return
	}
	s.judgeRunCommand(seg)
}

// xargsCommand returns the command that xargs runs, and the mark in it that
// stands for the input.
func xargsCommand(args []Word) (command []Word, placeholder string) {
	placeholder = "{}"
	for i := 0; i < len(args); {
		v := args[i].Value
		if mark, ok := strings.CutPrefix(v, "-I"); ok {
			placeholder = cmp.Or(mark, args[min(i+1, len(args)-1)].Value)
		}
		switch v {
		case "-a", "-d", "-E", "-I", "-J", "-L", "-n", "-P", "-R", "-s", "-S",
			"--arg-file", "--delimiter", "--max-args", "--max-chars", "--max-procs", "--process-slot-var":
			i += 2
		default:
			if !strings.HasPrefix(v, "-") {
				return slices.Clone(args[i:]), placeholder
			}
			i++
		}
	}
	return nil, placeholder
}
