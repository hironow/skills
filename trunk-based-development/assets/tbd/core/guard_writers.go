package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	patPatchedFile    = `(?m)^(?:---|\+\+\+|rename to|copy to|\*\*\* (?:Add|Update|Delete) File:|\*\*\* Move to:) +"?([^"\t\r\n]+)`
	patReadsPatchOnly = `^--(stat|numstat|summary|check)$`
	patOtherHost      = `^[^/]{2,}:`
	patCopyValue      = `^-([a-zA-Z]*[eTBMfFiJloPS]|-(exclude|exclude-from|include|include-from|filter|files-from|rsh|rsync-path|temp-dir|compare-dest|copy-dest|link-dest|backup-dir|suffix|bwlimit|port|password-file|log-file|chmod|chown|max-size|min-size|timeout))$`
	patSedWrites      = `(?:^|[;{}\n0-9$/|,!][gpiI]*)[ \t]*[wW][ \t]+([^\n;}]+)`
	patSedRuns        = `(?:^|[;{\n0-9$/])[ \t]*e[ \t]+([^\n]+)`
)

// judgeWriter judges the files that a program writes when its arguments name them.
func (s *evalState) judgeWriter(name string, args []Word) {
	flags, _ := splitFlags(args, noFlagTakesValue)
	files := operands(args)
	switch name {
	case "curl":
		s.writeFlagValues(args, "oD", "--output", "--output-dir", "--dump-header")
		if hasFlag(flags, "--remote-name", "--remote-n") || anyLineMatches(flags, `^-[a-zA-Z#]*O`) {
			s.writeDownloads(files)
		}
	case "wget":
		s.writeFlagValues(args, "OoaP", "--output-document", "--output-file", "--append-output", "--directory-prefix")
		s.writeDownloads(files)
	case "sort":
		s.writeFlagValues(args, "o", "--output")
	case "tar", "bsdtar":
		s.judgeTar(args)
	case "unzip":
		if !anyLineMatches(flags, `^-[a-zA-Z]*[lptvzZ]`) {
			s.writeAllOperands(args)
			s.extractInto(anyLineMatches(flags, `^-[a-zA-Z]*d`))
		}
	case "7z", "7za", "7zr", "7zz":
		if len(files) > 0 && (files[0].Value == "x" || files[0].Value == "e") {
			s.writeFlagValues(args, "o")
			s.extractInto(anyLineMatches(flags, `^-o`))
		}
	case "rsync", "scp":
		flags, files = splitFlags(args, patCopyValue)
		if len(files) > 0 && !regexp.MustCompile(patOtherHost).MatchString(files[len(files)-1].Value) {
			s.writeCopies(files)
			s.changeTrees(flags, files[len(files)-1:], `^--del`)
		}
	case "patch":
		s.writeFlagValues(args, "od", "--output", "--directory")
		s.writeAllOperands(args)
		s.readsPatch = true
	case "apply_patch":
		s.readsPatch = true
	case "ed", "ex", "vi", "vim", "nvim", "nano", "emacs", "sponge", "split", "dos2unix", "unix2dos", "rename":
		s.writeAllOperands(args)
	case "sd":
		s.writeAllOperands(files[min(2, len(files)):])
	default:
		if changesInPlace(name, flags, files) {
			s.writeAllOperands(args)
		}
	}
}

// changesInPlace reports whether a program writes back the files that it reads.
func changesInPlace(name string, flags []string, files []Word) bool {
	switch name {
	case "awk", "gawk":
		return slices.ContainsFunc(files, func(w Word) bool { return w.Value == "inplace" }) || slices.Contains(flags, "-iinplace")
	case "yq":
		return anyLineMatches(flags, `^-[a-zA-Z]*i|^--inplace`)
	case "gofmt", "goimports", "gofumpt", "shfmt", "prettier":
		return anyLineMatches(flags, `^--?w`)
	default:
		return anyLineMatches(flags, `^--(write|fix|in-?place)$`)
	}
}

// writeFlagValues judges the path that a flag names: -o PATH, -oPATH, --output PATH, --output=PATH.
func (s *evalState) writeFlagValues(args []Word, short string, long ...string) {
	for i, a := range args {
		name, value, hasValue := strings.Cut(a.Value, "=")
		if strings.HasPrefix(name, "--") {
			if len(name) < 5 || !slices.ContainsFunc(long, func(l string) bool { return strings.HasPrefix(l, name) }) {
				continue
			}
		} else {
			at := strings.IndexAny(a.Value, short)
			if !strings.HasPrefix(a.Value, "-") || at < 0 {
				continue
			}
			value = a.Value[at+1:]
			hasValue = value != ""
		}
		switch {
		case hasValue:
			s.writeTarget(Word{Value: value, HasExpansion: a.HasExpansion})
		case i+1 < len(args):
			s.writeTarget(args[i+1])
		}
	}
}

// writeDownloads judges the files that a download leaves in the directory
// under the last name of each URL.
func (s *evalState) writeDownloads(urls []Word) {
	for _, u := range urls {
		address, _, _ := strings.Cut(u.Value, "?")
		file := path.Base(address)
		if u.HasExpansion {
			file = "x"
		}
		s.writeTarget(Word{Value: file})
	}
}

func (s *evalState) judgeTar(args []Word) {
	args = slices.Clone(args)
	if len(args) > 0 && !strings.HasPrefix(args[0].Value, "-") {
		args[0].Value = "-" + args[0].Value
	}
	flags, _ := splitFlags(args, noFlagTakesValue)
	switch {
	case anyLineMatches(flags, `^-[a-zA-Z]*x`) || hasFlag(flags, "--extract", "--ext") || hasFlag(flags, "--get", "--get"):
		s.writeFlagValues(args, "C", "--directory")
		s.writeAllOperands(args)
		s.extractInto(anyLineMatches(flags, `^-[a-zA-Z]*C|^--directory`))
	case !anyLineMatches(flags, `^-[a-zA-Z]*t`) && !hasFlag(flags, "--list", "--li"):
		s.writeFlagValues(args, "f", "--file")
	}
}

// extractInto judges the directory that an archive goes to when no flag names one.
func (s *evalState) extractInto(isNamed bool) {
	if !isNamed {
		s.writeTarget(Word{Value: "."})
	}
}

// judgeSedScripts judges the files that the command w of sed writes, and the
// commands that e runs.
func (s *evalState) judgeSedScripts(args []Word) {
	for _, script := range sedScripts(args) {
		for _, m := range regexp.MustCompile(patSedWrites).FindAllStringSubmatch(script, -1) {
			for _, dir := range s.all() {
				file := resolvePath(s.goos, dir, slashPath(s.goos, m[1]))
				s.writesGuardrail = s.writesGuardrail || s.canBeGuardPath(file)
			}
		}
		for _, m := range regexp.MustCompile(patSedRuns).FindAllStringSubmatch(script, -1) {
			s.judgeShellCode([]Word{{Value: m[1]}})
		}
		if text, flags, _ := sedSubstitution(script); strings.Contains(flags, "e") {
			s.judgeShellCode([]Word{{Value: text}})
			s.runsUnseenCode = true
		}
	}
}

// sedSubstitution returns the new text and the flags of a script that is one
// s/old/new/flags, with any character as the separator.
func sedSubstitution(script string) (text, flags string, ok bool) {
	script = strings.TrimLeft(script, "0123456789$, ")
	if len(script) < 2 || script[0] != 's' {
		return "", "", false
	}
	separator := script[1]
	var parts []string
	start := 2
	for i := start; i < len(script) && len(parts) < 2; i++ {
		switch script[i] {
		case '\\':
			i++
		case separator:
			parts = append(parts, script[start:i])
			start = i + 1
		}
	}
	if len(parts) < 2 {
		return "", "", false
	}
	return parts[1], script[start:], true
}

func sedScripts(args []Word) []string {
	var scripts, operands []string
	for i := 0; i < len(args); i++ {
		v := args[i].Value
		script, isJoined := strings.CutPrefix(v, "--expression=")
		switch {
		case isJoined:
			scripts = append(scripts, script)
		case v == "--expression" || strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.HasSuffix(v, "e"):
			if i++; i < len(args) {
				scripts = append(scripts, args[i].Value)
			}
		case !strings.HasPrefix(v, "-"):
			operands = append(operands, v)
		}
	}
	if len(scripts) == 0 && len(operands) > 0 {
		return operands[:1]
	}
	return scripts
}

// writeCopies judges the last operand and the names that the others get when
// it is a directory.
func (s *evalState) writeCopies(files []Word) {
	if len(files) == 0 {
		return
	}
	target := files[len(files)-1]
	s.writeTarget(target)
	s.writeCopiedNames(target, files[:len(files)-1])
}

func (s *evalState) writeCopiedNames(target Word, files []Word) {
	for _, f := range files {
		name := path.Base(slashPath(s.goos, f.Value))
		for _, dir := range s.all() {
			copied := resolvePath(s.goos, dir, slashPath(s.goos, target.Value)+"/"+name)
			if s.collectOnly {
				addAncestorDirs(s.goos, s.seenDirs, copied)
			}
			if s.repoRoot(copied) != "" && s.canBeGuardPath(copied) {
				s.writesGuardrail = true
			}
		}
	}
}

// judgePatches judges the files that a patch in the script names.
func (s *evalState) judgePatches() {
	for _, text := range s.texts {
		for _, m := range regexp.MustCompile(patPatchedFile).FindAllStringSubmatch(text, -1) {
			if s.guardPath.MatchString(strings.TrimSpace(m[1])) {
				s.writesGuardrail = true
			}
		}
	}
}

func isWriter(name string) bool {
	switch name {
	case "curl", "wget", "sort", "tar", "bsdtar", "unzip", "rsync", "scp", "patch", "ed", "ex", "vi", "vim", "nvim",
		"nano", "emacs", "sponge", "split", "dos2unix", "unix2dos", "rename", "sd", "awk", "gawk", "yq", "gofmt",
		"goimports", "gofumpt", "shfmt", "prettier", "install", "ln", "dd":
		return true
	default:
		return false
	}
}
