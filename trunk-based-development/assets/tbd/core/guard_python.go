package core

import (
	"strconv"
	"strings"
)

const (
	pythonModules = `(?:__future__|abc|argparse|array|ast|base64|binascii|bisect|calendar|cmath|codecs|collections(?:\.abc)?|configparser|contextlib|copy|csv|dataclasses|datetime|decimal|difflib|enum|errno|fnmatch|fractions|functools|glob|gzip|hashlib|heapq|hmac|html|io|itertools|json|keyword|locale|math|numbers|operator|os(?:\.path)?|pathlib|platform|pprint|random|re|secrets|stat|statistics|string|struct|sys|textwrap|time|token|tokenize|tomllib|traceback|typing|unicodedata|urllib\.parse|uuid|warnings|zlib|zoneinfo)`
	patPythonLoad = pythonModules + `(?:[ \t]+as[ \t]+\w+)?`

	patPythonLoads = `\bfrom[ \t]+` + pythonModules + `[ \t]+import\b|\bimport[ \t]+` + patPythonLoad + `(?:[ \t]*,[ \t]*` + patPythonLoad + `)*[ \t]*(?:[;\n]|$)|\b__(?:name|file|doc|init|post_init|str|repr|enter|exit|len|iter|next|eq|lt|hash|main)__\b`
	patPythonRuns  = `\bimport\b|\b__\w+__\b|\bos[ \t]+as\b|(?:^|[^.\w])(?:exec|eval|compile|help)\b` +
		`|\b(?:system|popen\w*|exec[lv]p?e?|spawn\w*|posix_spawnp?|fork|forkpty|startfile|breakpoint\w*|getattr|globals|locals|vars|modules|attrgetter|methodcaller|get_type_hints|ForwardRef|urlopen|\w*subprocess\w*|asyncio|FileType|builtins|_getframe|f_globals|f_builtins)\b`
	patPythonMoves = `\b(?:renames?|link|symlink|link_to|symlink_to|hardlink_to|mkfifo|mknod|fdopen|FileIO|GzipFile)\b|\b(?:os|Path)\s*\.\s*replace\b|\.\s*(?:copy|copy_into|move|move_into)\s*\(\s*[^)\s]|\bargv\s*(?:\[[^\]\n]*\]\s*)?(?:=[^=]|\.)`
	patPythonLooks = `\b(?:glob|rglob|iglob|iterdir|listdir|walk|scandir|environ|getenv)\b`

	patPythonFiles    = `\b(?:(?:io|codecs|gzip)\s*\.\s*)?(open|write_text|write_bytes|replace)\b`
	patPythonText     = `[rbfuRBFU]{0,2}"(\d+)"`
	patPythonOnlyText = `^[rbuRBU]{0,2}"(\d+)"$`
	patPythonMode     = `^[rwaxbtU+]+$`
	patPythonKeyword  = `^\s*(\w+)\s*=([^=](?s:.*))$`
	patPythonLoop     = `\bfor[ \t]+([^\n]+?)[ \t]+in[ \t]+(sys\.argv\[\d+:\]|[^:\n]*)`
	patPythonFunction = `\bdef[ \t]+(\w+)`
	patPythonOperand  = `^sys\s*\.\s*argv\s*\[\s*(\d{1,3})\s*(:?)\s*\]$`

	patPathOf        = `^(?:(?:pathlib\s*\.\s*)?Path|str|os\s*\.\s*fspath)\s*\(\s*([A-Za-z_]\w*|sys\s*\.\s*argv\s*\[[\d\s:]*\])\s*\)$`
	patPathUnread    = `=|\b(?:if|or|and|else|lambda|for|not|in|await|yield)\b`
	patPathSubscript = `[\w)\]"]\s*\[`
	patPathCall      = `(\w+)\s*\(`
	patPathCalls     = `^(?:Path|PurePath|str|join|joinpath|fspath|abspath|expanduser|resolve|with_name|with_suffix|glob|rglob|iglob|sorted|list)$`
	patPathJoin      = `\b(?:Path|join|joinpath)\s*\([^()]*\)`
	patPathStart     = `^[(\[\s]*(?:(?:pathlib\s*\.\s*Path|Path|str|os\s*\.\s*path\s*\.\s*join)\s*\(\s*)*[rbfuRBFU]{0,2}"`

	pythonNameBytes = "._0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

	maxPythonNames = 16
	maxPythonCalls = 200
)

// pythonCode is a Python code without its comments. The number of a text stands
// in the place of the text, and lines are the lines of all texts.
type pythonCode struct {
	compiledPatterns
	code     string
	texts    []string
	lines    []string
	operands []Word
}

// readQuietPython reads a Python code that runs no program. It reports false when
// the code can run one, loads code that the guard does not know, or writes a file
// whose name only the run knows.
func (s *evalState) readQuietPython(text string, operands []Word) (code quietCode, isQuiet bool) {
	python, isRead := readPython(text)
	python.compiledPatterns, python.operands = s.compiledPatterns, operands
	if !isRead || s.compiled(patPythonRuns).MatchString(s.compiled(patPythonLoads).ReplaceAllString(python.code, " ")) || s.compiled(patPythonMoves).MatchString(python.code) {
		return quietCode{}, false
	}
	code.written, isQuiet = python.writtenFiles()
	code.texts = python.lines
	code.readsAny = s.compiled(patPythonLooks).MatchString(python.code)
	return code, isQuiet
}

// readPython separates the texts of a Python code from the code. It reports false
// for a code that it cannot take apart.
func readPython(text string) (pythonCode, bool) {
	var python pythonCode
	var code strings.Builder
	rest := []string{text}
	for len(rest) > 0 {
		inner, isRead := python.read(rest[0], &code)
		if !isRead {
			return pythonCode{}, false
		}
		rest = append(rest[1:], inner...)
		code.WriteString("\n")
	}
	python.code = code.String()
	return python, true
}

// read writes a code without its texts and comments. It returns the expressions
// that stand inside the texts.
func (p *pythonCode) read(text string, code *strings.Builder) (inner []string, isRead bool) {
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '#':
			comment, _, _ := strings.Cut(text[i:], "\n")
			i += len(comment) - 1
		case c&0x80 != 0:
			return nil, false
		case c == '\\' && strings.HasPrefix(text[i+1:], "\n"):
			i++
		case c == '"' || c == '\'':
			content, size, isClosed := cutPythonText(text[i:])
			if !isClosed {
				return nil, false
			}
			prefix := text[len(strings.TrimRight(text[:i], "rbuftRBUFT")):i]
			if strings.ContainsAny(prefix, "fFtT") {
				expressions, isBalanced := expressionsIn(content)
				if !isBalanced {
					return nil, false
				}
				inner = append(inner, expressions)
			}
			p.lines = append(p.lines, strings.Split(withLineBreaks(content), "\n")...)
			if !strings.ContainsAny(prefix, "rR") {
				content = unescape(content)
			}
			code.WriteString(`"` + strconv.Itoa(len(p.texts)) + `"`)
			p.texts = append(p.texts, content)
			i += size - 1
		default:
			code.WriteByte(c)
		}
	}
	return inner, true
}

// cutPythonText returns the text in the quotes at the start of a code, and its
// size with the quotes.
func cutPythonText(code string) (content string, size int, isClosed bool) {
	quote := code[:1]
	if long := strings.Repeat(quote, 3); strings.HasPrefix(code, long) {
		quote = long
	}
	for i := len(quote); i < len(code); i++ {
		switch {
		case code[i] == '\\':
			i++
		case strings.HasPrefix(code[i:], quote):
			return code[len(quote):i], i + len(quote), true
		case code[i] == '\n' && len(quote) == 1:
			return "", 0, false
		}
	}
	return "", 0, false
}

// expressionsIn returns the code in the braces of a text such as f"{a}". It
// reports false when the braces do not match, as with quotes inside them.
func expressionsIn(text string) (code string, isBalanced bool) {
	var found strings.Builder
	depth := 0
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case depth == 0 && (strings.HasPrefix(text[i:], "{{") || strings.HasPrefix(text[i:], "}}")):
			i++
		case c == '{':
			depth++
			found.WriteByte(' ')
		case c == '}':
			if depth--; depth < 0 {
				return "", false
			}
			found.WriteByte('\n')
		case depth > 0:
			found.WriteByte(c)
		}
	}
	return found.String(), depth == 0
}

// writtenFiles returns the files that a code writes. It reports false when the
// code does not tell the name of each.
func (p pythonCode) writtenFiles() (files []string, isKnown bool) {
	calls, isRead := p.findAll(patPythonFiles)
	if !isRead {
		return nil, false
	}
	seen := map[string]bool{}
	for _, m := range calls {
		name := p.code[m[2]:m[3]]
		args, isCall := argumentsAt(p.code, m[1])
		target, isMethod := objectBefore(p.code[:m[0]])
		if name == "replace" && isMethod && len(args) > 1 {
			continue
		}
		if name == "open" {
			modeAt := 0
			if !isMethod && len(args) > 0 {
				target, modeAt = args[0], 1
			}
			mode, isMode := p.modeOf(args, modeAt)
			if isCall && isMode && !strings.ContainsAny(mode, "wax+") {
				continue
			}
			isCall = isCall && isMode
		}
		named, isNamed := p.filesNamed(target, seen)
		if !isCall || !isNamed || name == "replace" {
			return nil, false
		}
		files = append(files, named...)
	}
	return files, true
}

// findAll finds each place of a pattern in the code. It reports false for more
// places than the guard looks at.
func (p pythonCode) findAll(pattern string) (places [][]int, isRead bool) {
	places = p.compiled(pattern).FindAllStringSubmatchIndex(p.code, maxPythonCalls+1)
	return places, len(places) <= maxPythonCalls
}

// modeOf returns the mode of a call of open: a text at a place or behind mode=.
func (p pythonCode) modeOf(args []string, at int) (mode string, isKnown bool) {
	expression := ""
	for i, arg := range args {
		keyword := p.compiled(patPythonKeyword).FindStringSubmatch(arg)
		switch {
		case strings.HasPrefix(strings.TrimSpace(arg), "*"):
			return "", false
		case keyword != nil && keyword[1] == "mode":
			expression = keyword[2]
		case keyword == nil && i == at:
			expression = arg
		}
	}
	if expression == "" {
		return "r", true
	}
	m := p.compiled(patPythonOnlyText).FindStringSubmatch(strings.TrimSpace(expression))
	if m == nil {
		return "", false
	}
	mode = p.text(m[1])
	return mode, p.compiled(patPythonMode).MatchString(mode)
}

func (p pythonCode) text(number string) string {
	at, _ := strconv.Atoi(number)
	return p.texts[at]
}

// filesNamed returns the files that an expression names. It reports false when
// the expression does not end in a text with their name.
func (p pythonCode) filesNamed(expression string, seen map[string]bool) (files []string, isNamed bool) {
	expression = strings.TrimSpace(expression)
	if m := p.compiled(patPathOf).FindStringSubmatch(expression); m != nil {
		expression = m[1]
	}
	if p.compiled(patVariableName).MatchString(expression) {
		return p.filesOfVariable(expression, seen)
	}
	if m := p.compiled(patPythonOperand).FindStringSubmatch(expression); m != nil {
		return p.filesOfOperands(m[1], m[2] != "")
	}
	end := strings.TrimRight(expression, " \t\n,)]")
	texts := p.compiled(patPythonText).FindAllStringSubmatchIndex(end, -1)
	if len(texts) == 0 || texts[len(texts)-1][1] != len(end) || p.compiled(patPathUnread).MatchString(expression) ||
		strings.Contains(expression[len(end):], "]") && p.compiled(patPathSubscript).MatchString(expression) {
		return nil, false
	}
	reCalls := p.compiled(patPathCalls)
	for _, m := range p.compiled(patPathCall).FindAllStringSubmatch(expression, -1) {
		if !reCalls.MatchString(m[1]) {
			return nil, false
		}
	}
	names := make([]string, len(texts))
	for i, m := range texts {
		names[i] = p.text(end[m[2]:m[3]])
	}
	if strings.Contains(expression, "[") || strings.Contains(p.compiled(patPathJoin).ReplaceAllString(expression, ""), ",") {
		return names, true
	}
	last := names[len(names)-1]
	if p.compiled(patPathStart).MatchString(expression) {
		last = strings.Join(names, "/")
	}
	return []string{last}, true
}

// filesOfOperands returns the operand of the command with a number, or all from
// that one on. It reports false when there is none.
func (p pythonCode) filesOfOperands(number string, isRest bool) (files []string, isNamed bool) {
	at, _ := strconv.Atoi(number)
	if at == 0 || at > len(p.operands) {
		return nil, false
	}
	rest := p.operands[at-1:]
	if !isRest {
		rest = rest[:1]
	}
	return wordValues(rest), true
}

// filesOfVariable returns the files that the values of a variable name. It
// reports false when the variable gets a value in another way than by an
// assignment, a loop or a function of its own. One that was seen before has no
// other files.
func (p pythonCode) filesOfVariable(name string, seen map[string]bool) (files []string, isNamed bool) {
	if seen[name] || len(seen) == maxPythonNames {
		return nil, seen[name]
	}
	seen[name] = true
	others := `\b(?:as|global|nonlocal|def|class|del|import)[ \t]+` + name + `\b|\blambda\b[^:\n]*\b` + name + `\b|(?m:^)[ \t(]*(?:[\w.]+[ \t]*,[ \t]*)*\*?` + name + `[ \t]*,[^=\n]*=[^=]`
	if p.compiled(others).MatchString(p.code) {
		return nil, false
	}
	var values []string
	for _, m := range p.compiled(`(?:^|[;:\n])[ \t]*`+name+`[ \t]*=[ \t]*([^=\n;][^\n;]*)`).FindAllStringSubmatch(p.code, -1) {
		values = append(values, m[1])
	}
	if len(values) != len(p.compiled(`\b`+name+`[ \t]*(?:[-+*/%|&^@:]|//|\*\*|<<|>>)?=(?:[^=]|$)`).FindAllString(p.code, -1)) {
		return nil, false
	}
	reName := p.compiled(`\b` + name + `\b`)
	for _, m := range p.compiled(patPythonLoop).FindAllStringSubmatch(p.code, -1) {
		if m[1] == name {
			values = append(values, m[2])
		} else if reName.MatchString(m[1]) {
			return nil, false
		}
	}
	passed, isKnown := p.argumentsFor(name)
	if !isKnown {
		return nil, false
	}
	values = append(values, passed...)
	for _, value := range values {
		named, isValue := p.filesNamed(value, seen)
		if !isValue {
			return nil, false
		}
		files = append(files, named...)
	}
	return files, len(values) > 0
}

// argumentsFor returns what the calls of the functions in a code hand over as the
// parameter with a name. It reports false when only the run knows all of it.
func (p pythonCode) argumentsFor(name string) (values []string, isKnown bool) {
	reName := p.compiled(`\b` + name + `\b`)
	functions, isRead := p.findAll(patPythonFunction)
	if !isRead {
		return nil, false
	}
	for _, m := range functions {
		parameters, _ := argumentsAt(p.code, m[1])
		for i, parameter := range parameters {
			if !reName.MatchString(parameter) {
				continue
			}
			bare, _, _ := strings.Cut(parameter, ":")
			passed, areKnown := p.argumentsOfCalls(p.code[m[2]:m[3]], i)
			if strings.TrimSpace(bare) != name || !areKnown {
				return nil, false
			}
			values = append(values, passed...)
		}
	}
	return values, true
}

// argumentsOfCalls returns the argument at a place of each call of a function. It
// reports false when the code uses the function in another way, too.
func (p pythonCode) argumentsOfCalls(function string, at int) (values []string, areKnown bool) {
	uses, isRead := p.findAll(`(?:(\.)\s*|\b(def)[ \t]+)?\b` + function + `\b`)
	definitions := 0
	for _, m := range uses {
		if m[4] != -1 {
			definitions++
			continue
		}
		args, isCall := argumentsAt(p.code, m[1])
		if !isCall || m[2] != -1 || len(args) <= at || strings.Contains(strings.Join(args[:at+1], ""), "*") {
			return nil, false
		}
		values = append(values, args[at])
	}
	return values, isRead && definitions == 1
}

// argumentsAt returns the arguments of the call whose bracket stands at a place
// of a code. It reports false when there is none.
func argumentsAt(code string, at int) (args []string, isCall bool) {
	rest := strings.TrimLeft(code[at:], " \t")
	if !strings.HasPrefix(rest, "(") {
		return nil, false
	}
	depth, start := 0, 1
	for i := range len(rest) {
		switch rest[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				if arg := strings.TrimSpace(rest[start:i]); arg != "" {
					args = append(args, arg)
				}
				return args, true
			}
		case ',':
			if depth == 1 {
				args = append(args, rest[start:i])
				start = i + 1
			}
		}
	}
	return nil, false
}

// objectBefore returns the expression in front of the dot at the end of a code,
// such as Path("a") in Path("a").open. It reports false when there is no dot.
func objectBefore(code string) (object string, hasDot bool) {
	code, hasDot = strings.CutSuffix(strings.TrimRight(code, " \t\n"), ".")
	if !hasDot {
		return "", false
	}
	start, depth := len(code), 0
	for start > 0 {
		c := code[start-1]
		switch {
		case c == ')' || c == ']':
			depth++
		case c == '(' || c == '[':
			depth--
		case depth == 0 && strings.IndexByte(pythonNameBytes, c) < 0:
			return code[start:], true
		}
		if depth < 0 {
			return code[start:], true
		}
		start--
	}
	return code, true
}
