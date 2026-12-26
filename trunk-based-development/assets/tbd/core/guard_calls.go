package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxRecursion = 2
	maxRotations = 64

	maxFunctionBodies = 16

	patOnlyUnknown = `^(\$\w+|\$\(\))+$`
)

type shellFunction struct {
	body      []ScriptEvent
	isAlias   bool
	isCertain bool
}

type functionCall struct {
	name   string
	dirs   workDirs
	isLast bool
}

// defineFunction adds a body that a name can have. A definition that surely runs
// takes the others away.
func (s *evalState) defineFunction(name string, fn shellFunction, isCertain bool) {
	s.hasOtherFunction = s.hasOtherFunction || s.codeDepth > 0 || fn.isAlias
	if fn.isCertain = isCertain && s.codeDepth == 0 && s.openBodies == 0; fn.isCertain {
		s.functions[name] = nil
	}
	if len(s.functions[name]) == maxFunctionBodies {
		s.exceedsLimit = true
		return
	}
	s.functions[name] = append(slices.Clip(s.functions[name]), fn)
}

// unsetFunctions keeps the bodies of functions that the shell may no longer have.
func (s *evalState) unsetFunctions(args []Word) {
	for name, bodies := range s.functions {
		if !slices.ContainsFunc(args, func(w Word) bool { return w.HasExpansion || w.Value == name }) {
			continue
		}
		s.functions[name] = slices.Clone(bodies)
		for i := range bodies {
			s.functions[name][i].isCertain = false
		}
	}
}

// callFunctions judges the bodies that a name can have. Without a certain one,
// the shell may know no such function and stay where it is.
func (s *evalState) callFunctions(name string, args []Word, redirects []Redirect) {
	start, bodies := s.workDirs, s.functions[name]
	if !slices.ContainsFunc(bodies, func(fn shellFunction) bool { return fn.isCertain }) {
		defer func() { s.workDirs = s.or(start) }()
	}
	for i, fn := range bodies {
		before := s.workDirs
		s.workDirs = start
		s.callFunction(name, fn, args, redirects)
		if i > 0 {
			s.workDirs = s.or(before)
		}
	}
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
			s.cwdUnresolved = s.cwdUnresolved || c.dirs.or(s.workDirs).size() != c.dirs.size()
			return
		}
	}
	if s.codeDepth == maxCodeDepth {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return
	}
	call := functionCall{name, s.workDirs, outerCalls == maxRecursion}
	arguments := argumentLists(args)
	if call.isLast {
		arguments = rotations(arguments[0])
	}
	outer, changes, inputs, returns := s.current[argumentList], len(s.journal), len(s.inputs), len(s.returnDirs)
	knewArguments := s.knowsArguments
	s.knowsArguments = !call.isLast && s.areArgumentsKnown(args)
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
	s.knowsArguments = knewArguments
	for _, dirs := range s.returnDirs[returns:] {
		s.workDirs = s.or(dirs)
	}
	s.returnDirs = s.returnDirs[:returns]
}

// argumentLists returns the arguments with all words in their places, and
// without the words of which nothing may be left.
func argumentLists(args []Word) [][]string {
	kept := slices.DeleteFunc(slices.Clone(args), canBeEmpty)
	if len(kept) == len(args) {
		return [][]string{wordValues(args)}
	}
	return [][]string{wordValues(args), wordValues(kept)}
}

// mayVanish reports whether the shell can drop a word. The body of a function
// counts where a call gives it its arguments.
func (s *evalState) mayVanish(w Word) bool {
	return s.openBodies == 0 && canBeEmpty(w)
}

// canBeEmpty reports whether only expansions without quotes stand in a word. The
// value of a variable can be one that is not known either, such as "$1".
func canBeEmpty(w Word) bool {
	return w.wasSplit && (w.HasExpansion && knownText(w) == "" || regexp.MustCompile(patOnlyUnknown).MatchString(w.Value))
}

// withLoopWords returns the words of a command. A loop gives its variable one
// word each time, and never an empty one.
func (s *evalState) withLoopWords(words []Word) []Word {
	isLoopWord := func(w Word) bool {
		return w.wasSplit && len(w.Expansions) == 1 && s.isLoopWord[w.Expansions[0].Name] && knownText(w) == ""
	}
	if !slices.ContainsFunc(words, isLoopWord) {
		return words
	}
	words = slices.Clone(words)
	for i, w := range words {
		words[i].wasSplit = w.wasSplit && !isLoopWord(w)
	}
	return words
}

// orCurrentDirectory adds the current directory to the places where a search
// starts when the shell can drop all of them.
func (s *evalState) orCurrentDirectory(starts []Word) []Word {
	if slices.ContainsFunc(starts, func(w Word) bool { return !s.mayVanish(w) }) {
		return starts
	}
	return append(slices.Clip(starts), Word{Value: "."})
}

func rotations(args []string) [][]string {
	lists := [][]string{args}
	for i := range args[min(1, len(args)):min(len(args), maxRotations)] {
		lists = append(lists, slices.Concat(args[i+1:], args[:i+1]))
	}
	return lists
}

func (s *evalState) defineShellAliases(args []Word) {
	for _, a := range args {
		if name, code, ok := strings.Cut(a.Value, "="); ok && s.spend(judgeCost+len(code)) {
			s.defineFunction(name, shellFunction{body: parseBash(code+` "$@"`, true).Events, isAlias: true}, false)
		}
	}
}

func (s *evalState) argumentsAt(position int) [][]string {
	var values [][]string
	for _, list := range s.possibleValues(argumentList) {
		at := min(position-1, len(list))
		for i := s.indexOfPattern(list); i < at; i++ {
			values = append(values, list[i:i+1])
		}
		if at == len(list) {
			values = append(values, []string{""})
			continue
		}
		values = append(values, list[at:position])
	}
	return values
}

// indexOfPattern returns where the first pattern stands in a list. It can be
// several words, so that the words behind it stand further back.
func (s *evalState) indexOfPattern(list []string) int {
	if s.spend(1 + len(list)/8) {
		if at := slices.IndexFunc(list, hasPattern); at >= 0 {
			return at
		}
	}
	return len(list)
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
			s.replaceArguments(argumentLists(args[i+1:]), isCertain)
			s.knowsArguments = (isCertain || s.knowsArguments) && s.areArgumentsKnown(args)
			return
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
			if strings.HasSuffix(v, "o") {
				i++
			}
			s.hasUnseenCalls = s.hasUnseenCalls || strings.Contains(v, "a") || strings.HasPrefix(args[min(i, len(args)-1)].Value, "a")
		default:
			s.replaceArguments(argumentLists(args[i:]), isCertain)
			s.knowsArguments = (isCertain || s.knowsArguments) && s.areArgumentsKnown(args)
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
		count, isCertain = n, isCertain && err == nil && n >= 0 && args[0].Value != calculated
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
		if isCertain {
			dropped := list[:min(count, len(list))]
			at := min(s.indexOfPattern(list), len(dropped))
			for i := range dropped[at:] {
				lists = append(lists, list[at+i:])
			}
		}
	}
	s.replaceArguments(lists, isCertain)
}
