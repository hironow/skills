package core

import (
	"path"
	"slices"
	"strings"
)

// searchTool tells what the short flags of a search command mean: those that
// take a value, that stand for the pattern, and that leave out the names.
type searchTool struct {
	values      string
	patterns    string
	silent      string
	skipsHidden bool
	isRecursive bool
}

func searchToolOf(name string) searchTool {
	switch name {
	case "grep", "egrep", "fgrep":
		return searchTool{values: "ABCDdefm", patterns: "ef", silent: "qh"}
	case "git grep":
		return searchTool{values: "ABCefm", patterns: "ef", silent: "qh", isRecursive: true}
	case "rg":
		return searchTool{values: "ABCEMTdefgjmrt", patterns: "ef", silent: "qhI", skipsHidden: true, isRecursive: true}
	case "ag":
		return searchTool{values: "ABCGgmp", patterns: "g", skipsHidden: true, isRecursive: true}
	case "ack":
		return searchTool{values: "ABCgm", patterns: "fg", silent: "h", isRecursive: true}
	default:
		return searchTool{}
	}
}

// search is a call of a search command: the values of each flag, and the files
// and directories in which it looks.
type search struct {
	searchTool
	flags  map[string][]string
	starts []Word
}

func newSearch(name string, args []Word) search {
	found := search{searchTool: searchToolOf(name), flags: map[string][]string{}}
	found.readArguments(args)
	if !found.hasLetter(found.patterns) && !found.has("regexp", "file", "files") {
		found.starts = found.starts[min(1, len(found.starts)):]
	}
	found.isRecursive = found.isRecursive || found.has("r", "R", "recursive", "dereference-recursive") ||
		slices.Contains(found.valuesOf("d", "directories"), "recurse")
	return found
}

func (f *search) readArguments(args []Word) {
	for i := 0; i < len(args); i++ {
		text := args[i].Value
		next := func() string {
			i++
			return args[min(i, len(args)-1)].Value
		}
		switch {
		case text == "--":
			f.starts = append(f.starts, args[i+1:]...)
			return
		case text == "-" || !strings.HasPrefix(text, "-"):
			f.starts = append(f.starts, args[i])
		case strings.HasPrefix(text, "--"):
			name, value, isJoined := strings.Cut(text[2:], "=")
			if !isJoined && searchTakesValue(name) {
				value = next()
			}
			f.flags[name] = append(f.flags[name], value)
		default:
			for text = text[1:]; text != ""; text = text[1:] {
				if !strings.Contains(f.values, text[:1]) {
					f.flags[text[:1]] = append(f.flags[text[:1]], "")
					continue
				}
				value := text[1:]
				if value == "" {
					value = next()
				}
				f.flags[text[:1]] = append(f.flags[text[:1]], value)
				break
			}
		}
	}
}

func searchTakesValue(name string) bool {
	switch name {
	case "max-count", "context", "after-context", "before-context", "include", "exclude", "exclude-dir", "exclude-from", "regexp", "file",
		"directories", "devices", "label", "binary-files", "glob", "iglob", "type", "type-not", "type-add", "type-clear", "threads", "replace",
		"encoding", "max-columns", "max-depth", "sort", "sortr", "colors", "ignore-file", "max-filesize", "path-separator", "engine",
		"context-separator", "ignore-dir", "ignore", "file-search-regex", "depth":
		return true
	default:
		return false
	}
}

func (f search) has(names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return len(f.flags[name]) > 0 })
}

func (f search) hasLetter(letters string) bool {
	return f.has(strings.Split(letters, "")...)
}

func (f search) valuesOf(names ...string) []string {
	var values []string
	for _, name := range names {
		values = append(values, f.flags[name]...)
	}
	return values
}

// namesFiles reports whether the output holds the names of the files.
func (f search) namesFiles() bool {
	if f.hasLetter(f.silent) || f.has("quiet", "silent", "no-filename") {
		return false
	}
	return f.isRecursive || len(f.starts) > 1 || f.has("l", "L", "H", "files-with-matches", "files-without-match", "with-filename")
}

// listSearched lists the guard rails that a search command names in its output.
func (s *evalState) listSearched(name string, args []Word) {
	if searchToolOf(name).values == "" {
		return
	}
	found := newSearch(name, args)
	readsInput := len(found.starts) == 0 && found.skipsHidden && len(s.inputs) > 0
	if !found.namesFiles() || readsInput {
		return
	}
	if !found.isRecursive {
		s.listPlainFile(".")
		for _, start := range found.starts {
			if s.canBeGuardPath(resolvePath(s.goos, s.cwd, slashPath(s.goos, start.Value))) {
				s.list(start.Value)
			}
		}
		return
	}
	ownStart, named := "", len(found.starts)
	if found.starts = s.orCurrentDirectory(found.starts); len(found.starts) > named {
		ownStart = "./"
	}
	filter := found.filter()
	for _, start := range found.starts {
		s.listPlainFile(start.Value)
		above := strings.TrimSuffix(slashPath(s.goos, start.Value), "/") + "/"
		for _, file := range s.railsBelow(start) {
			if !s.spend(judgeCost) {
				return
			}
			if !file.isDir && filter.letsThrough(strings.TrimPrefix(file.path, above), file.isAny) {
				s.list(strings.TrimPrefix(file.path, ownStart))
			}
		}
	}
}

// searchFilter tells into which files below its start a search looks. Without
// patterns in files or types, all of them match.
type searchFilter struct {
	files         []string
	types         []string
	excludedFiles []string
	excludedDirs  []string
	excludedPaths []string
	seesHidden    bool
}

func (f search) filter() searchFilter {
	filter := searchFilter{
		files:         f.valuesOf("include"),
		excludedFiles: f.valuesOf("exclude"),
		excludedDirs:  f.valuesOf("exclude-dir", "ignore-dir"),
		seesHidden:    !f.skipsHidden || f.has(".", "hidden") || len(f.valuesOf("u", "unrestricted")) > 1,
	}
	for _, glob := range f.valuesOf("glob", "iglob") {
		filter.addGlob(glob)
	}
	if strings.Contains(f.values, "t") {
		for _, glob := range f.valuesOf("g") {
			filter.addGlob(glob)
		}
	}
	for _, name := range f.valuesOf("t", "type") {
		filter.types = append(filter.types, "*."+name)
		if name == "yaml" {
			filter.types = append(filter.types, "*.yml")
		}
	}
	if f.has("type-add") || slices.Contains(filter.types, "*.all") {
		filter.types = nil
	}
	return filter
}

func (f *searchFilter) addGlob(glob string) {
	switch excluded, isExcluded := strings.CutPrefix(glob, "!"); {
	case !isExcluded:
		f.files = append(f.files, glob)
	case strings.Contains(excluded, "/"):
		f.excludedPaths = append(f.excludedPaths, strings.TrimPrefix(excluded, "/"))
	default:
		f.excludedFiles = append(f.excludedFiles, excluded)
		f.excludedDirs = append(f.excludedDirs, excluded)
	}
}

// letsThrough reports whether a search can look into a file. A pattern of rg
// for a hidden directory also shows it.
func (f searchFilter) letsThrough(below string, isAny bool) bool {
	dirs, name := path.Split(below)
	for dir := range strings.SplitSeq(strings.TrimSuffix(dirs, "/"), "/") {
		isHidden := strings.HasPrefix(dir, ".") && !f.seesHidden
		if surelyMatches(f.excludedDirs, dir) || isHidden && !canMatch(f.files, dir) {
			return false
		}
	}
	if isAny {
		return true
	}
	return !surelyMatches(f.excludedFiles, name) && !surelyMatches(f.excludedPaths, below) &&
		(len(f.files) == 0 || canMatch(f.files, name, below)) && (len(f.types) == 0 || canMatch(f.types, name))
}

func canMatch(patterns []string, texts ...string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		return slices.ContainsFunc(texts, func(text string) bool {
			matches, _ := matchesPattern(pattern, text, true)
			return matches || strings.ContainsAny(pattern, "$`")
		})
	})
}

func surelyMatches(patterns []string, text string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		matches, isExact := matchesPattern(pattern, text, false)
		return matches && isExact
	})
}
