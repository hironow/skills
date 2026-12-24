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
		}
	case "rsync", "scp":
		if len(files) > 0 && !regexp.MustCompile(patOtherHost).MatchString(files[len(files)-1].Value) {
			s.writeCopies(files)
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
	case !anyLineMatches(flags, `^-[a-zA-Z]*t`) && !hasFlag(flags, "--list", "--li"):
		s.writeFlagValues(args, "f", "--file")
	}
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
