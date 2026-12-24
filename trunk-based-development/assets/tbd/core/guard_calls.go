package core

import (
	"slices"
	"strconv"
	"strings"
)

const (
	maxRecursion = 2
	maxRotations = 64
)

type shellFunction struct {
	body    []ScriptEvent
	isAlias bool
}

type functionCall struct {
	name    string
	cdCount int
	isLast  bool
}

// callFunction judges the body of a function with the arguments of a call. A
// function that calls itself again and again is judged a last time with each
// argument in each position. An alias does not expand its own name again.
func (s *evalState) callFunction(name string, fn shellFunction, args []Word, redirects []Redirect) {
	outerCalls := 0
	for _, c := range s.activeCalls {
		if c.name != name {
			continue
		}
		if outerCalls++; fn.isAlias || c.isLast || s.codeDepth == maxCodeDepth {
			s.cwdUnresolved = s.cwdUnresolved || s.cdCount != c.cdCount
			return
		}
	}
	if s.codeDepth == maxCodeDepth {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return
	}
	call := functionCall{name, s.cdCount, outerCalls == maxRecursion}
	arguments := [][]string{wordValues(args)}
	if call.isLast {
		arguments = rotations(arguments[0])
	}
	outer, changes, inputs, returns := s.current[argumentList], len(s.journal), len(s.inputs), len(s.returnDirs)
	s.replaceArguments(arguments, true)
	s.inputs = appendTexts(s.inputs, redirects)
	s.activeCalls = append(s.activeCalls, call)
	s.codeDepth++
	s.walkEvents(fn.body)
	s.codeDepth--
	s.activeCalls = s.activeCalls[:len(s.activeCalls)-1]
	s.inputs = s.inputs[:inputs]
	s.joinChanges(changes)
	s.setCurrent(argumentList, outer, false)
	s.cwdUnresolved = s.cwdUnresolved || slices.ContainsFunc(s.returnDirs[returns:], func(dir string) bool { return dir != s.cwd })
	s.returnDirs = s.returnDirs[:returns]
}

func rotations(args []string) [][]string {
	lists := [][]string{args}
	for i := 1; i < min(len(args), maxRotations); i++ {
		lists = append(lists, slices.Concat(args[i:], args[:i]))
	}
	return lists
}

func (s *evalState) defineShellAliases(args []Word) {
	for _, a := range args {
		if name, code, ok := strings.Cut(a.Value, "="); ok && s.spend(judgeCost+len(code)) {
			s.functions[name] = shellFunction{body: parseBash(code+` "$@"`, true).Events, isAlias: true}
		}
	}
}

func (s *evalState) argumentsAt(position int) [][]string {
	var values [][]string
	for _, list := range s.possibleValues(argumentList) {
		if position > len(list) {
			values = append(values, []string{""})
			continue
		}
		values = append(values, list[position-1:position])
	}
	return values
}

func (s *evalState) replaceArguments(lists [][]string, isCertain bool) {
	if isCertain {
		s.setCurrent(argumentList, nil, true)
	}
	for _, list := range lists {
		s.keepValue(argumentList, list)
	}
}

// setArguments reads the arguments that set gives to the script: all that
// follow its flags.
func (s *evalState) setArguments(args []Word, isCertain bool) {
	for i := 0; i < len(args); i++ {
		switch v := args[i].Value; {
		case v == "--":
			s.replaceArguments([][]string{wordValues(args[i+1:])}, isCertain)
			return
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
			if strings.HasSuffix(v, "o") {
				i++
			}
		default:
			s.replaceArguments([][]string{wordValues(args[i:])}, isCertain)
			return
		}
	}
}

// shiftArguments drops the first arguments. In a loop, or by an unknown
// number, it can drop any number of them.
func (s *evalState) shiftArguments(args []Word, isCertain bool) {
	count := 1
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0].Value)
		count, isCertain = n, isCertain && err == nil && n >= 0
	}
	var lists [][]string
	for _, list := range s.possibleValues(argumentList) {
		switch {
		case !isCertain:
			for i := range list {
				lists = append(lists, list[i+1:])
			}
		case count <= len(list):
			lists = append(lists, list[count:])
		default:
			lists = append(lists, list)
		}
	}
	s.replaceArguments(lists, isCertain)
}
