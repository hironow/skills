package core

import (
	"regexp"
	"strings"
)

const (
	patGuardPath = `(^|/)(\.githooks|\.claude)(/|$)|(^|/)\.tbd/bin(/|$)|(^|/)\.tbd/(config|config\.yaml|tbd\.lock|quarantine)$|(^|/)\.github/workflows(/|$)|(^|/)\.(tbd|github)/?$|(^|/)\.git/(config$|hooks(/|$))`
	patWorktree  = `(^|/)\.claude/worktrees/[^/]+$`
	patFallback  = `\$\{\w+(\[[^]]*\])?:?[-+=?]`
	patDataFile  = `\.(md|txt|json|jsonl|yaml|csv|log|diff|patch)$`
)

// ignoresCase reports whether the system's usual file system finds a file by
// its name in any letter case.
func ignoresCase(goos string) bool {
	return goos == "windows" || goos == "darwin"
}

func pathPattern(goos, pattern string) *regexp.Regexp {
	if ignoresCase(goos) {
		pattern = "(?i)" + pattern
	}
	return regexp.MustCompile(pattern)
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isDriveRoot(p string) bool {
	return len(p) == 2 && isASCIILetter(p[0]) && p[1] == ':'
}

func isDriveAbs(goos, p string) bool {
	return goos == "windows" && len(p) >= 3 && isDriveRoot(p[:2]) && p[2] == '/'
}

func isAbsPath(goos, p string) bool {
	return strings.HasPrefix(p, "/") || isDriveAbs(goos, p)
}

func parentDir(p string) string {
	idx := strings.LastIndexByte(p, '/')
	if idx <= 0 {
		return ""
	}
	if isDriveRoot(p[:idx]) {
		if idx == len(p)-1 {
			return ""
		}
		return p[:idx+1]
	}
	return p[:idx]
}

// slashPath reads a path from a Bash command the way Git Bash passes it on:
// on Windows a backslash that survives quoting separates directories. A run of
// them is one separator, escaped again for each shell the text goes through.
func slashPath(goos, p string) string {
	if goos != "windows" {
		return p
	}
	return regexp.MustCompile(`\\+`).ReplaceAllString(p, "/")
}

func isAbsOrTilde(goos, p string) bool {
	return isAbsPath(goos, p) || strings.HasPrefix(p, "~")
}

func hasExpansionText(s string) bool {
	return strings.ContainsAny(s, "$*?[{")
}

func resolvePath(goos, cwd, target string) string {
	var raw string
	if isAbsOrTilde(goos, target) || cwd == "" {
		raw = target
	} else {
		raw = cwd + "/" + target
	}
	driveAbs := isDriveAbs(goos, raw)
	parts := strings.Split(raw, "/")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case ".":
		case "":
			if len(kept) == 0 {
				kept = append(kept, "")
			}
		case "..":
			if len(kept) == 0 {
				kept = append(kept, "..")
				continue
			}
			last := kept[len(kept)-1]
			switch {
			case last == "" || (driveAbs && len(kept) == 1):
			case last == ".." || strings.HasPrefix(last, "~"):
				kept = append(kept, "..")
			default:
				kept = kept[:len(kept)-1]
			}
		default:
			kept = append(kept, part)
		}
	}
	if len(kept) == 1 && kept[0] == "" {
		return "/"
	}
	if driveAbs && len(kept) == 1 {
		return kept[0] + "/"
	}
	return strings.Join(kept, "/")
}

func repoRoot(goos, p string, dotGitDirs map[string]bool) string {
	reWorktree := pathPattern(goos, patWorktree)
	reGuardPath := pathPattern(goos, patGuardPath)
	dir := parentDir(p)
	root := ""
	for dir != "" {
		if dotGitDirs[dir] {
			if root != "" {
				inside := strings.TrimPrefix(root, strings.TrimSuffix(dir, "/")+"/")
				if reWorktree.MatchString(inside) || !reGuardPath.MatchString(inside+"/") {
					return root
				}
			}
			root = dir
		}
		dir = parentDir(dir)
	}
	if root != "" && !reWorktree.MatchString(root) && reGuardPath.MatchString(strings.TrimSuffix(parentDir(root), "/")+"/") {
		return ""
	}
	return root
}

func isGuardPath(goos, p string, dotGitDirs map[string]bool) bool {
	rel := p
	if isAbsPath(goos, p) {
		if root := repoRoot(goos, p, dotGitDirs); root != "" {
			rel = strings.TrimPrefix(p, strings.TrimSuffix(root, "/")+"/")
		}
	}
	return pathPattern(goos, patGuardPath).MatchString(rel)
}

func isNonDataPath(goos, resolved string) bool {
	if resolved == "/dev/null" {
		return false
	}
	if !isAbsPath(goos, resolved) {
		return true
	}
	if strings.Contains(resolved, "/.") {
		return true
	}
	return !regexp.MustCompile(patDataFile).MatchString(resolved)
}

func mentionsGuardPath(goos, cmd string) bool {
	cmd = regexp.MustCompile(patFallback).ReplaceAllString(cmd, " ")
	fields := strings.FieldsFunc(slashPath(goos, cmd), func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '\'', '`', ';', '|', '&', '<', '>', '(', ')', '=', '{', '}', ',':
			return true
		default:
			return false
		}
	})
	reGuardPath := pathPattern(goos, patGuardPath)
	for _, f := range fields {
		if reGuardPath.MatchString(f) || reGuardPath.MatchString(resolvePath(goos, "", f)) {
			return true
		}
	}
	return false
}

func addAncestorDirs(goos string, seen map[string]bool, p string) {
	if !isAbsPath(goos, p) {
		return
	}
	for dir := parentDir(p); dir != ""; dir = parentDir(dir) {
		if seen[dir] {
			return
		}
		seen[dir] = true
	}
}
