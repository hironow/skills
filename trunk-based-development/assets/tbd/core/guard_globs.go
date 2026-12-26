package core

import (
	"slices"
	"strings"
)

// canBeGuardPath reports whether a path belongs to the guard rails, or can do so
// once the shell has filled in its patterns.
func (g guardPaths) canBeGuardPath(p string) bool {
	return holdsGuardName(g.inRepo(p), g.at(p).canName)
}

// namesGuardRail reports whether a path names a guard rail, a file below one or
// a directory that holds some.
func (g guardPaths) namesGuardRail(p string) bool {
	return holdsGuardName(p, g.isName)
}

func holdsGuardName(p string, isName func(part, name string) bool) bool {
	dirs := guardDirs()
	for isMore := true; isMore; {
		var part string
		part, p, isMore = strings.Cut(p, "/")
		for _, dir := range dirs {
			if isName(part, dir) && holdsGuardedName(dir, p, isName) {
				return true
			}
		}
	}
	return false
}

// holdsGuardedName reports whether a path in a directory of guard rails is one
// of them. The directory itself counts, except .git. Claude Code keeps its own
// notes about each project in .claude/projects.
func holdsGuardedName(dir, inner string, isName func(part, name string) bool) bool {
	names := guardedNames(dir)
	first, rest, _ := strings.Cut(inner, "/")
	if dir == ".claude" && first == "projects" && !strings.ContainsAny(rest, "$`(") && !strings.Contains("/"+rest, "/.") {
		return false
	}
	if names == nil || inner == "" {
		return dir != ".git"
	}
	return slices.ContainsFunc(names, func(name string) bool {
		return isName(first, name) && (rest == "" || isGuardDir(name))
	})
}

func guardDirs() []string {
	return []string{".githooks", ".claude", ".tbd", ".github", ".git"}
}

// namesGuardDir reports whether a text holds the name of a directory of guard rails.
func namesGuardDir(text string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(guardDirs(), func(dir string) bool { return strings.Contains(text, dir) })
}

// guardedNames returns the guarded names in a directory, or nil when all are.
func guardedNames(dir string) []string {
	switch dir {
	case ".tbd":
		return []string{"bin", "config", "config.yaml", "tbd.lock", "quarantine"}
	case ".github":
		return []string{"workflows"}
	case ".git":
		return []string{"hooks", "config"}
	default:
		return nil
	}
}

func isGuardDir(name string) bool {
	return name == "bin" || name == "workflows" || name == "hooks"
}

// canName reports whether part of a path can stand for a name. What only the
// run knows can be anything, also nothing, but a pattern has to spell the dot of
// a hidden name.
func (g guardPaths) canName(part, name string) bool {
	known, _, isUnknown := strings.Cut(part, "$")
	switch {
	case isUnknown && known == ".":
		return false
	case isUnknown && known == "" && strings.HasSuffix(part, name):
		return true
	case isUnknown:
		part = known + "*"
	}
	if !hasPattern(part) {
		return g.isName(part, name)
	}
	spellsDot := name[0] != '.' || g.matchesDots || part[0] == '.'
	if !spellsDot && !strings.Contains(part, "(") {
		return false
	}
	matches, isExact := matchesPattern(part, name, g.anyCase)
	return matches && (isExact || spellsDot)
}

func (g guardPaths) isName(part, name string) bool {
	return part == name || g.anyCase && strings.EqualFold(part, name)
}

func hasPattern(text string) bool {
	return strings.ContainsAny(text, "*?[(")
}

// noteGlobOptions records an option that lets * match hidden names, or that
// drops a pattern without a match.
func (s *evalState) noteGlobOptions(args []Word) {
	clear(s.railsFound)
	for _, a := range args {
		switch strings.ToLower(strings.ReplaceAll(a.Value, "_", "")) {
		case "dotglob", "globdots":
			s.matchesDots = true
		case "nullglob":
			s.dropsPatterns = true
		}
	}
}
