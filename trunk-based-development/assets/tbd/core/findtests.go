package core

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// foundFile is a file or directory of the guard rails, as a search names it.
// When it isAny, it stands for each file of its directory.
type foundFile struct {
	path  string
	depth int
	isDir bool
	isAny bool
}

// foundCommand returns the words up to the ; or {} + that ends a command of
// find, and how many words that takes.
func foundCommand(words []Word) (command []Word, size int) {
	for i, w := range words {
		if w.Value == ";" || w.Value == "+" && i > 0 && words[i-1].Value == "{}" {
			return words[:i], i + 1
		}
	}
	return words, len(words)
}

// answer is what a test of find says about a file. Only the run knows some of them.
type answer int

const (
	never answer = iota
	perhaps
	certain
)

func answerOf(ok bool) answer {
	if ok {
		return certain
	}
	return never
}

// findTests reads the tests and actions of find for one file.
type findTests struct {
	words     []Word
	at        int
	file      foundFile
	patterns  map[string]filePattern
	isPruned  bool
	isOutside bool
	hasAction bool
	actions   []int
}

func (e *findTests) next() string {
	if e.at < len(e.words) {
		return e.words[e.at].Value
	}
	return ""
}

// list reads a, b. when says whether find gets to this place.
func (e *findTests) list(when answer) answer {
	result := e.either(when)
	for e.next() == "," {
		e.at++
		result = e.either(when)
	}
	return result
}

// either reads a -o b.
func (e *findTests) either(when answer) answer {
	result := e.both(when)
	for e.next() == "-o" || e.next() == "-or" {
		e.at++
		result = max(result, e.both(min(when, certain-result)))
	}
	return result
}

// both reads a b, which is the same as a -a b.
func (e *findTests) both(when answer) answer {
	result := e.not(when)
	for e.at < len(e.words) && e.next() != "-o" && e.next() != "-or" && e.next() != "," && e.next() != ")" {
		if e.next() == "-a" || e.next() == "-and" {
			e.at++
		}
		result = min(result, e.not(min(when, result)))
	}
	return result
}

func (e *findTests) not(when answer) answer {
	switch e.next() {
	case "!", "-not":
		e.at++
		return certain - e.not(when)
	case "(":
		e.at++
		result := e.list(when)
		e.at++
		return result
	}
	return e.test(when)
}

func (e *findTests) test(when answer) answer {
	at, name := e.at, e.next()
	e.at++
	argument, isKnown := "", true
	if e.at < len(e.words) && !strings.HasPrefix(e.next(), "-") && !slices.Contains([]string{"(", ")", "!", ",", ""}, e.next()) {
		argument, isKnown = e.next(), !strings.Contains(e.next(), "$")
	}
	switch name {
	case "-delete", "-print", "-print0", "-ls", "-prune", "-true", "-depth", "-xdev", "-mount", "-empty", "-false", "-quit":
	case "-exec", "-execdir", "-ok", "-okdir":
		_, size := foundCommand(e.words[e.at:])
		e.at += size
	default:
		if argument != "" {
			e.at++
		}
	}
	if name == "-delete" || name == "-print" || name == "-print0" || name == "-printf" || name == "-ls" || runsCommand(name) {
		e.hasAction = true
		if when != never {
			e.actions = append(e.actions, at)
		}
	}
	return e.answer(name, argument, isKnown, when)
}

func (e *findTests) answer(name, argument string, isKnown bool, when answer) answer {
	switch name {
	case "-prune":
		e.isPruned = e.isPruned || when == certain
		return certain
	case "-delete", "-print", "-print0", "-printf", "-ls", "-true", "-depth", "-xdev", "-mount":
		return certain
	case "-empty", "-false":
		return never
	case "-maxdepth", "-mindepth":
		if limit, err := strconv.Atoi(argument); err == nil {
			e.isOutside = e.isOutside || name == "-maxdepth" && e.file.depth > limit || name == "-mindepth" && e.file.depth < limit && !e.file.isAny
		}
		return certain
	case "-type":
		if e.file.isAny {
			return perhaps
		}
		return answerOf(e.file.isDir && strings.Contains(argument, "d") || !e.file.isDir && strings.Contains(argument, "f"))
	}
	text := e.file.path
	switch name {
	case "-name", "-iname":
		text = path.Base(text)
	case "-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex":
	default:
		return perhaps
	}
	pattern, ok := e.patterns[name+argument]
	if !ok {
		pattern = newFilePattern(name, argument)
		e.patterns[name+argument] = pattern
	}
	switch {
	case !isKnown || pattern.expr == nil || e.file.isAny:
		return perhaps
	case !pattern.isExact && pattern.expr.MatchString(text):
		return perhaps
	}
	return answerOf(pattern.expr.MatchString(text))
}

// filePattern is what a test such as -name compares with. It is ready to use,
// because find puts the same test to each file.
type filePattern struct {
	expr    *regexp.Regexp
	isExact bool
}

func newFilePattern(test, text string) filePattern {
	kind, ignoresCase := strings.CutPrefix(test, "-i")
	if strings.TrimPrefix(kind, "-") != "regex" {
		expr, isExact := compilePattern(text, ignoresCase)
		return filePattern{expr, isExact}
	}
	flags := ""
	if ignoresCase {
		flags = "(?i)"
	}
	expr, err := regexp.Compile(flags + "^(?:" + strings.NewReplacer(`\|`, "|", `\(`, "(", `\)`, ")").Replace(text) + ")$")
	if err != nil {
		return filePattern{}
	}
	return filePattern{expr, true}
}

func runsCommand(action string) bool {
	return action == "-exec" || action == "-execdir" || action == "-ok" || action == "-okdir"
}
