package core

import (
	"path"
	"slices"
	"strings"
)

// writtenFiles keeps the texts that the script writes into files, by path.
type writtenFiles struct {
	texts     map[string][]string
	isRunning map[string]bool
}

func newWrittenFiles() writtenFiles {
	return writtenFiles{map[string][]string{}, map[string]bool{}}
}

// filePaths returns the paths that a word can name. One with an unknown part
// stands for itself, so that the same word finds the file again.
func (s *evalState) filePaths(w Word) []string {
	var paths []string
	for _, dir := range s.all() {
		file := s.canonicalPath(resolvePath(s.goos, dir, slashPath(s.goos, w.Value)))
		if !slices.Contains(paths, file) {
			paths = append(paths, file)
		}
	}
	return paths
}

// canonicalPath returns the one name for a path that Windows and Git Bash can
// write in several ways.
func (s *evalState) canonicalPath(file string) string {
	if len(file) > 2 && s.goos == "windows" && file[0] == '/' && file[2] == '/' {
		file = file[1:2] + ":" + file[2:]
	}
	if ignoresCase(s.goos) || onWSLDrive(s.goos, file) {
		file = strings.ToLower(file)
	}
	return file
}

// keepWritten moves what was printed since then into the files that the
// redirects name. A command can pass its input on.
func (s *evalState) keepWritten(redirects []Redirect, since int, isCertain bool) {
	files := outputFiles(redirects)
	if len(files) == 0 {
		return
	}
	texts := slices.Concat(s.inputs, s.printed[since:])
	s.printed = s.printed[:since]
	for _, r := range files {
		s.writeTexts(r.Target, texts, isCertain && !r.appends)
	}
}

func outputFiles(redirects []Redirect) []Redirect {
	var files []Redirect
	for _, r := range redirects {
		if r.IsWrite && !r.isErrorOutput && r.Target.Value != "/dev/stdout" {
			files = append(files, r)
		}
	}
	return files
}

func (s *evalState) writeTexts(file Word, texts []string, replaces bool) {
	for _, name := range s.filePaths(file) {
		old := s.written.texts[name]
		if replaces && s.codeDepth == 0 {
			old = nil
		}
		if s.spend(len(old) + len(texts)) {
			s.written.texts[name] = slices.Concat(old, texts)
		}
	}
}

// textsIn returns what a file can hold: each text that went into it, and all
// of them in a row.
func (s *evalState) textsIn(file Word) []string {
	if len(s.written.texts) == 0 {
		return nil
	}
	var texts []string
	for _, name := range s.filePaths(file) {
		parts := s.written.texts[name]
		if whole := strings.Join(parts, ""); !slices.Contains(parts, whole) {
			parts = append(slices.Clip(parts), whole)
		}
		for _, text := range parts {
			if text == "" {
				continue
			}
			if !s.spend(len(text)) {
				return texts
			}
			texts = append(texts, text)
		}
	}
	return texts
}

// runFile judges a script that the command itself wrote before it runs it.
func (s *evalState) runFile(file Word, args []Word, isSameShell bool) {
	name := s.filePaths(file)[0]
	if s.written.isRunning[name] {
		return
	}
	s.written.isRunning[name] = true
	for _, text := range s.textsIn(file) {
		first, _, _ := strings.Cut(text, "\n")
		switch {
		case strings.HasPrefix(first, "#!") && !strings.Contains(first, "sh"):
		case !isSameShell:
			s.judgeShellCode([]Word{{Value: text}}, args...)
		case len(args) == 0:
			s.judgeCode(text)
		default:
			outer, knewArguments := s.current[argumentList], s.knowsArguments
			lists := argumentLists(args)
			keepsOuter := slices.ContainsFunc(lists, func(list []string) bool { return len(list) == 0 })
			s.replaceArguments(lists, !keepsOuter)
			s.knowsArguments = !keepsOuter && s.areArgumentsKnown(args)
			s.judgeCode(text)
			s.setCurrent(argumentList, outer, false)
			s.knowsArguments = knewArguments
		}
	}
	s.written.isRunning[name] = false
}

// isStandardInput reports whether a path is another name of the input.
func isStandardInput(file string) bool {
	return file == "/dev/stdin" || file == "/dev/fd/0" || file == "/proc/self/fd/0"
}

// passFilesOn follows the texts of written files through a command: one that
// prints its files, copies them, or writes its input.
func (s *evalState) passFilesOn(name string, args []Word, redirects []Redirect) {
	if isSearchCommand(name) {
		s.filterList(name, args)
	}
	s.listSearched(name, args)
	textsIn := func(f Word) []string {
		if isStandardInput(f.Value) {
			return appendTexts(s.inputs, redirects)
		}
		return s.textsIn(f)
	}
	s.passesInput = s.passesInput || !s.hasOwnInput && !readsFile(redirects) && readsInput(name, args)
	switch name {
	case "cat", "head", "tail", "tac", "nl", "sed", "awk", "gawk", "grep", "egrep", "fgrep", "rg", "sort", "uniq", "cut", "envsubst":
		for _, f := range operands(args) {
			for _, text := range textsIn(f) {
				s.print(text)
			}
		}
	case "ls":
		s.listDirectory(args)
	case "tee":
		appends := slices.ContainsFunc(args, func(w Word) bool { return w.Value == "-a" || w.Value == "--append" })
		for _, f := range operands(args) {
			s.writeTexts(f, appendTexts(s.inputs, redirects), !appends)
		}
	case "cp", "mv", "ln", "install":
		files := operands(args)
		for _, f := range files[:max(0, len(files)-1)] {
			target := files[len(files)-1]
			texts := textsIn(f)
			s.writeTexts(target, texts, false)
			target.Value += "/" + path.Base(slashPath(s.goos, f.Value))
			s.writeTexts(target, texts, false)
		}
	}
}
