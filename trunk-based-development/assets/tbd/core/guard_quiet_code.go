package core

import (
	"regexp"
	"strings"
)

const (
	patPythonName  = `^python(3(\.\d+)?)?$`
	patUVFlags     = `^(-q|-n|--(quiet|no-project|isolated|offline|frozen|locked|no-sync|no-progress|no-config|no-cache|no-dev))$`
	patUVVersion   = `^(-p|--python)$`
	patVersion     = `^\d+(\.\d+)*$`
	patSetsOptions = `^(PYTHON(INSPECT|PATH|HOME|USERBASE)|NODE_(OPTIONS|PATH)|BUN_OPTIONS|PERL5(OPT|DB|LIB)|PERLLIB|RUBY(OPT|LIB))$`

	patJSLoads = `\b(?:require|import)\s*\(\s*["'](?:(?:node:)?` + jsModules + `|\.{1,2}/[\w./-]+\.json)["']\s*\)|\bimport\s+[\w\s{},*$]+?\s+from\s*["'](?:node:)?` + jsModules + `["']|\bprocess\.std(?:out|err)\.write\b`
	jsModules  = `(?:fs|fs/promises|path|os|util|url|assert|crypto|events|buffer|string_decoder|readline|perf_hooks|zlib)`
	patJSRuns  = "\\$`|\\\\u|\\b(?:require|import|eval|Function|constructor|child_process|worker_threads|Worker|mainModule|getBuiltinModule|binding|dlopen|globalThis|Reflect|spawn\\w*|execSync|execFile\\w*|fork|fetch|WebSocket|XMLHttpRequest|EventSource|Deno|Bun)\\b" +
		`|(?:\b(?:vm|repl|cluster|inspector|module|https?|http2|net|tls|dgram)\s*\.|=\s*(?:vm|repl|cluster|inspector|module|https?|http2|net|tls|dgram)\b)\s*\w*` +
		`|\b(?:writeFile|appendFile|createWriteStream|copyFile|openSync|writeSync|writevSync|renameSync|linkSync|symlink|cpSync)|\b(?:write|open|cp)\s*\(|[.{,]\s*(?:rename|link|cp|open|write)\s*[(:,}]`

	patRubyLoads = `\brequire\s*\(?\s*["'](?:json|set|time|date|digest|csv|pp|pathname|stringio|optparse|bigdecimal|securerandom)["']`
	patRubyRuns  = "`|%x|\\b(?:system|exec|spawn|fork|popen\\w*|syscall|eval|\\w+_eval|\\w+_exec|binding|send|__send__|public_send|\\w*method|const_get|require|require_relative|load|autoload|Open3|PTY|Process|Kernel|ObjectSpace|IO|\\w*Socket|Net|URI|DRb|Fiddle|RubyVM|Object|Class|Module" +
		`|open|reopen|trap|write|binwrite|syswrite|rename|cp|mv|link|symlink|FileUtils|inplace\w*)\b|\bFile\.new\b`

	patPerlLoads = `(?:^|[;{}\n])\s*use\s+(?:strict|warnings|utf8|feature|open|integer|bytes|constant|v?5[\d._]*|List::Util|Data::Dumper|JSON::PP|Encode|Time::Local|File::Basename|Getopt::Long)\b`
	patPerlRuns  = "`|\\b(?:system|exec|qx|readpipe|syscall|fork|open|sysopen|dbmopen|CORE|eval|require)\\b" +
		`|(?:^|[;{}\n])\s*(?:use|no)\s+\w|\b(?:do|rename|link|symlink|socket|connect|pipe|tie)\s*[("'$@]|@ARGV|\$\^I|&\s*[{$]|->\s*\$` +
		`|[/}\])!|#,~][msixpodualngcr]*e[msixpodualngcr]*e[msixpodualngcre]*\s*(?:[;})&|\n]|$|(?:if|unless|for|foreach|while|until|and|or)\b)`
	patOpensPipe = `[|<>]`
)

// codeRules tell how a program takes code on its command line, and which code can
// run a program, load other code or write a file.
type codeRules struct {
	takesCode  string
	keepsQuiet string
	editsFiles string
	loads      string
	runs       string
	isPython   bool
	opensPipes bool
}

func rulesOfCode(program string) (rules codeRules, isKnown bool) {
	switch {
	case !isInterpreter(program):
		return codeRules{}, false
	case regexp.MustCompile(patPythonName).MatchString(program):
		return codeRules{isPython: true, takesCode: `^-[BEIOPSbdqsuv]*c$`, keepsQuiet: `^(-[BEIOPSbdqsuv]+|-W\w+|-X\w+)$`}, true
	case program == "node":
		return codeRules{takesCode: `^(-e|-p|-pe|--eval|--print)$`, keepsQuiet: `^--(input-type=(module|commonjs)|no-warnings)$`, loads: patJSLoads, runs: patJSRuns}, true
	case program == "bun":
		return codeRules{takesCode: `^(-e|-p|--eval|--print)$`, keepsQuiet: `^run$`, loads: patJSLoads, runs: patJSRuns}, true
	case program == "deno":
		return codeRules{takesCode: `^eval$`, loads: patJSLoads, runs: patJSRuns}, true
	case program == "ruby":
		return codeRules{takesCode: `^-[nplaw]*e$`, keepsQuiet: `^(-[nplaw]+|-r(json|set|time|date|digest|csv|pp))$`, loads: patRubyLoads, runs: patRubyRuns}, true
	case program == "perl":
		return codeRules{
			takesCode:  `^-[nplaw0-9]*[eE]$`,
			keepsQuiet: `^(-[nplaw0-9]+|-F\S+|-M(strict|warnings|utf8|List::Util|Data::Dumper|JSON::PP|Encode)(=[\w,]+)?)$`,
			editsFiles: `^-[nplaw0-9]*i(\.\w+)?$`,
			loads:      patPerlLoads,
			runs:       patPerlRuns,
			opensPipes: true,
		}, true
	default:
		return codeRules{}, false
	}
}

// quietCode is a code that runs no program and loads no other code: the lines of
// its texts, the files that it writes, and whether it reads files that it does not
// name.
type quietCode struct {
	texts    []string
	written  []string
	readsAny bool
}

// readQuietCode reads the code in another language that a command holds as a
// whole. It reports false for one that can run a text, and for one that the guard
// cannot read to its end.
func (s *evalState) readQuietCode(name string, args []Word, redirects []Redirect) (code quietCode, isQuiet bool) {
	name, args = programBehindUV(name, args)
	rules, isKnown := rulesOfCode(name)
	if !isKnown || s.setsInterpreterOptions() {
		return quietCode{}, false
	}
	text, files, editsFiles, isWhole := s.codeInCommand(rules, args, redirects)
	switch {
	case !isWhole:
		return quietCode{}, false
	case rules.isPython:
		return s.readQuietPython(text, files)
	case s.compiled(rules.runs).MatchString(s.compiled(rules.loads).ReplaceAllString(text, " ")):
		return quietCode{}, false
	}
	code = quietCode{texts: strings.FieldsFunc(withLineBreaks(text), func(r rune) bool { return strings.ContainsRune("\"'`/|\n", r) }), readsAny: true}
	for _, file := range files {
		if rules.opensPipes && (file.HasExpansion || s.compiled(patOpensPipe).MatchString(file.Value)) {
			return quietCode{}, false
		}
		if editsFiles {
			code.written = append(code.written, file.Value)
		}
	}
	return code, true
}

// withLineBreaks breaks the lines of a text where a code writes \n for it.
func withLineBreaks(text string) string {
	return strings.ReplaceAll(text, `\n`, "\n")
}

// programBehindUV returns the program that uv run starts, and its arguments.
func programBehindUV(name string, args []Word) (program string, rest []Word) {
	if name != "uv" || len(args) == 0 || args[0].Value != "run" {
		return name, args
	}
	reFlags, reVersion := regexp.MustCompile(patUVFlags), regexp.MustCompile(patUVVersion)
	for i := 1; i < len(args); i++ {
		switch v := args[i].Value; {
		case reFlags.MatchString(v):
		case reVersion.MatchString(v) && i+1 < len(args) && regexp.MustCompile(patVersion).MatchString(args[i+1].Value):
			i++
		default:
			return v, args[i+1:]
		}
	}
	return name, args
}

// setsInterpreterOptions reports whether the script sets a variable from which an
// interpreter takes more options or the folders of its modules, and so more code.
func (s *evalState) setsInterpreterOptions() bool {
	reOptions := s.compiled(patSetsOptions)
	for name := range s.values {
		if reOptions.MatchString(name) {
			return true
		}
	}
	for name := range s.unknownNames {
		if reOptions.MatchString(name) {
			return true
		}
	}
	return false
}

// codeInCommand returns the code that stands behind flags such as -c, or else in
// the input of the command, and the operands behind it.
func (s *evalState) codeInCommand(rules codeRules, args []Word, redirects []Redirect) (code string, files []Word, editsFiles, isWhole bool) {
	var texts []string
	readsInput := false
read:
	for len(args) > 0 {
		arg := args[0]
		switch {
		case arg.HasExpansion || !strings.HasPrefix(arg.Value, "-") && !s.isCodeFlag(rules, arg.Value):
			break read
		case s.compiled(rules.takesCode).MatchString(arg.Value):
			if len(args) == 1 || args[1].HasExpansion || strings.HasPrefix(args[1].Value, "-") {
				return "", nil, false, false
			}
			texts = append(texts, args[1].Value)
			args = args[1:]
			if rules.isPython {
				args = args[1:]
				break read
			}
		case arg.Value == "-" && len(texts) == 0:
			readsInput = true
			args = args[1:]
			break read
		case rules.editsFiles != "" && s.compiled(rules.editsFiles).MatchString(arg.Value):
			editsFiles = true
		case !s.isCodeFlag(rules, arg.Value):
			return "", nil, false, false
		}
		args = args[1:]
	}
	if len(texts) > 0 {
		return strings.Join(texts, "\n"), args, editsFiles, true
	}
	if len(args) > 0 && !readsInput {
		return "", nil, false, false
	}
	code, isWhole = wholeInput(redirects)
	return code, args, editsFiles, isWhole
}

func (s *evalState) isCodeFlag(rules codeRules, arg string) bool {
	return s.compiled(rules.takesCode).MatchString(arg) || rules.keepsQuiet != "" && s.compiled(rules.keepsQuiet).MatchString(arg)
}

// spellProgram fills in what a program does that has no rule of its own.
func (s *evalState) spellProgram(c *spelledCommand, redirects []Redirect) {
	for _, r := range redirects {
		if r.Text != "" {
			c.files = append(c.files, Word{Value: r.Text})
		}
	}
	c.isLoud = !isQuiet(c.name, c.args) && !s.holdsQuietCode(c, redirects)
}

// holdsQuietCode reports whether a command only runs a code that is quiet and
// writes no file but notes and data. It adds what the code does to the command.
func (s *evalState) holdsQuietCode(c *spelledCommand, redirects []Redirect) bool {
	code, isQuiet := s.readQuietCode(c.name, c.args, redirects)
	if !isQuiet {
		return false
	}
	c.inCode = code.texts
	if code.readsAny {
		c.files = append(c.files, Word{HasExpansion: true})
	}
	if len(code.written) == 0 {
		return true
	}
	for _, file := range code.written {
		if isNonDataPath(s.goos, slashPath(s.goos, file)) && noteName(file, nil) == "" {
			return false
		}
	}
	c.outputs = code.written
	if c.isWritten {
		c.outputs = nil
	}
	c.isWritten = true
	return true
}
