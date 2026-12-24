package core

import (
	"regexp"
	"strings"
)

const (
	patLsFilesValue   = `^-(x|X|-exclude|-exclude-from|-exclude-per-directory|-with-tree|-format)$`
	patLsFilesChanged = `^-[a-z]*[modku]|^--(modified|others|deleted|unmerged|killed)`
	patSearchValue    = `^-([a-zA-Z]*[ABCm]|-(max-count|context|after-context|before-context|include|exclude|exclude-dir|glob|type))$`
	patSearchesFor    = `^-([a-zA-Z]*[ef]|-(regexp|file)(=.*)?)$`
	patSearchCounts   = `^-([a-zA-Z]*[cqlL]|-(count|quiet|silent|files-with.*))$`
)

// listTrackedFiles lists the guard rails that git ls-files prints.
func (s *evalState) listTrackedFiles(args []Word) {
	flags, specs := splitFlags(args, patLsFilesValue)
	if anyLineMatches(flags, patLsFilesChanged) {
		return
	}
	for _, file := range s.railsBelow(Word{Value: "."}) {
		name := strings.TrimPrefix(file.path, "./")
		if !file.isDir && !strings.HasPrefix(name, ".git/") && isSelected(specs, name) {
			s.list(name)
		}
	}
}

// isSelected reports whether the pathspecs of git let a file through.
func isSelected(specs []Word, name string) bool {
	selected, selects := false, false
	for _, spec := range specs {
		text := regexp.MustCompile(`^:(\([^)]*\)|[!^/]*)`).ReplaceAllString(spec.Value, "")
		excludes := strings.HasPrefix(spec.Value, ":!") || strings.HasPrefix(spec.Value, ":^") || strings.HasPrefix(spec.Value, ":(exclude")
		matches, isExact := matchesPattern(text, name, false)
		matches = matches || text == "." || strings.HasPrefix(name, strings.TrimSuffix(text, "/")+"/") || strings.Contains(text, "$")
		if excludes && matches && isExact {
			return false
		}
		selects = selects || !excludes
		selected = selected || !excludes && matches
	}
	return selected || !selects
}

// filterList drops the listed files that a search command does not let through.
func (s *evalState) filterList(name string, args []Word) {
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
