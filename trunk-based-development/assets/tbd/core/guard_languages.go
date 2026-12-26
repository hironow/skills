package core

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	quotes = "\"'`"

	patAwkCommands    = `\bsystem *\(([^;}\n]*)|\|&? *("[^;}\n]*)|("[^;}\n|]*)\|&? *getline`
	patAwkOutputs     = `\bprintf?\b[^;}\n]*?>>? *("[^;}\n]*)`
	patAwkNamedOutput = `\{[^}]*\bprintf?\b[^;}\n"()]*>>? *[A-Za-z_]`
	patAwkText        = `"((?:[^"\\]|\\.)*)"|[^" \t()]+`
	patChangesFiles   = `(?i)write|appendFile|unlink|\bos\.(remove|replace|exec)|\b(os|shutil) import [^\n;]*\b(remove|replace|exec|system|popen|move|copy|chown|unpack|make)|getattr\( *(os|shutil|subprocess)\b|__import__|importlib|\.?remove(Sync|_file|_dir|-Item)?\b *\(?["']|\bDeno\.remove|(Remove|Move|Copy|New|Rename|Set|Clear)-(Item|Content)|Add-Content|Out-File|delete *[( ]*["']|rename|rmtree|rmdir|\brm(Sync)?\b|shutil\.(move|copy|rmtree|chown|unpack|make)|copyFile|\bcp(Sync)?\(|chmod|\.touch|mkdir|makedirs|truncate|symlink|file_put|FileUtils|\b(del|erase|ren|rd|move|copy)\s|open\w* *\([^)]*, *(mode *= *)?["'] *\+?[wax>]`
	patPrints         = `(?i)std(out|err)\.(buffer\.)?write`
	patText           = `[rbfuRBFU]{0,2}(?:"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*')`
	patOnlyReads      = `(?:\b(?:open|readFile(?:Sync)?|readdir(?:Sync)?|File\.read|file_get_contents|listdir|exists(?:Sync)?|isfile|isdir|stat(?:Sync)?|getmtime|getsize) *\( *` +
		patText + ` *(?:, *(?:encoding *= *)?["'](?:rb?|rt|(?i:utf-?8))["'] *)*\)|\b(?:Path|Bun\.file)\( *` + patText + ` *\)\.(?:read_text|read_bytes|exists|is_file|is_dir|stat|text|json)\b)`
	patCallText    = "(?:" + patText + "|`(?:[^`\\\\]|\\\\.)*`)"
	patProgramCall = `(?:\bsubprocess\.\w+|\bos\.(?:system|popen|exec\w*)|(?:^|[^-\w])(?:run|call|check_call|check_output|create_subprocess_exec|create_subprocess_shell|system|popen|Popen|shell_exec|passthru|exec|execSync|execFile|execFileSync|spawn|spawnSync|chdir|(?i:do *(?:shell *)?script)))` +
		`[\s(*]*((?:` + patCallText + `\s*,\s*)?\[\s*` + patCallText + `(?:\s*,\s*(?:` + patCallText + `|[A-Za-z_][\w.]*))*|` + patCallText + `(?:\s*,\s*` + patCallText + `)*)`
	patCallItem     = patCallText + `|[A-Za-z_][\w.]*`
	patCallEnd      = `^\s*(?:(\)|\]\s*[,)]|,\s*(?:\w+\s*=|[{()]|function\b|async\b))|[;\n}]|$)`
	patCallDir      = `^[^()]{0,500}?\bcwd["']?\s*[=:]\s*(` + patCallText + `|[A-Za-z_][\w.]*)`
	patCommandList  = `\[\s*(` + patCallText + `(?:\s*,\s*(?:` + patCallText + `|[A-Za-z_][\w.]*))+)`
	patRunsPrograms = `(?i)subprocess(\.(run|call|check_|popen|get)|_| import)|child_process["')]*\.(exec|spawn|fork)|exec(Sync|File)\w* *\(|(^|[^.\w])exec *\(|spawn\w* *\(|system *\(|popen *\(|\bDeno\.(run|Command)`
	patReadHandle   = `\bfileno\b|\.(name|fd)\b`
	patNodeNames    = `\{[^{}]*\} *= *(?:await +)?(?:require|import)\b`
	patOtherNames   = `\b(\w+) +as +([A-Za-z_]\w*)|\b([A-Za-z_]\w*) *(?:=|\bfrom\b) *(?:await +)?(?:(?:require|import) *\( *)?["'](?:node:)?(child_process)["']|\b([A-Za-z_]\w*) *= *((?:subprocess|os)\.\w+) *(?:[;\n]|$)`
	patProgramNames = `^(subprocess|os|shutil|child_process|run|call|check_call|check_output|system|popen|Popen|exec\w*|spawn\w*|(subprocess|os)\.\w+)$`
	patCalledName   = `[A-Za-z_]\w*[.(]`
	patLetterNumber = `\\(?:[xu]\{?0*[0-9a-fA-F]{2}\}?|[01][0-7]{2})`
	patTextJoint    = "^[\"'`]+\\s*(?:\\+|\\.\\.?|&)?\\s*[rbfuRBFU]{0,2}[\"'`]+$"
	patRawText      = `\b[bfBF]?[rR][bfBF]?["']+$`
	patQuoted       = `(?:\{((?:[^{}]|\{[^{}]*\})*)\}|\(((?:[^()]|\([^()]*\))*)\)|\[((?:[^\[\]]|\[[^\[\]]*\])*)\]|<([^<>]*)>|/([^/\n]*)/|\|([^|\n]*)\||!([^!\n]*)!)`
	patPerlQuotes   = `\b(q[qxw]?) ?` + patQuoted
	patRubyQuotes   = `(%[qQwWiIx]?)` + patQuoted

	maxCallRest = 500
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
	if !s.spend(len(code)) {
		return
	}
	code = s.withRealNames(s.withPlainQuotes(name, code))
	runsPrograms := false
	if quiet, isQuiet := s.readQuietCode(name, args, s.ownInputs); isQuiet {
		s.editedTexts = append(s.editedTexts, quiet.texts...)
	} else {
		s.editedTexts = append(s.editedTexts, strings.Split(withLineBreaks(code), "\n")...)
		code, runsPrograms = s.judgePrograms(name, code)
	}
	if !namesGuardDir(code) && !slices.ContainsFunc(s.plainTexts(code), namesGuardDir) {
		return
	}
	code = s.compiled(patPrints).ReplaceAllString(code, "")
	if !s.compiled(patReadHandle).MatchString(code) {
		code = s.compiled(patOnlyReads).ReplaceAllString(code, "")
	}
	plain, reChanges := s.plainTexts(code), s.compiled(patChangesFiles)
	if !runsPrograms && !reChanges.MatchString(code) && !slices.ContainsFunc(plain, reChanges.MatchString) {
		return
	}
	program, isWindows := strings.CutSuffix(name, ".exe")
	names := append(quotedTexts(code), wordValues(args)...)
	switch program {
	case "powershell", "pwsh", "cmd":
		isWindows = true
		names = strings.FieldsFunc(slashPath("windows", code), func(r rune) bool { return strings.ContainsRune("\"'`<>;,() \n", r) })
	}
	names = append(names, plain...)
	for i, name := range names {
		if isWindows {
			names[i] = resolvePath("windows", "", slashPath("windows", name))
		}
	}
	s.writeNamedRails(names)
}

// plainTexts returns the texts of a code as the code uses them: with each letter in
// the place of its number, as in "\x67it", and with the parts of a text together.
func (s *evalState) plainTexts(code string) []string {
	reJoint, reRaw, reNumber := s.compiled(patTextJoint), s.compiled(patRawText), s.compiled(patLetterNumber)
	var texts []string
	last := 0
	for _, span := range textSpans(code) {
		between, text := code[last:span.start], code[span.start:span.end]
		if !reRaw.MatchString(between) {
			text = reNumber.ReplaceAllStringFunc(text, letterOfNumber)
		}
		if len(texts) > 0 && reJoint.MatchString(between) {
			texts[len(texts)-1] += text
		} else {
			texts = append(texts, text)
		}
		last = span.end
	}
	return texts
}

// letterOfNumber returns the letter that an escape stands for, or the escape when it
// stands for something else, such as a quote.
func letterOfNumber(number string) string {
	letter := unescape(strings.NewReplacer("{", "", "}", "").Replace(number))
	if !strings.Contains(plainWordBytes, letter) {
		return number
	}
	return letter
}

// judgePrograms judges the commands that a code in another language can run. It
// returns the code without the calls that it could read, and whether that has
// others.
func (s *evalState) judgePrograms(name, code string) (rest string, hasCalls bool) {
	rest, hasUnread := s.judgeProgramCalls(name, code)
	hasCalls = hasUnread || s.compiled(patRunsPrograms).MatchString(withoutLongTexts(rest))
	if hasCalls {
		s.judgeHeldCommands(rest)
	}
	return rest, hasCalls
}

// judgeHeldCommands judges the texts and the lists of a code that can be the
// commands of its calls.
func (s *evalState) judgeHeldCommands(code string) {
	var texts []Word
	for _, text := range quotedTexts(code) {
		texts = append(texts, Word{Value: text})
	}
	s.judgeTexts("", texts)
	for _, m := range outsideTexts(s.compiled(patCommandList).FindAllStringSubmatchIndex(code, -1), code, textSpans(code)) {
		command, _ := commandOfCall(s.compiled(patCallItem).FindAllString(code[m[2]:m[3]], -1))
		s.judgeShellCode([]Word{{Value: command}})
	}
}

// writeNamedRails judges the guard rails among the texts that a code names, as
// when the code changes each of them. The code can go to a Windows drive that one
// of them names, where the others are found in any letter case.
func (s *evalState) writeNamedRails(texts []string) {
	usesDrive := slices.ContainsFunc(texts, func(text string) bool { return onWSLDrive(s.goos, text) || isDriveAbs("windows", text) })
	for _, text := range texts {
		if usesDrive && !isAbsPath(s.goos, text) {
			text = strings.ToLower(text)
		}
		if text = strings.TrimLeft(text, "<>+ "); !strings.ContainsAny(text, " \t\n") && s.mentionsGuardPath(text) {
			s.writeTarget(Word{Value: text})
		}
	}
}

// withPlainQuotes writes the texts of Perl and Ruby that stand in quotes such as
// q(a), qw(a b) and %x{a} in quotes that other languages have too, and a value in
// a text of Ruby as a shell does: there #{a} would start a comment.
func (s *evalState) withPlainQuotes(name, code string) string {
	pattern := ""
	switch name {
	case "perl":
		pattern = patPerlQuotes
	case "ruby":
		pattern, code = patRubyQuotes, strings.ReplaceAll(code, "#{", "${")
	default:
		return code
	}
	inQuotes := func(text string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"` }
	var plain strings.Builder
	last := 0
	for _, m := range outsideTexts(s.compiled(pattern).FindAllStringSubmatchIndex(code, -1), code, textSpans(code)) {
		text := ""
		for i := 4; i < len(m); i += 2 {
			if m[i] != -1 {
				text = code[m[i]:m[i+1]]
			}
		}
		plain.WriteString(code[last:m[0]])
		last = m[1]
		switch code[m[3]-1] {
		case 'x':
			plain.WriteString("`" + text + "`")
		case 'w', 'W', 'i', 'I':
			words := strings.Fields(text)
			for i := range words {
				words[i] = inQuotes(words[i])
			}
			plain.WriteString(strings.Join(words, ", "))
		default:
			plain.WriteString(inQuotes(text))
		}
	}
	return plain.String() + code[last:]
}

// withRealNames undoes the other names that a code gives to the modules and the
// functions that run programs or change files.
func (s *evalState) withRealNames(code string) string {
	code = s.compiled(patNodeNames).ReplaceAllStringFunc(code, func(names string) string { return strings.ReplaceAll(names, ":", " as ") })
	realNames := map[string]string{}
	for _, m := range s.compiled(patOtherNames).FindAllStringSubmatch(code, -1) {
		if realName := m[1] + m[4] + m[6]; s.compiled(patProgramNames).MatchString(realName) {
			realNames[m[2]+m[3]+m[5]] = realName
		}
	}
	if len(realNames) == 0 {
		return code
	}
	rename := func(called string) string {
		at := len(called) - 1
		return cmp.Or(realNames[called[:at]], called[:at]) + called[at:]
	}
	var renamed strings.Builder
	last := 0
	for _, span := range append(textSpans(code), textSpan{len(code), len(code)}) {
		renamed.WriteString(s.compiled(patCalledName).ReplaceAllStringFunc(code[last:span.start], rename))
		renamed.WriteString(code[span.start:span.end])
		last = span.end
	}
	return renamed.String()
}

// judgeProgramCalls judges the commands that a code in another language runs, and
// returns the code without those that it could read as a whole. hasUnread reports
// whether there are others.
func (s *evalState) judgeProgramCalls(name, code string) (rest string, hasUnread bool) {
	spans := textSpans(code)
	for _, span := range spans {
		isShell := span.start > 1 && code[span.start-2] == '$' || name == "perl" || name == "ruby" || name == "php"
		if isShell && code[span.start-1] == '`' {
			s.judgeShellCode([]Word{{Value: code[span.start:span.end]}})
		}
	}
	var kept strings.Builder
	last, changesDir := 0, ""
	for _, m := range outsideTexts(s.compiled(patProgramCall).FindAllStringSubmatchIndex(code, -1), code, spans) {
		opening, call, after := code[m[0]:m[2]], code[m[2]:m[3]], code[m[3]:]
		items := s.compiled(patCallItem).FindAllString(call, -1)
		if strings.Contains(opening, "chdir") {
			dir, _ := wordOfItem(items[0])
			changesDir = "cd " + dir + " && "
			continue
		}
		command, isWhole := commandOfCall(items)
		end := s.compiled(patCallEnd).FindStringSubmatchIndex(after)
		if end == nil || end[2] < 0 && strings.Contains(opening, "(") {
			isWhole = false
			command += restOfCall(after, strings.Contains(s.compiled(patCallText).ReplaceAllString(call, ""), "["))
		}
		before := changesDir
		if in := s.compiled(patCallDir).FindStringSubmatch(after); in != nil {
			dir, _ := wordOfItem(in[1])
			before += "cd " + dir + " && "
		}
		s.judgeShellCode([]Word{{Value: before + command}})
		if !isWhole {
			hasUnread = true
			continue
		}
		kept.WriteString(code[last:m[0]])
		last = m[1]
	}
	return kept.String() + code[last:], hasUnread
}

// restOfCall returns what a code adds to the arguments of a call that were read:
// its texts, and $argument for what only the run knows. A list is still open.
func restOfCall(after string, isInList bool) string {
	after = after[:min(len(after), maxCallRest)]
	depth, isUnknown := 0, false
	if isInList {
		depth = 1
	}
	hasMore := strings.HasPrefix(strings.TrimLeft(after, " \t\n"), ",")
	var rest strings.Builder
	write := func(text string) {
		if isInList || hasMore {
			text = " " + text
		}
		rest.WriteString(text)
	}
	texts := textSpans(after)
read:
	for i := 0; i < len(after); i++ {
		if len(texts) > 0 && i+1 == texts[0].start {
			if isUnknown {
				write("$argument")
			}
			text := unescape(after[texts[0].start:texts[0].end])
			if isInList || hasMore {
				text = quoteWord(text)
			}
			write(text)
			i, texts, isUnknown = texts[0].end, texts[1:], false
			continue
		}
		switch c := rune(after[i]); {
		case strings.ContainsRune(")]}", c):
			if depth--; depth < 0 {
				break read
			}
		case depth == 0 && (strings.ContainsRune("{=;", c) || c == ',' && (isInList || !hasMore)):
			break read
		case strings.ContainsRune("([{", c):
			depth++
		case c == '_' || unicode.IsLetter(c):
			isUnknown = isUnknown || i+1 == len(after) || !strings.ContainsRune(quotes, rune(after[i+1]))
		}
	}
	if isUnknown || rest.Len() == 0 {
		write("$argument")
	}
	return rest.String()
}

// commandOfCall returns the shell command for the arguments of a call: one text is
// code, several are the words of a command. isWhole is false when a part of it is
// only known to the run.
func commandOfCall(items []string) (command string, isWhole bool) {
	isWhole = true
	words := make([]string, len(items))
	for i, item := range items {
		word, isKnown := wordOfItem(item)
		words[i], isWhole = word, isWhole && isKnown
	}
	if start := strings.IndexAny(items[0], quotes); len(items) == 1 && start >= 0 {
		return unescape(items[0][start+1 : len(items[0])-1]), isWhole
	}
	return strings.Join(words, " "), isWhole
}

// wordOfItem returns the shell word for an item of a call. isKnown is false when
// only the run knows a part of it.
func wordOfItem(item string) (word string, isKnown bool) {
	start := strings.IndexAny(item, quotes)
	if start < 0 {
		return `"$argument"`, false
	}
	text := unescape(item[start+1 : len(item)-1])
	hasValues := strings.ContainsAny(item[:start], "fF") && strings.Contains(text, "{") || strings.Contains(text, "$")
	return quoteWord(text), !hasValues
}

// textSpan is where a text stands in a code, without its quotes.
type textSpan struct{ start, end int }

// outsideTexts returns the matches whose first group stands outside the texts
// of a code.
func outsideTexts(matches [][]int, code string, texts []textSpan) [][]int {
	isInText := make([]bool, len(code))
	for _, t := range texts {
		copy(isInText[t.start:t.end], slices.Repeat([]bool{true}, t.end-t.start))
	}
	return slices.DeleteFunc(matches, func(m []int) bool { return isInText[m[2]] })
}

// withoutLongTexts returns a code without its texts of several words and those
// that hold code.
func withoutLongTexts(code string) string {
	var short strings.Builder
	last := 0
	for _, span := range textSpans(code) {
		if strings.ContainsAny(code[span.start:span.end], " (\n") {
			short.WriteString(code[last:span.start])
			last = span.end
		}
	}
	return short.String() + code[last:]
}

// quotedTexts returns the texts in quotes that a code in a common language holds.
func quotedTexts(code string) []string {
	spans := textSpans(code)
	texts := make([]string, len(spans))
	for i, span := range spans {
		texts[i] = code[span.start:span.end]
	}
	return texts
}

// textSpans finds the texts in quotes. A quote without its end on the same line,
// as in a comment, is none.
func textSpans(code string) []textSpan {
	var spans []textSpan
	for i := 0; i < len(code); i++ {
		if strings.IndexByte(quotes, code[i]) < 0 {
			continue
		}
		quote, long := code[i:i+1], strings.Repeat(code[i:i+1], 3)
		if rest, isLong := strings.CutPrefix(code[i:], long); isLong {
			text, _, _ := strings.Cut(rest, long)
			spans = append(spans, textSpan{i + len(long), i + len(long) + len(text)})
			i += len(text) + 2*len(long) - 1
			continue
		}
		text, _, ok := cutUnescaped(code[i+1:], quote)
		if !ok || quote != "`" && strings.Contains(text, "\n") {
			continue
		}
		spans = append(spans, textSpan{i + 1, i + 1 + len(text)})
		i += len(text) + 1
	}
	return spans
}
