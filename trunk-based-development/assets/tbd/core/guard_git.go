package core

import (
	"regexp"
	"slices"
	"strings"
)

const (
	patFetchValue   = `^(-[josX]|--(upload-pack|jobs|depth|shallow-since|shallow-exclude|deepen|refmap|server-option|negotiation-tip|filter|cleanup|strategy|strategy-option))$`
	patNoBranchName = `^(tags/|remotes/|\$)`
	patUpdateRef    = `^-m$`
	patRestoreValue = `^(-s|--(source|conflict|pathspec-from-file))$`
	patMergesOnPull = `^(--no-(reb[a-z]*|ff)$|--reb[a-z]*=(false|no|off|0)$)`
	patPullsPath    = `(^|/)repos/([^/]+/[^/]+|[^?]*\$[^?]*)/pulls/?$`
	patCurlSends    = `^(-[a-zA-Z]*[dFT]|--(data|json|form|upload-file).*)$|^(-X|--request=)?POST$`
	patAPISends     = `(^|\s)(-f|-F|--field|--raw-field|--input|(?i:-X\s*POST|--method[ =]POST))`
	patAPIReads     = `(^|\s)(?i:-X\s*GET|--method[ =]GET)(\s|$)`
)

// hasFlag reports whether one of the flags is flag, or a beginning of it that
// is at least as long as shortest.
func hasFlag(flags []string, flag, shortest string) bool {
	return slices.ContainsFunc(flags, func(f string) bool {
		name, _, _ := strings.Cut(f, "=")
		return abbreviates(name, flag, shortest)
	})
}

// knownText returns a word without its expansions: a flag can have empty ones
// glued to it.
func knownText(w Word) string {
	switch {
	case !w.HasExpansion:
		return w.Value
	case w.wasFilled:
		return w.known
	}
	unknown := slices.Clone(w.unknown)
	for _, e := range w.Expansions {
		unknown = append(unknown, [2]int{e.Start, e.End})
	}
	return textBetween(w.Value, 0, len(w.Value), unknown)
}

// textBetween returns a part of a value without the unknown ranges in it.
func textBetween(value string, start, end int, unknown [][2]int) string {
	slices.SortFunc(unknown, func(a, b [2]int) int { return a[0] - b[0] })
	var text strings.Builder
	for _, r := range unknown {
		if start <= r[0] && r[1] <= end {
			text.WriteString(value[start:r[0]])
			start = r[1]
		}
	}
	text.WriteString(value[start:end])
	return text.String()
}

func checkoutCreates(flag Word) bool {
	flags := []string{knownText(flag)}
	return regexp.MustCompile(patCheckoutCreates).MatchString(flag.Value) || hasFlag(flags, "--orphan", "--or") || hasFlag(flags, "--track", "--tr")
}

func switchCreates(flag Word) bool {
	flags := []string{knownText(flag)}
	return regexp.MustCompile(patSwitchCreates).MatchString(flag.Value) || hasFlag(flags, "--create", "--cr") || hasFlag(flags, "--force-create", "--force-") ||
		hasFlag(flags, "--orphan", "--or") || hasFlag(flags, "--track", "--t")
}

func (s *evalState) judgeFetch(sub string, args []Word) {
	flags, targets := splitFlags(args, patFetchValue)
	if sub == "pull" && anyLineMatches(flags, patMergesOnPull) && !hasFlag(flags, "--ff-only", "--ff-") {
		s.merges = true
	}
	for i, t := range targets {
		_, destination, ok := strings.Cut(t.Value, ":")
		if i > 0 && ok && isBranchDestination(destination) {
			s.fetchesBranch = true
		}
	}
}

// isBranchDestination reports whether git fetch writes a local branch when a
// refspec ends in name. A name that starts with an expansion is not known.
func isBranchDestination(name string) bool {
	if full, ok := strings.CutPrefix(name, "refs/"); ok {
		return strings.HasPrefix(full, "heads/")
	}
	return name != "" && !regexp.MustCompile(patNoBranchName).MatchString(name)
}

func (s *evalState) judgeUpdateRef(args []Word) {
	flags, targets := splitFlags(args, patUpdateRef)
	if len(targets) > 1 && strings.HasPrefix(targets[0].Value, "refs/heads/") && !slices.Contains(flags, "-d") {
		s.createsBranch = true
	}
}

func (s *evalState) judgeSymbolicRef(args []Word) {
	_, targets := splitFlags(args, patUpdateRef)
	if len(targets) > 1 && strings.HasPrefix(targets[1].Value, "refs/heads/") && targets[1].Value != "refs/heads/main" {
		s.createsBranch = true
	}
}

// judgeRestoredPaths judges the files that restore and checkout write from
// another commit. Without one they only undo a change that is not committed.
func (s *evalState) judgeRestoredPaths(sub string, args []Word) {
	flags, targets := splitFlags(args, patRestoreValue)
	sources := flagValues(args, "s", "--source")
	if sub == "checkout" {
		sources = targets[:min(1, len(targets))]
	}
	if len(sources) > 0 && (sources[len(sources)-1].Value == "HEAD" || sources[len(sources)-1].Value == "@") {
		return
	}
	switch {
	case sub == "checkout" && len(targets) > 1:
		if at := slices.IndexFunc(args, func(w Word) bool { return w.Value == "--" }); at >= 0 {
			if _, before := splitFlags(args[:at], patRestoreValue); len(before) == 0 {
				return
			}
		}
		s.restorePaths(targets[1:])
	case sub == "restore" && (hasFlag(flags, "--source", "--so") || anyLineMatches(flags, `^-[a-zA-Z]*s`)):
		stagedOnly := hasFlag(flags, "--staged", "--st") || anyLineMatches(flags, `^-[a-zA-Z]*S`)
		if !stagedOnly || hasFlag(flags, "--worktree", "--w") || anyLineMatches(flags, `^-[a-zA-Z]*W`) {
			s.restorePaths(targets)
		}
	}
}

// printGitPaths prints the paths by which rev-parse tells where the hooks are.
func (s *evalState) printGitPaths(args []Word) {
	for i, a := range args {
		switch a.Value {
		case "--git-dir", "--absolute-git-dir", "--git-common-dir":
			s.print(".git\n")
		case "--git-path":
			if i+1 < len(args) {
				s.print(".git/" + args[i+1].Value + "\n")
			}
		}
	}
}

// judgeGitFiles judges a subcommand that writes, lists or names files.
func (s *evalState) judgeGitFiles(sub string, args []Word) {
	switch sub {
	case "rm", "mv", "update-index":
		s.writeAllOperands(args)
	case "clean":
		if flags, files := splitFlags(args, patCleanValue); !anyLineMatches(flags, patCleanShows) {
			s.writeAllOperands(files)
		}
	case "restore":
		s.judgeRestoredPaths(sub, args)
	case "rev-parse":
		s.printGitPaths(args)
	case "ls-files":
		flags, specs := splitFlags(args, patLsFilesValue)
		if !anyLineMatches(flags, patLsFilesChanged) {
			s.listTrackedFiles(specs)
		}
	case "ls-tree":
		s.listTrackedFiles(operands(args)[min(1, len(operands(args))):])
	case "grep":
		if found := newSearch("git grep", args); found.namesFiles() {
			s.listTrackedFiles(found.starts)
		}
	case "diff", "log", "show":
		s.writeFlagValues(args, "", "--output")
		if sub == "diff" && holdsSpecs(args) {
			s.listTrackedFiles(args[slices.IndexFunc(args, func(w Word) bool { return w.Value == "--" })+1:])
		}
	case "format-patch":
		s.writeFlagValues(args, "o", "--output-directory")
	case "archive":
		s.writeFlagValues(args, "o", "--output")
	case "clone", "init", "bundle":
		s.writeAllOperands(args)
	}
}

// judgeGitTools judges the programs that the flags of a subcommand name.
func (s *evalState) judgeGitTools(sub string, args []Word) {
	short, long := "", []string{"--upload-pack", "--receive-pack", "--extcmd", "--open-files-in-pager"}
	switch sub {
	case "difftool":
		short = "x"
	case "clone":
		short = "u"
	case "grep":
		short = "O"
	case "filter-branch":
		for _, a := range args {
			s.judgeTool(a.Value)
		}
	}
	for _, tool := range flagValues(args, short, long...) {
		s.judgeTool(tool.Value)
	}
}

// restorePaths judges the files that pathspecs of git name or select.
func (s *evalState) restorePaths(specs []Word) {
	s.writeAllOperands(specs)
	for _, name := range s.trackedRails(specs) {
		s.writeTarget(Word{Value: name})
	}
}

// defineAlias records a git alias and judges its command as it stands.
func (s *evalState) defineAlias(key, value string) {
	name, ok := strings.CutPrefix(strings.ToLower(key), "alias.")
	if !ok {
		return
	}
	s.aliases[name] = value
	s.runAlias(value, nil)
}

func (s *evalState) runAlias(value string, args []Word) {
	code, isShell := strings.CutPrefix(value, "!")
	if !isShell {
		code = "git " + value
	}
	s.judgeShellCode([]Word{{Value: code + " " + joinWords(args, wordSource)}})
}

func (s *evalState) judgeGhAPI(args []Word) {
	text := joinWords(args, wordValue)
	sends := regexp.MustCompile(patAPISends).MatchString(text) && !regexp.MustCompile(patAPIReads).MatchString(text)
	rePulls := regexp.MustCompile(patPullsPath)
	if strings.Contains(text, "createPullRequest") || sends && slices.ContainsFunc(args, func(w Word) bool { return rePulls.MatchString(w.Value) }) {
		s.opensPR = true
	}
}

// judgeDownload judges curl or wget when it sends a pull request to GitHub.
func (s *evalState) judgeDownload(args []Word) {
	rePulls := regexp.MustCompile(patPullsPath)
	if slices.ContainsFunc(args, func(w Word) bool { return strings.Contains(w.Value, "api.github.com") && rePulls.MatchString(w.Value) }) &&
		anyLineMatches(wordValues(args), patCurlSends) {
		s.opensPR = true
	}
}

func (s *evalState) judgeGhAlias(flags []string, operands []Word) {
	if len(operands) < 3 || operands[0].Value != "set" {
		return
	}
	code, isShell := strings.CutPrefix(operands[2].Value, "!")
	if !isShell && !hasFlag(flags, "--shell", "--shell") && !slices.Contains(flags, "-s") {
		code = "gh " + code
	}
	s.judgeShellCode([]Word{{Value: code}})
}

// noteHooksSwitch records an environment setting that turns the hooks off.
func (s *evalState) noteHooksSwitch(setting string) {
	switch setting {
	case "HUSKY=0", "LEFTHOOK=0", "LEFTHOOK=false":
		s.changesHooksPath = true
	}
}

// judgeRelease judges the commands of tbd and release.sh that only a person runs.
func (s *evalState) judgeRelease(name string, args []Word) {
	switch name {
	case "release.sh":
	case "tbd":
		if len(args) == 0 || args[0].Value != "release" {
			return
		}
		args = args[1:]
	default:
		return
	}
	if len(args) > 0 && (args[0].HasExpansion || slices.Contains([]string{"tag", "cut", "pick", "retire"}, args[0].Value)) {
		s.releases = true
	}
}
