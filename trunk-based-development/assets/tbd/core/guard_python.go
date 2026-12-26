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

	maxPythonCalls = 200
)

// pythonCode is a Python code without its comments. The number of a text stands
// in the place of the text, and lines are the lines of all texts.
type pythonCode struct {
	compiledPatterns
	code  string
	texts []string
	lines []string
}

// readQuietPython reads a Python code that runs no program. It reports false when
// the code can run one, loads code that the guard does not know, or writes a file.
func (s *evalState) readQuietPython(text string) (code quietCode, isQuiet bool) {
	python, isRead := readPython(text)
	python.compiledPatterns = s.compiledPatterns
	if !isRead || s.compiled(patPythonRuns).MatchString(s.compiled(patPythonLoads).ReplaceAllString(python.code, " ")) || s.compiled(patPythonMoves).MatchString(python.code) {
		return quietCode{}, false
	}
	code.texts = python.lines
	code.readsAny = s.compiled(patPythonLooks).MatchString(python.code)
	return code, python.writesNoFile()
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

// writesNoFile reports whether a code opens files only to read them.
func (p pythonCode) writesNoFile() bool {
	calls, isRead := p.findAll(patPythonFiles)
	for _, m := range calls {
		args, isCall := argumentsAt(p.code, m[1])
		isMethod := strings.HasSuffix(strings.TrimRight(p.code[:m[0]], " \t\n"), ".")
		switch p.code[m[2]:m[3]] {
		case "replace":
			isRead = isRead && isMethod && len(args) > 1
		case "open":
			modeAt := 1
			if isMethod {
				modeAt = 0
			}
			mode, isMode := p.modeOf(args, modeAt)
			isRead = isRead && isCall && isMode && !strings.ContainsAny(mode, "wax+")
		default:
			return false
		}
	}
	return isRead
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
