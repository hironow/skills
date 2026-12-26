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
	sedPlainCommands  = "0123456789$,;!{}~+ \t\n=dDgGhHlnNpPqQx"
	sedFlags          = "gpiIMme0123456789"
	patTarValue       = `^-([a-zA-Z]*[fCTXbIgKNVLFH]|-(file|directory|files-from|exclude|exclude-from|use-compress-program|transform|xform|strip-components))$`
	patTarPrints      = `^-[^-fCTXbIgKNVLFH]*O`
	patUnzipValue     = `^-[a-zA-Z]*[dP]$`
	patSplitValue     = `^-([a-zA-Z]*[abClnt]|-(suffix-length|bytes|line-bytes|lines|number|separator|additional-suffix|filter))$`
	patYqValue        = `^-([Iops]|-(indent|input-format|output-format|from-file|split-exp|front-matter))$`
	patYqCommand      = `^(e|ea|eval|eval-all)$`
	patAwkFlagValue   = `^-([Fvfi]|-(field-separator|assign|file|include))$`
	patUniqValue      = `^-([a-zA-Z]*[fsw]|-(skip-fields|skip-chars|check-chars))$`
	patXxdValue       = `^-(c|cols|g|groupsize|l|len|n|name|o|s|seek)$`
	patSedWrites      = `(?:^|[;{}\n0-9$/|,!][gpiI]*)[ \t]*[wW][ \t]+([^\n;}]+)`
	patEditorWrites   = `^\+?[%0-9,$. ]*(?:w|write|wq|x|xit|sav|saveas|up|update)!? +([^ |]+)`
	patSedRuns        = `(?:^|[;{\n0-9$/])[ \t]*e[ \t]+([^\n]+)`
)

// judgeWriter judges the files that a program writes when its arguments name them.
func (s *evalState) judgeWriter(name string, args []Word) {
	flags, _ := splitFlags(args, noFlagTakesValue)
	files := operands(args)
	switch name {
	case "curl":
		s.judgeDownload(args)
		s.writeFlagValues(args, "oD", "--output", "--output-dir", "--dump-header")
		if hasFlag(flags, "--remote-name", "--remote-n") || anyLineMatches(flags, `^-[a-zA-Z#]*O`) {
			s.writeDownloads(files)
		}
	case "wget":
		s.writeFlagValues(args, "OoaP", "--output-document", "--output-file", "--append-output", "--directory-prefix")
		s.writeDownloads(files)
	case "mktemp":
		s.writeFlagValues(args, "p", "--tmpdir")
		s.writeAllOperands(args)
	case "sort", "tree":
		s.writeFlagValues(args, "o", "--output")
	case "setfacl", "chattr", "attrib", "icacls", "mount":
		s.writeAllOperands(args)
	case "uniq", "xxd":
		s.writeAllOperands(outputOperands(name, args))
	case "tar", "bsdtar":
		s.judgeTar(args)
	case "unzip":
		if !anyLineMatches(flags, `^-[a-zA-Z]*[lptvzZ]`) {
			_, files = splitFlags(withoutExcluded(args), patUnzipValue)
			s.extract(flagValues(args, "d"), files[min(1, len(files)):])
		}
	case "7z", "7za", "7zr", "7zz":
		if len(files) > 0 && (files[0].Value == "x" || files[0].Value == "e") {
			s.extract(flagValues(args, "o"), files[min(2, len(files)):])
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
	case "ed", "ex", "vi", "vim", "nvim", "nano", "emacs", "sponge", "dos2unix", "unix2dos", "rename":
		s.writeAllOperands(args)
		s.judgeEditorCommands(args)
	case "split":
		_, files = splitFlags(args, patSplitValue)
		prefix := append(files[min(1, len(files)):], Word{Value: "x"})[0]
		s.writeTarget(Word{Value: prefix.Value + "*", HasExpansion: prefix.HasExpansion})
		for _, command := range flagValues(args, "", "--filter") {
			s.judgeShellCode([]Word{command})
		}
	case "sd":
		s.writeAllOperands(files[min(2, len(files)):])
	default:
		if changesInPlace(name, flags, files) {
			s.writeAllOperands(editedFiles(name, args))
		}
		if name == "awk" || name == "gawk" || name == "mawk" {
			s.judgeAwk(args)
		}
	}
}

// editedFiles returns the arguments of a program that name files. yq and awk
// take their own program in front of them.
func editedFiles(name string, args []Word) []Word {
	switch name {
	case "yq":
		flags, files := splitFlags(args, patYqValue)
		if len(files) > 0 && regexp.MustCompile(patYqCommand).MatchString(files[0].Value) {
			files = files[1:]
		}
		if len(files) < 2 || hasFlag(flags, "--from-file", "--from") {
			return files
		}
		return files[1:]
	case "awk", "gawk":
		flags, files := splitFlags(args, patAwkFlagValue)
		if anyLineMatches(flags, `^-f|^--file`) {
			return files
		}
		return files[min(1, len(files)):]
	default:
		return args
	}
}

// outputOperands returns the operands of uniq or xxd behind the first, their input.
func outputOperands(name string, args []Word) []Word {
	takesValue := patUniqValue
	if name == "xxd" {
		takesValue = patXxdValue
	}
	_, files := splitFlags(args, takesValue)
	return files[min(1, len(files)):]
}

// changesInPlace reports whether a program writes back the files that it reads.
func changesInPlace(name string, flags []string, files []Word) bool {
	switch name {
	case "gzip", "gunzip", "bzip2", "bunzip2", "xz", "unxz", "zstd", "unzstd":
		return !anyLineMatches(flags, `^-[a-zA-Z0-9]*[clt]|^--(stdout|to-stdout|list|test)$`)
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

// judgeEditorCommands judges the files that the commands of vim write.
func (s *evalState) judgeEditorCommands(args []Word) {
	reWrites := s.compiled(patEditorWrites)
	for _, a := range args {
		if m := reWrites.FindStringSubmatch(a.Value); m != nil {
			s.writeTarget(Word{Value: m[1], HasExpansion: a.HasExpansion})
		}
	}
}

// writeOutput judges the file that a program names with -o or --output.
func (s *evalState) writeOutput(program string, args []Word) {
	if takesNoCommand(program) || slices.Contains([]string{"rsync", "make", "gmake", "du"}, program) {
		return
	}
	for i, a := range args {
		name, file, isJoined := strings.Cut(a.Value, "=")
		switch name {
		case "-o", "-out", "--out", "--output", "--output-file", "--outfile", "--output-dir", "--outdir", "--out-dir":
			if !isJoined {
				file = args[min(i+1, len(args)-1)].Value
			}
			if s.mentionsGuardPath(file) {
				s.writeTarget(Word{Value: file})
			}
		}
	}
}

// writeFlagValues judges the paths that a flag names.
func (s *evalState) writeFlagValues(args []Word, short string, long ...string) {
	for _, value := range flagValues(args, short, long...) {
		s.writeTarget(value)
	}
}

// flagValues returns the values of a flag: -o PATH, -oPATH, --output PATH, --output=PATH.
func flagValues(args []Word, short string, long ...string) []Word {
	var values []Word
	for i, a := range args {
		name, value, hasValue := strings.Cut(a.Value, "=")
		if strings.HasPrefix(name, "--") {
			if len(name) < 5 || !slices.ContainsFunc(long, func(l string) bool { return strings.HasPrefix(l, name) }) {
				continue
			}
		} else {
			at := strings.IndexAny(a.Value, short)
			if !strings.HasPrefix(a.Value, "-") || at == -1 {
				continue
			}
			value = a.Value[at+1:]
			hasValue = value != ""
		}
		switch {
		case hasValue:
			values = append(values, Word{Value: value, HasExpansion: a.HasExpansion})
		case i+1 < len(args):
			values = append(values, args[i+1])
		}
	}
	return values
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
	flags, members := splitFlags(args, patTarValue)
	switch {
	case anyLineMatches(flags, patTarPrints) || hasFlag(flags, "--to-stdout", "--to-s"):
	case anyLineMatches(flags, `^-[a-zA-Z]*x`) || hasFlag(flags, "--extract", "--ext") || hasFlag(flags, "--get", "--get"):
		s.extract(flagValues(args, "C", "--directory"), members)
	case !anyLineMatches(flags, `^-[a-zA-Z]*t`) && !hasFlag(flags, "--list", "--li"):
		s.writeFlagValues(args, "f", "--file")
	}
}

// extract judges the members that an archive gives back, in the directory that
// the command names last.
func (s *evalState) extract(dirs, members []Word) {
	dir := Word{Value: "."}
	if len(dirs) > 0 {
		dir = dirs[len(dirs)-1]
	}
	s.writeTarget(dir)
	for _, m := range members {
		s.writeTarget(Word{Value: dir.Value + "/" + m.Value, HasExpansion: m.HasExpansion})
	}
}

// withoutExcluded returns the arguments of unzip without the list behind -x.
func withoutExcluded(args []Word) []Word {
	isExcluded := false
	return slices.DeleteFunc(slices.Clone(args), func(w Word) bool {
		if strings.HasPrefix(w.Value, "-") {
			isExcluded = w.Value == "-x"
			return isExcluded
		}
		return isExcluded
	})
}

// judgeSedScripts judges the files that the command w of sed writes, and the
// commands that e runs.
func (s *evalState) judgeSedScripts(args []Word) {
	reWrites, reRuns := regexp.MustCompile(patSedWrites), regexp.MustCompile(patSedRuns)
	for _, script := range sedScripts(args) {
		for _, m := range reWrites.FindAllStringSubmatch(script, -1) {
			s.writesGuardrail = s.writesGuardrail || slices.ContainsFunc(s.resolveAll(slashPath(s.goos, m[1])), s.canBeGuardPath)
		}
		for _, m := range reRuns.FindAllStringSubmatch(script, -1) {
			s.judgeShellCode([]Word{{Value: m[1]}})
		}
		texts, flags, _ := sedEdits(script)
		for _, text := range texts {
			s.print(text + "\n")
			if strings.Contains(flags, "e") {
				s.judgeShellCode([]Word{{Value: text}})
				s.runsUnseenCode = true
			}
		}
		s.editedTexts = append(s.editedTexts, texts...)
		if anyFlagMatches(args, patSedInPlace) {
			for _, f := range operands(args) {
				s.writeTexts(f, texts, false)
			}
		}
	}
}

// sedEdits returns the new texts of a sed script and the flags of its
// substitutions, up to the first command that can name a file or run a command.
func sedEdits(script string) (texts []string, flags, rest string) {
	for {
		script = strings.TrimLeft(script, sedPlainCommands)
		if address, ok := strings.CutPrefix(script, "/"); ok {
			if _, script, ok = cutUnescaped(address, "/"); ok {
				continue
			}
		}
		if script != "" && strings.IndexByte("aic", script[0]) >= 0 {
			text, after, _ := cutUnescaped(script[1:], "\n")
			texts, script = append(texts, strings.TrimLeft(text, "\\ \t\n")), after
			continue
		}
		edit, isEdit := strings.CutPrefix(script, "s")
		if !isEdit || edit == "" {
			return texts, flags, script
		}
		separator := edit[:1]
		_, after, _ := cutUnescaped(edit[1:], separator)
		text, after, ok := cutUnescaped(after, separator)
		if !ok {
			return texts, flags, script
		}
		texts = append(texts, strings.ReplaceAll(text, `\`+separator, separator))
		script = strings.TrimLeft(after, sedFlags)
		flags += after[:len(after)-len(script)]
	}
}

// cutUnescaped cuts a text at a separator that has no backslash in front of it.
func cutUnescaped(text, separator string) (before, after string, ok bool) {
	for i := 0; i < len(text); i++ {
		switch text[i : i+1] {
		case `\`:
			i++
		case separator:
			return text[:i], text[i+1:], true
		}
	}
	return text, "", false
}

func sedScripts(args []Word) []string {
	var scripts, operands []string
	for i := 0; i < len(args); i++ {
		v := args[i].Value
		script, isJoined := strings.CutPrefix(v, "--expression=")
		letter, glued, isNext := scriptOption(v, "ef")
		switch {
		case isJoined:
			scripts = append(scripts, script)
		case letter == 'e' && !isNext:
			scripts = append(scripts, glued)
		case letter == 'f' && !isNext:
		case v == "--expression" || letter == 'e':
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
		for _, copied := range s.resolveAll(slashPath(s.goos, target.Value) + "/" + name) {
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
	rePatchedFile := regexp.MustCompile(patPatchedFile)
	for _, text := range s.texts {
		for _, m := range rePatchedFile.FindAllStringSubmatch(text, -1) {
			name := resolvePath(s.goos, "", slashPath(s.goos, strings.TrimSpace(m[1])))
			rails := s.at(name)
			rails.anyCase = rails.anyCase || s.seesDrive
			if rails.namesGuardRail(name) {
				s.writesGuardrail = true
			}
		}
	}
}

func isWriter(name string) bool {
	switch name {
	case "curl", "wget", "sort", "tree", "uniq", "xxd", "tar", "bsdtar", "unzip", "rsync", "scp", "patch", "ed", "ex", "vi", "vim", "nvim",
		"nano", "emacs", "sponge", "split", "dos2unix", "unix2dos", "rename", "sd", "awk", "gawk", "yq", "gofmt",
		"goimports", "gofumpt", "shfmt", "prettier", "install", "ln", "dd", "rimraf", "trash", "trash-put":
		return true
	default:
		return false
	}
}
