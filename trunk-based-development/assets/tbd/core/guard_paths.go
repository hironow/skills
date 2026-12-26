package core

import (
	"path"
	"regexp"
	"strings"
)

const (
	patWorktree  = `(^|/)\.claude/worktrees/[^/]+$`
	driveLetters = "abcdefghijklmnopqrstuvwxyz"
	patFallback  = `\$\{\w+(\[[^]]*\])?:?[-+=?]`
)

// guardPaths tells which paths belong to the guard rails.
type guardPaths struct {
	goos       string
	dotGitDirs map[string]bool
	worktree   *regexp.Regexp
	anyCase    bool
	seesDrive  bool

	matchesDots bool
}

func newGuardPaths(goos string, dotGitDirs map[string]bool) guardPaths {
	return guardPaths{goos: goos, dotGitDirs: dotGitDirs, worktree: regexp.MustCompile(patWorktree), anyCase: ignoresCase(goos)}
}

func (g guardPaths) isWorktree(p string) bool {
	if g.anyCase {
		p = strings.ToLower(p)
	}
	return g.worktree.MatchString(p)
}

// at returns the guard rails as the file system that holds p names them.
func (g guardPaths) at(p string) guardPaths {
	g.anyCase = g.anyCase || onWSLDrive(g.goos, p)
	return g
}

// ignoresCase reports whether the system's usual file system finds a file by
// its name in any letter case.
func ignoresCase(goos string) bool {
	return goos == "windows" || goos == "darwin"
}

// onWSLDrive reports whether p is, or can be, on a Windows drive that WSL mounts
// at its default place. Case is ignored there, unlike on the rest of the system.
func onWSLDrive(goos, p string) bool {
	inner, isMount := strings.CutPrefix(p, "/mnt/")
	drive, _, _ := strings.Cut(inner, "/")
	return goos == "linux" && isMount && (isDriveLetter(drive) || strings.ContainsAny(drive, "$`") || hasPattern(drive))
}

func isDriveLetter(name string) bool {
	return len(name) == 1 && strings.Contains(driveLetters, strings.ToLower(name))
}

func isDriveRoot(p string) bool {
	letter, isDrive := strings.CutSuffix(p, ":")
	return isDrive && isDriveLetter(letter)
}

func isDriveAbs(goos, p string) bool {
	drive, _, isAbs := strings.Cut(p, "/")
	return goos == "windows" && isAbs && isDriveRoot(drive)
}

func isAbsPath(goos, p string) bool {
	return strings.HasPrefix(p, "/") || isDriveAbs(goos, p)
}

func parentDir(p string) string {
	switch dir := p[:max(0, strings.LastIndexByte(p, '/'))]; {
	case !isDriveRoot(dir):
		return dir
	case p == dir+"/":
		return ""
	default:
		return dir + "/"
	}
}

// slashPath reads a path from a Bash command the way Git Bash passes it on:
// on Windows a backslash that survives quoting separates directories. A run of
// them is one separator, escaped again for each shell the text goes through.
func slashPath(goos, p string) string {
	if goos != "windows" {
		return p
	}
	for strings.Contains(p, `\\`) {
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	return strings.ReplaceAll(p, `\`, "/")
}

// DiskPath returns where a directory of a Bash command is on the disk. ~ is the
// home directory, and Git Bash names the drives /c and the temporary directory /tmp.
func DiskPath(goos, dir, home, temp string) string {
	first, rest, _ := strings.Cut(strings.TrimPrefix(dir, "/"), "/")
	switch isRooted := strings.HasPrefix(dir, "/"); {
	case !isRooted && first == "~":
		return strings.TrimSuffix(home+"/"+rest, "/")
	case goos != "windows" || !isRooted:
		return dir
	case first == "tmp":
		return strings.TrimSuffix(temp+"/"+rest, "/")
	case isDriveLetter(first):
		return first + ":/" + rest
	default:
		return dir
	}
}

func isAbsOrTilde(goos, p string) bool {
	return isAbsPath(goos, p) || strings.HasPrefix(p, "~")
}

func hasExpansionText(s string) bool {
	return strings.ContainsAny(s, "$*?[{")
}

// fileName returns the name under which the system finds a part of a path.
// Windows ignores dots and spaces at the end of a path, and a dot at the end of
// a part; both are ignored everywhere here, except in a name of nothing else.
// NTFS reads what follows a colon as a stream of the same file or directory. A
// colon with an unknown part behind it stays, because that can hold a path.
func fileName(goos, part string) string {
	if goos != "windows" || isDriveRoot(part) {
		return part
	}
	name := strings.TrimRight(withoutStream(strings.TrimRight(part, ". ")), ". ")
	if name == "" {
		return part
	}
	return name
}

func withoutStream(name string) string {
	file, rest, _ := strings.Cut(name, ":")
	stream, kind, hasKind := strings.Cut(rest, ":")
	switch {
	case strings.ContainsAny(file, "$`{(["):
		return name
	case hasKind && !strings.EqualFold(kind, "$DATA") && !strings.EqualFold(kind, "$INDEX_ALLOCATION"):
		return name
	case strings.ContainsAny(stream, "$`") && !strings.EqualFold(stream, "$I30"):
		return name
	default:
		return file
	}
}

// resolvePath returns where a target is, seen from cwd. On Windows, C:name is
// in the current directory of that drive, which counts as cwd here.
func resolvePath(goos, cwd, target string) string {
	if goos == "windows" && len(target) > 2 && isDriveRoot(target[:2]) && target[2] != '/' {
		target = target[2:]
	}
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
			kept = append(kept, fileName(goos, part))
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

func (g guardPaths) repoRoot(p string) string {
	g = g.at(p)
	dir := parentDir(p)
	root := ""
	for dir != "" {
		if g.dotGitDirs[dir] {
			if root != "" {
				inside := strings.TrimPrefix(root, strings.TrimSuffix(dir, "/")+"/")
				if g.isWorktree(inside) || !g.namesGuardRail(inside) {
					return root
				}
			}
			root = dir
		}
		dir = parentDir(dir)
	}
	if root != "" && !g.isWorktree(root) && g.namesGuardRail(parentDir(root)) {
		return ""
	}
	return root
}

func (g guardPaths) isGuardPath(p string) bool {
	return g.at(p).namesGuardRail(g.inRepo(p))
}

// inRepo returns a path as it stands in its repository.
func (g guardPaths) inRepo(p string) string {
	if isAbsPath(g.goos, p) {
		if root := g.repoRoot(p); root != "" {
			return strings.TrimPrefix(p, strings.TrimSuffix(root, "/")+"/")
		}
	}
	return p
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
	switch path.Ext(resolved) {
	case ".md", ".txt", ".json", ".jsonl", ".yaml", ".csv", ".log", ".diff", ".patch":
		return false
	default:
		return true
	}
}

// mentionsGuardPath looks for a guard rail in the text of a command. A command
// that names a drive where case is ignored, or runs on one, ignores it for all of it.
func (g guardPaths) mentionsGuardPath(cmd string) bool {
	cmd = regexp.MustCompile(patFallback).ReplaceAllString(cmd, " ")
	fields := strings.FieldsFunc(slashPath(g.goos, cmd), func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '\'', '`', ';', '|', '&', '<', '>', '(', ')', '=', '{', '}', ',':
			return true
		default:
			return false
		}
	})
	g.anyCase = g.anyCase || g.seesDrive
	resolved := make([]string, len(fields))
	for i, f := range fields {
		resolved[i] = resolvePath(g.goos, "", f)
		g = g.at(resolved[i])
	}
	for i, f := range fields {
		if g.namesGuardRail(f) || g.namesGuardRail(resolved[i]) {
			return true
		}
	}
	return false
}

func addAncestorDirs(goos string, seen map[string]bool, p string) {
	if !isAbsOrTilde(goos, p) {
		return
	}
	for dir := parentDir(p); dir != ""; dir = parentDir(dir) {
		if seen[dir] {
			return
		}
		seen[dir] = true
	}
}
