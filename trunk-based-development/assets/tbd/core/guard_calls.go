package core

import (
	"slices"
	"strconv"
	"strings"
)

// callFunction judges the body of a function with the arguments of a call.
func (s *evalState) callFunction(name string, body []ScriptEvent, args []Word) {
	call := name + " " + joinWords(args, wordSource)
	if slices.Contains(s.activeCalls, call) {
		return
	}
	if s.codeDepth == maxCodeDepth {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return
	}
	s.activeCalls = append(s.activeCalls, call)
	defer func() { s.activeCalls = s.activeCalls[:len(s.activeCalls)-1] }()
	outer, changes := s.current[argumentList], len(s.journal)
	frame := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}
	s.replaceArguments([][]string{wordValues(args)}, true)
	s.codeDepth++
	s.walkEvents(body)
	s.codeDepth--
	s.joinChanges(changes)
	s.setCurrent(argumentList, outer, false)
	s.cwd, s.cwdUnresolved, s.cdCount = frame.cwd, frame.unresolved, frame.cdCount
}

func (s *evalState) defineShellAliases(args []Word) {
	for _, a := range args {
		if name, code, ok := strings.Cut(a.Value, "="); ok && s.spend(judgeCost+len(code)) {
			s.functions[name] = parseBash(code+` "$@"`, true).Events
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
