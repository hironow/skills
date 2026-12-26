package core

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	patFdValue        = `^-([edEtcjSo]|-(extension|type|max-depth|min-depth|exact-depth|exclude|color|threads|size|owner|changed-within|changed-before|format|base-directory|search-path|max-results|path-separator|batch-size))$`
	patLsFilesValue   = `^-(x|X|-exclude|-exclude-from|-exclude-per-directory|-with-tree|-format)$`
	patLsFilesChanged = `^-[a-z]*[modku]|^--(modified|others|deleted|unmerged|killed)`
	patSearchValue    = `^-([a-zA-Z]*[ABCm]|-(max-count|context|after-context|before-context|include|exclude|exclude-dir|glob|type))$`
	patSearchesFor    = `^-([a-zA-Z]*[ef]|-(regexp|file)(=.*)?)$`
	patSearchCounts   = `^-([a-zA-Z]*[cqlL]|-(count|quiet|silent|files-with.*))$`
	patChangesTree    = `^-([a-zA-Z]*[rR]|-recursive$)`
)

// judgeFd judges the command that fd runs on the files it finds, or lists them.
// fd skips hidden names unless it searches inside one.
func (s *evalState) judgeFd(args []Word) {
	var command []Word
	runs := slices.IndexFunc(args, func(w Word) bool {
		return w.Value == "-x" || w.Value == "-X" || w.Value == "--exec" || w.Value == "--exec-batch"
	})
	if runs >= 0 {
		var size int
		command, size = foundCommand(args[runs+1:])
		args = slices.Concat(args[:runs], args[runs+1+size:])
		if !slices.ContainsFunc(command, func(w Word) bool { return regexp.MustCompile(`\{[/.]*\}`).MatchString(w.Value) }) {
			command = append(slices.Clip(command), Word{Value: "{}", Source: "{}"})
		}
	}
	flags, operands := splitFlags(args, patFdValue)
	starts := s.orCurrentDirectory(operands[min(1, len(operands)):])
	if command != nil {
		s.judgeRunCommand(fillFound(command, starts[0].Value+"/x"))
	}
	seesHidden := anyLineMatches(flags, `^-[a-zA-Z]*[Hu]|^--(hidden|unrestricted)$`)
	for _, start := range starts {
		s.runsUnseenCode = s.runsUnseenCode || start.HasExpansion && !s.runsNoCode(command)
		s.targetUnresolved = s.targetUnresolved || start.HasExpansion && !s.onlyReads(command)
		if command == nil {
			s.listPlainFile(start.Value)
		}
		for _, file := range s.railsBelow(start) {
			below := strings.TrimPrefix(file.path, start.Value)
			switch {
			case !s.spend(judgeCost):
				return
			case !seesHidden && strings.Contains(below, "/."), !fdFinds(args, flags, operands, file):
			case command == nil:
				s.list(file.path)
			default:
				s.judgeCommandOn(command, file.path)
			}
		}
	}
}

// fdFinds reports whether the pattern and the filters of fd let a file through.
func fdFinds(args []Word, flags []string, operands []Word, file foundFile) bool {
	if file.isAny {
		return true
	}
	name := path.Base(file.path)
	for i, a := range args {
		value := args[min(i+1, len(args)-1)].Value
		switch a.Value {
		case "-e", "--extension":
			if path.Ext(name) != "."+strings.TrimPrefix(value, ".") {
				return false
			}
		case "-t", "--type":
			if (value == "d" || value == "directory") != file.isDir {
				return false
			}
		case "-d", "--max-depth":
			if depth, err := strconv.Atoi(value); err == nil && file.depth > depth {
				return false
			}
		case "-E", "--exclude":
			if slices.ContainsFunc(strings.Split(file.path, "/"), func(part string) bool {
				matches, isExact := matchesPattern(value, part, false)
				return matches && isExact
			}) {
				return false
			}
		}
	}
	if len(operands) == 0 || operands[0].HasExpansion {
		return true
	}
	pattern, text := operands[0].Value, name
	if slices.Contains(flags, "-p") || slices.Contains(flags, "--full-path") {
		text = file.path
	}
	if slices.Contains(flags, "-g") || slices.Contains(flags, "--glob") {
		matches, _ := matchesPattern(pattern, text, true)
		return matches
	}
	re, err := regexp.Compile("(?i)" + pattern)
	return err != nil || re.MatchString(text)
}

// listTrackedFiles lists the guard rails that git prints for pathspecs.
func (s *evalState) listTrackedFiles(specs []Word) {
	s.listPlainFile(".")
	for _, name := range s.trackedRails(specs) {
		s.list(name)
	}
	for _, spec := range specs {
		if s.canBeGuardPath(resolvePath(s.goos, s.cwd, slashPath(s.goos, spec.Value))) {
			s.list(spec.Value)
		}
	}
}

// trackedRails returns the guard rails in the index that pathspecs let through.
func (s *evalState) trackedRails(words []Word) []string {
	var names []string
	specs := newPathspecs(words)
	for _, file := range s.railsBelow(Word{Value: "."}) {
		if !s.spend(railCost) {
			return names
		}
		name := strings.TrimPrefix(file.path, "./")
		if !file.isDir && !strings.HasPrefix(name, ".git/") && (file.isAny || isSelected(specs, name)) {
			names = append(names, name)
		}
	}
	return names
}

// listDirectory lists the directories of the guard rails that ls prints.
func (s *evalState) listDirectory(args []Word) {
	flags, dirs := splitFlags(args, noFlagTakesValue)
	s.listPlainFile(".")
	for _, file := range dirs {
		s.listNamed(file, slices.Contains(flags, "-d"))
	}
	if !anyLineMatches(flags, `^-[a-zA-Z0-9]*[aA]|^--(almost-)?all$`) {
		return
	}
	for _, dir := range s.orCurrentDirectory(dirs) {
		for _, file := range s.railsBelow(dir) {
			if s.spend(railCost) && file.depth == 1 {
				s.list(path.Base(file.path))
			}
		}
	}
}

// listNamed lists an argument of ls. A directory stands there with a name behind
// it: who passes on what is in a guard rail means its files.
func (s *evalState) listNamed(file Word, showsItself bool) {
	for _, rail := range s.railsLike(file.Value) {
		s.list(rail)
	}
	name := path.Base(file.Value)
	showsItself = showsItself || hasPattern(name) || path.Ext(strings.TrimLeft(name, ".")) != ""
	switch isRail := s.canBeGuardPath(resolvePath(s.goos, s.cwd, slashPath(s.goos, file.Value))); {
	case isRail && showsItself:
		s.list(file.Value)
	case isRail:
		s.list(file.Value + "/x")
	case showsItself:
		s.print(file.Value + "\n")
	}
}

// railsLike returns the guard rails that the shell puts in place of a pattern.
func (s *evalState) railsLike(pattern string) []string {
	parts := strings.Split(strings.TrimSuffix(slashPath(s.goos, pattern), "/"), "/")
	fixed := slices.IndexFunc(parts, hasPattern)
	if fixed == -1 {
		return nil
	}
	var names []string
	start := cmp.Or(strings.Join(parts[:fixed], "/"), ".")
	for _, file := range s.railsBelow(Word{Value: start}) {
		if !s.spend(railCost) {
			return names
		}
		name := strings.TrimPrefix(file.path, "./")
		if slices.EqualFunc(parts, strings.Split(name, "/"), s.at(start).canName) {
			names = append(names, name)
		}
	}
	return names
}

// pathspec is a pattern by which git selects files, or leaves them out.
type pathspec struct {
	text     string
	excludes bool
	pattern  *regexp.Regexp
	isExact  bool
}

func newPathspecs(words []Word) []pathspec {
	reMagic := regexp.MustCompile(`^:(\([^)]*\)|[!^/]*)`)
	specs := make([]pathspec, len(words))
	for i, w := range words {
		excludes := strings.HasPrefix(w.Value, ":!") || strings.HasPrefix(w.Value, ":^") || strings.HasPrefix(w.Value, ":(exclude")
		specs[i] = pathspec{text: reMagic.ReplaceAllString(w.Value, ""), excludes: excludes}
		specs[i].pattern, specs[i].isExact = compilePattern(specs[i].text, false)
	}
	return specs
}

// isSelected reports whether the pathspecs of git let a file through.
func isSelected(specs []pathspec, name string) bool {
	selected, selects := false, false
	for _, spec := range specs {
		matches := spec.pattern == nil || spec.pattern.MatchString(name)
		matches = matches || spec.text == "" || spec.text == "." || strings.HasPrefix(name, strings.TrimSuffix(spec.text, "/")+"/") || strings.Contains(spec.text, "$")
		if spec.excludes && matches && spec.isExact {
			return false
		}
		selects = selects || !spec.excludes
		selected = selected || !spec.excludes && matches
	}
	return selected || !selects
}

// filterList drops the listed files that a search command does not let through.
func (s *evalState) filterList(name string, args []Word) {
	if len(s.listed) == 0 {
		return
	}
	flags, operands := splitFlags(args, patSearchValue)
	if len(operands) != 1 || operands[0].HasExpansion || anyLineMatches(flags, patSearchesFor) || anyLineMatches(flags, patSearchCounts) {
		return
	}
	pattern := operands[0].Value
	switch {
	case name == "fgrep" || anyLineMatches(flags, `^-[a-zA-Z]*F|^--fixed-strings$`):
		pattern = regexp.QuoteMeta(pattern)
	case name == "grep" && !anyLineMatches(flags, `^-[a-zA-Z]*[EP]|^--(extended|perl)-regexp$`):
		pattern = extendedPattern(pattern)
	}
	if anyLineMatches(flags, `^-[a-zA-Z]*i|^--ignore-case$`) {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return
	}
	inverts := anyLineMatches(flags, `^-[a-zA-Z]*v|^--invert-match$`)
	for _, texts := range [][]string{s.printed, s.inputs} {
		for i, text := range texts {
			if s.listed[text] && re.MatchString(strings.TrimSuffix(text, "\n")) == inverts {
				texts[i] = ""
			}
		}
	}
}

// extendedPattern turns a basic regular expression into an extended one: the
// two swap the meaning of \( and (.
func extendedPattern(basic string) string {
	var out strings.Builder
	for i := 0; i < len(basic); i++ {
		escaped := basic[i] == '\\' && i+1 < len(basic)
		if escaped {
			i++
		}
		if escaped != strings.ContainsRune("+?{}()|", rune(basic[i])) {
			out.WriteByte('\\')
		}
		out.WriteByte(basic[i])
	}
	return out.String()
}

// changeTrees judges a command that changes all that is in a directory when one
// of its flags matches recursive.
func (s *evalState) changeTrees(flags []string, trees []Word, recursive string) {
	if !anyLineMatches(flags, recursive) {
		return
	}
	for _, tree := range trees {
		for _, dir := range s.all() {
			changed := resolvePath(s.goos, dir, slashPath(s.goos, tree.Value))
			isGit := s.at(changed).isName(path.Base(changed), ".git")
			isInHome := s.home != "" && s.canonicalPath(path.Dir(changed)) == s.canonicalPath(s.home)
			if s.holdsRepo(changed) || isGit && (tree.HasExpansion || isInHome) {
				s.writesGuardrail = true
			}
		}
	}
}
