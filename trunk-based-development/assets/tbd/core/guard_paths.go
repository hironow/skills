package core

import (
	"regexp"
	"strings"
)

const (
	patGuardPath = `(^|/)(\.githooks|\.claude)(/|$)|(^|/)\.tbd/bin(/|$)|(^|/)\.tbd/(config|config\.yaml|tbd\.lock|quarantine)$|(^|/)\.github/workflows(/|$)|(^|/)\.(tbd|github)/?$|(^|/)\.git/(config$|hooks(/|$))`
	patWorktree  = `(^|/)\.claude/worktrees/[^/]+$`
	patDataFile  = `\.(md|txt|json|jsonl|yaml|csv|log|diff|patch)$`
)

func parentDir(p string) string {
	idx := strings.LastIndexByte(p, '/')
	if idx <= 0 {
		return ""
	}
	return p[:idx]
}

func isAbsOrTilde(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~")
}

func hasExpansionText(s string) bool {
	return strings.ContainsAny(s, "$*?[{")
}

func resolvePath(cwd, target string) string {
	var raw string
	if isAbsOrTilde(target) || cwd == "" {
		raw = target
	} else {
		raw = cwd + "/" + target
	}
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
			case last == "":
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
	return strings.Join(kept, "/")
}

func repoRoot(p string, dotGitDirs map[string]bool) string {
	reWorktree := regexp.MustCompile(patWorktree)
	reGuardPath := regexp.MustCompile(patGuardPath)
	dir := parentDir(p)
	root := ""
	for dir != "" {
		if dotGitDirs[dir] {
			if root != "" {
				inside := strings.TrimPrefix(root, dir+"/")
				if reWorktree.MatchString(inside) || !reGuardPath.MatchString(inside+"/") {
					return root
				}
			}
			root = dir
		}
		dir = parentDir(dir)
	}
	if root != "" && !reWorktree.MatchString(root) && reGuardPath.MatchString(parentDir(root)+"/") {
		return ""
	}
	return root
}

func isGuardPath(p string, dotGitDirs map[string]bool) bool {
	rel := p
	if strings.HasPrefix(p, "/") {
		if root := repoRoot(p, dotGitDirs); root != "" {
			rel = strings.TrimPrefix(p, root+"/")
		}
	}
	return regexp.MustCompile(patGuardPath).MatchString(rel)
}

func isNonDataPath(resolved string) bool {
	if resolved == "/dev/null" {
		return false
	}
	if !strings.HasPrefix(resolved, "/") {
		return true
	}
	if strings.Contains(resolved, "/.") {
		return true
	}
	return !regexp.MustCompile(patDataFile).MatchString(resolved)
}

func mentionsGuardPath(cmd string) bool {
	fields := strings.FieldsFunc(cmd, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '\'', '`', ';', '|', '&', '<', '>', '(', ')', '=', '{', '}', ',':
			return true
		default:
			return false
		}
	})
	reGuardPath := regexp.MustCompile(patGuardPath)
	for _, f := range fields {
		if reGuardPath.MatchString(f) {
			return true
		}
	}
	return false
}

func addAncestorDirs(seen map[string]bool, p string) {
	if !strings.HasPrefix(p, "/") {
		return
	}
	for dir := parentDir(p); dir != ""; dir = parentDir(dir) {
		if seen[dir] {
			return
		}
		seen[dir] = true
	}
}
