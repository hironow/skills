package core

import (
	"slices"
	"strings"
)

func (s *evalState) addArguments(words []Word) {
	s.arguments = append(slices.Clip(s.arguments), wordValues(words))
}

// callFunction judges the body of a function with the arguments of a call.
// Code that is judged later, such as a substitution in the body, sees the
// arguments of every call.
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
	outer := s.arguments
	s.arguments = nil
	s.addArguments(args)
	given := s.arguments
	frame := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}
	s.codeDepth++
	s.walkEvents(body)
	s.codeDepth--
	s.cwd, s.cwdUnresolved, s.cdCount = frame.cwd, frame.unresolved, frame.cdCount
	s.arguments = slices.Concat(given, outer)
	if len(s.arguments) > maxVariableValues {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		s.arguments = s.arguments[:maxVariableValues]
	}
}

func (s *evalState) defineShellAliases(args []Word) {
	for _, a := range args {
		if name, code, ok := strings.Cut(a.Value, "="); ok && s.spend(judgeCost+len(code)) {
			s.functions[name] = parseBash(code+` "$@"`, true).Events
		}
	}
}

// setArguments reads the arguments that set gives to the script: all that
// follow its flags.
func (s *evalState) setArguments(args []Word) {
	for i := 0; i < len(args); i++ {
		switch v := args[i].Value; {
		case v == "--":
			s.addArguments(args[i+1:])
			return
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
			if strings.HasSuffix(v, "o") {
				i++
			}
		default:
			s.addArguments(args[i:])
			return
		}
	}
}
