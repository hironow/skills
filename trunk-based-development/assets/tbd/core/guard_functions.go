package core

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// unknownParts is what the guard did not know in front of the body of a
// function. The guard judges a body on its own, without the arguments, and at
// each call with them. Then what only the arguments decide is known.
type unknownParts struct {
	targetUnresolved bool
	runsUnseenCode   bool
	readsCode        bool
	cwdUnresolved    bool
	unknownNames     map[string]bool
	hasUnseenCalls   bool

	knewArguments   bool
	hasUnseenCaller bool
}

// startBody returns what is unknown in front of the body of a function. In a
// loop a call can stand in front of the function.
func (s *evalState) startBody(name string) *unknownParts {
	before := &unknownParts{s.targetUnresolved, s.runsUnseenCode, s.readsCode, s.cwdUnresolved, nil, s.hasUnseenCalls, s.knowsArguments, s.loopDepth > 0 || isCalledByShell(name)}
	s.knowsArguments = false
	s.openBodies++
	if before.hasUnseenCaller || !s.spend(len(s.unknownNames)) {
		before.hasUnseenCaller = true
		return before
	}
	before.unknownNames = maps.Clone(s.unknownNames)
	return before
}

// endBody forgets what the body of a function left unknown on its own, unless
// something that the guard does not see can call the function. since is where
// the changes of its variables start.
func (s *evalState) endBody(before *unknownParts, since int) {
	if before == nil {
		return
	}
	s.knowsArguments = before.knewArguments
	s.openBodies--
	if before.hasUnseenCaller {
		return
	}
	s.hasUnknownBody = s.hasUnknownBody || s.targetUnresolved != before.targetUnresolved || s.runsUnseenCode != before.runsUnseenCode ||
		s.readsCode != before.readsCode || s.cwdUnresolved != before.cwdUnresolved || len(s.unknownNames) != len(before.unknownNames)
	s.targetUnresolved, s.runsUnseenCode, s.readsCode = before.targetUnresolved, before.runsUnseenCode, before.readsCode
	s.cwdUnresolved, s.unknownNames, s.hasUnseenCalls = before.cwdUnresolved, before.unknownNames, before.hasUnseenCalls
	for _, c := range s.journal[since:] {
		s.current[c.name] = slices.DeleteFunc(slices.Clone(s.current[c.name]), func(value []string) bool {
			return strings.Contains(strings.Join(value, " "), "$") && indexOfValue(c.before, value) < 0
		})
	}
}

// isCalledByShell reports whether a shell calls a function with that name by
// itself, such as one for a command that it does not find.
func isCalledByShell(name string) bool {
	switch name {
	case "command_not_found_handle", "command_not_found_handler", "chpwd", "precmd", "preexec", "periodic", "zshexit", "zshaddhistory":
		return true
	default:
		return strings.HasPrefix(name, "TRAP")
	}
}

// areArgumentsKnown reports whether the run decides nothing about the arguments
// of a call but which files a pattern names, and how many they are.
func (s *evalState) areArgumentsKnown(args []Word) bool {
	return !s.guessesOutput && !slices.ContainsFunc(args, func(w Word) bool {
		return w.HasExpansion && !isOnlyPattern(w) || s.dropsPatterns && hasPattern(w.Value)
	})
}

// isKnownArgument reports whether an expansion stands for arguments of a call
// that the guard knows.
func (s *evalState) isKnownArgument(e Expansion) bool {
	position, err := strconv.Atoi(e.Name)
	isArgument := e.Name == argumentList || e.Name == "*" || err == nil && position > 0
	if e.isIndirect {
		isArgument = e.Name == "#"
	}
	return s.knowsArguments && isArgument && (e.operator.name == "" || e.operator.isKnownSlice())
}

// isKnownSlice reports whether numbers tell which part of a value is taken.
func (o valueOperator) isKnownSlice() bool {
	return o.name == ":" && !slices.ContainsFunc(o.operands, func(w Word) bool {
		_, err := strconv.Atoi(strings.TrimSpace(w.Value))
		return err != nil
	})
}

// noteOtherCommand counts a command of which the guard does not know all that it
// does. One that only the run names can be a function.
func (s *evalState) noteOtherCommand(cmd Word, name string, args []Word) {
	s.hasUnseenCalls = s.hasUnseenCalls || cmd.HasExpansion
	if !isReadOnly(name, args) && !changesOnlyItsFiles(name) && !handsOver(name) && len(s.functions[cmd.Value]) == 0 {
		s.otherCommands++
	}
}
