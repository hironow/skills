package core

import (
	"regexp"
	"slices"
	"strings"
)

const (
	patAwkCommands    = `\bsystem *\(([^;}\n]*)|\|&? *("[^;}\n]*)|("[^;}\n|]*)\|&? *getline`
	patAwkOutputs     = `\bprintf?\b[^;}\n]*?>>? *("[^;}\n]*)`
	patAwkNamedOutput = `\{[^}]*\bprintf?\b[^;}\n"()]*>>? *[A-Za-z_]`
	patAwkText        = `"((?:[^"\\]|\\.)*)"|[^" \t()]+`
	patChangesFiles   = `(?i)write|appendFile|unlink|\bos\.(remove|replace|exec)|\.?remove(Sync|_file|_dir|-Item)?\b *\(?["']|\bDeno\.remove|(Remove|Move|Copy|New|Rename|Set|Clear)-(Item|Content)|Add-Content|Out-File|delete *[( ]*["']|rename|rmtree|rmdir|\brm(Sync)?\b|shutil|copyFile|\bcp(Sync)?\(|chmod|\.touch|mkdir|makedirs|truncate|symlink|system *\(|spawn|subprocess|execSync|execFile|popen|file_put|FileUtils|\b(del|erase|ren|rd|move|copy)\s|open\w* *\([^)]*, *(mode *= *)?["'] *\+?[wax>]`
	patPrints         = `(?i)std(out|err)\.(buffer\.)?write`
)

// judgeAwk judges the commands that an awk program runs and the files that it
// writes. All but its texts is only known to the run.
func (s *evalState) judgeAwk(args []Word) {
	reRuns, reWrites := s.compiled(patAwkCommands), s.compiled(patAwkOutputs)
	for _, a := range args {
		if !s.spend(len(a.Value)) {
			return
		}
		for _, m := range reRuns.FindAllStringSubmatch(a.Value, -1) {
			s.judgeShellCode([]Word{awkText(m[1] + m[2] + m[3])})
		}
		for _, m := range reWrites.FindAllStringSubmatch(a.Value, -1) {
			s.writeTarget(awkText(m[1]))
		}
		if s.compiled(patAwkNamedOutput).MatchString(a.Value) {
			s.writeNamedRails(quotedTexts(a.Value))
		}
	}
}

func awkText(expr string) Word {
	var text Word
	for _, m := range regexp.MustCompile(patAwkText).FindAllStringSubmatch(expr, -1) {
		if m[0][0] == '"' {
			text.Value += unescape(m[1])
			continue
		}
		text.Value += "$awk"
		text.HasExpansion = true
	}
	return text
}

// isInterpreter reports whether a program runs code in a language that the guard
// cannot read.
func isInterpreter(name string) bool {
	switch strings.TrimRight(strings.TrimSuffix(name, ".exe"), "0123456789.") {
	case "python", "node", "bun", "deno", "perl", "ruby", "php", "lua", "osascript", "powershell", "pwsh", "cmd":
		return true
	default:
		return false
	}
}

// judgeForeignCode judges code in another language that stands in the command, in
// its input or in a file that the script writes. It counts as a change of each
// guard rail that a text in it names when it uses a function that changes files.
func (s *evalState) judgeForeignCode(name string, args []Word) {
	if at := slices.IndexFunc(args, func(w Word) bool { return isInterpreter(w.Value) }); at >= 0 && !isInterpreter(name) && !takesNoCommand(name) {
		name, args = args[at].Value, args[at+1:]
	}
	if !isInterpreter(name) {
		return
	}
	texts := appendTexts(wordValues(args), s.ownInputs)
	files := operands(args)
	if len(files) == 3 && files[0].Value == "json.tool" {
		s.writeTarget(files[2])
	}
	if len(files) == 0 || files[0].Value == "-" {
		texts = append(texts, s.inputs...)
	}
	for _, file := range files {
		if !strings.ContainsAny(file.Value, " \n") {
			texts = append(texts, s.textsIn(file)...)
		}
	}
	code := strings.Join(texts, "\n")
	if !s.spend(len(code)) || !namesGuardDir(code) {
		return
	}
	code = s.compiled(patPrints).ReplaceAllString(code, "")
	if !s.compiled(patChangesFiles).MatchString(code) {
		return
	}
	switch strings.TrimSuffix(name, ".exe") {
	case "powershell", "pwsh", "cmd":
		s.writeNamedRails(strings.FieldsFunc(slashPath("windows", code), func(r rune) bool { return strings.ContainsRune("\"'`<>;,() \n", r) }))
	default:
		s.writeNamedRails(append(quotedTexts(code), wordValues(args)...))
	}
}

// writeNamedRails judges the guard rails among the texts that a code names, as
// when the code changes each of them.
func (s *evalState) writeNamedRails(texts []string) {
	for _, text := range texts {
		if text = strings.TrimLeft(text, "<>+ "); !strings.ContainsAny(text, " \t\n") && s.mentionsGuardPath(text) {
			s.writeTarget(Word{Value: text})
		}
	}
}

// quotedTexts returns the texts in quotes that a code in a common language holds.
// A quote without its end on the same line, as in a comment, is none.
func quotedTexts(code string) []string {
	var texts []string
	for i := 0; i < len(code); i++ {
		if strings.IndexByte("\"'`", code[i]) < 0 {
			continue
		}
		quote, long := code[i:i+1], strings.Repeat(code[i:i+1], 3)
		if rest, isLong := strings.CutPrefix(code[i:], long); isLong {
			text, _, _ := strings.Cut(rest, long)
			texts = append(texts, text)
			i += len(text) + 2*len(long) - 1
			continue
		}
		text, _, ok := cutUnescaped(code[i+1:], quote)
		if !ok || quote != "`" && strings.Contains(text, "\n") {
			continue
		}
		texts = append(texts, text)
		i += len(text) + 1
	}
	return texts
}
