package core

import (
	"slices"
	"strings"
)

// canBeGuardPath reports whether a path belongs to the guard rails, or can do so
// once the shell has filled in its patterns.
func (g guardPaths) canBeGuardPath(p string) bool {
	return g.isGuardPath(p) || (hasExpansionText(p) || hasPattern(p)) && g.canNameGuardPath(p)
}

// canNameGuardPath matches each part of a path that holds a pattern with the
// names of the guard rails.
func (g guardPaths) canNameGuardPath(p string) bool {
	parts := strings.Split(strings.Trim(g.inRepo(p), "/"), "/")
	for i, part := range parts {
		for _, dir := range guardDirs() {
			if !g.canName(part, dir) {
				continue
			}
			inner := parts[i+1:]
			names := guardedNames(dir)
			switch {
			case names == nil:
				return true
			case len(inner) == 0:
				if dir != ".git" {
					return true
				}
			case slices.ContainsFunc(names, func(name string) bool {
				return g.canName(inner[0], name) && (len(inner) == 1 || isGuardDir(name))
			}):
				return true
			}
		}
	}
	return false
}

func guardDirs() []string {
	return []string{".githooks", ".claude", ".tbd", ".github", ".git"}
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
// run knows can be anything, but a pattern has to spell the dot of a hidden name.
func (g guardPaths) canName(part, name string) bool {
	known, _, isUnknown := strings.Cut(part, "$")
	if isUnknown {
		if known == "." {
			return false
		}
		part = known + "*"
	}
	if !hasPattern(part) {
		return part == name || ignoresCase(g.goos) && strings.EqualFold(part, name)
	}
	spellsDot := name[0] != '.' || g.matchesDots || part[0] == '.'
	if !spellsDot && !strings.Contains(part, "(") {
		return false
	}
	matches, isExact := matchesPattern(part, name, ignoresCase(g.goos))
	return matches && (isExact || spellsDot)
}

func hasPattern(text string) bool {
	return strings.ContainsAny(text, "*?[(")
}

// noteGlobOptions records an option that lets * match hidden names.
func (s *evalState) noteGlobOptions(args []Word) {
	for _, a := range args {
		switch strings.ToLower(strings.ReplaceAll(a.Value, "_", "")) {
		case "dotglob", "globdots":
			s.matchesDots = true
		}
	}
}
