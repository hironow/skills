package core

import (
	"regexp"
	"strings"
)

// patternExpr turns a pattern of the shell, such as *.md or @(a|b), into a
// regular expression. It reports false when that matches more than the pattern.
func patternExpr(pattern string) (expr string, isExact bool) {
	var out strings.Builder
	var groups []string
	isExact = true
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		opensGroup := i+1 < len(pattern) && pattern[i+1] == '('
		switch {
		case c == '\\' && i+1 < len(pattern):
			i++
			out.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		case opensGroup && strings.IndexByte("?*+@!", c) >= 0:
			repeat := string(c)
			if c == '@' {
				repeat = ""
			}
			if c == '!' {
				repeat, isExact = "|.*)", false
				out.WriteString("(?:")
			}
			groups = append(groups, repeat)
			out.WriteString("(?:")
			i++
		case c == '|' && len(groups) > 0:
			out.WriteByte('|')
		case c == ')' && len(groups) > 0:
			out.WriteString(")" + groups[len(groups)-1])
			groups = groups[:len(groups)-1]
		case c == '*':
			out.WriteString(".*")
		case c == '?':
			out.WriteByte('.')
		case c == '[':
			class, size := patternClass(pattern[i:])
			out.WriteString(class)
			i += size - 1
		default:
			out.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	if len(groups) > 0 {
		return ".*", false
	}
	return out.String(), isExact
}

// patternClass turns the class at the start of a pattern, such as [!a-z], into
// one of a regular expression, and returns how long it was.
func patternClass(pattern string) (class string, size int) {
	start := 1
	if len(pattern) > 1 && (pattern[1] == '!' || pattern[1] == '^') {
		start = 2
	}
	end := start
	if end < len(pattern) && pattern[end] == ']' {
		end++
	}
	for end < len(pattern) && pattern[end] != ']' {
		if name := regexp.MustCompile(`^\[:[a-z]+:\]`).FindString(pattern[end:]); name != "" {
			end += len(name) - 1
		}
		end++
	}
	if end >= len(pattern) {
		return `\[`, 1
	}
	inner := strings.NewReplacer(`\`, `\\`, "[:", "[:", "[", `\[`, "]", `\]`, ":]", ":]").Replace(pattern[start:end])
	if start == 2 {
		inner = "^" + inner
	}
	return "[" + inner + "]", end + 1
}

// matchesPattern reports whether a pattern of the shell matches all of a text.
func matchesPattern(pattern, text string, ignoresCase bool) (matches, isExact bool) {
	re, isExact := compilePattern(pattern, ignoresCase)
	return re == nil || re.MatchString(text), isExact
}

// compilePattern returns a pattern of the shell as a regular expression, or nil
// when it is none.
func compilePattern(pattern string, ignoresCase bool) (re *regexp.Regexp, isExact bool) {
	expr, isExact := patternExpr(pattern)
	flags := "(?s)"
	if ignoresCase {
		flags = "(?is)"
	}
	re, err := regexp.Compile(flags + "^(?:" + expr + ")$")
	if err != nil {
		return nil, false
	}
	return re, isExact
}
