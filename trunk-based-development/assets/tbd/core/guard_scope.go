package core

import (
	"slices"
	"strings"
)

// argumentList is the variable that holds the arguments $1, $2 and so on.
const argumentList = "@"

// variableChange keeps the values that a variable could have before a change.
// isLost tells that they are gone after it.
type variableChange struct {
	name   string
	before [][]string
	isLost bool
}

// possibleValues returns the values that a variable can have at this point. A
// trap can run at any moment and see each value of the script.
func (s *evalState) possibleValues(name string) [][]string {
	name = s.variable(name)
	if s.isAnyMoment {
		return s.values[name]
	}
	return s.current[name]
}

func (s *evalState) setCurrent(name string, values [][]string, isLost bool) {
	name = s.variable(name)
	s.journal = append(s.journal, variableChange{name, s.current[name], isLost})
	s.current[name] = values
}

// keepValue adds a value to those that a variable can have.
func (s *evalState) keepValue(name string, value []string) {
	name = s.variable(name)
	if !s.spend(len(s.values[name]) / 4) {
		return
	}
	s.values[name] = s.withValue(name, s.values[name], value)
	if n := len(s.current[name]); n == 0 || !slices.Equal(s.current[name][n-1], value) {
		s.setCurrent(name, s.withValue(name, s.current[name], value), false)
	}
}

// withValue returns values with value as the last one.
func (s *evalState) withValue(name string, values [][]string, value []string) [][]string {
	values = slices.DeleteFunc(slices.Clone(values), func(v []string) bool { return slices.Equal(v, value) })
	if len(values) == maxVariableValues {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		s.unknownNames[name] = true
		values = values[1:]
	}
	return append(values, value)
}

func hasValue(values [][]string, value []string) bool {
	return slices.ContainsFunc(values, func(v []string) bool { return slices.Equal(v, value) })
}

// joinChanges ends code that may not have run, or that gives some variables
// back: each variable can have any value that it had since then.
func (s *evalState) joinChanges(since int) {
	var first []variableChange
	seen := map[string]bool{}
	for _, c := range s.journal[since:] {
		if c.isLost {
			s.current[c.name] = joinValues(c, s.current[c.name])
		}
		if !seen[c.name] {
			seen[c.name] = true
			first = append(first, variableChange{name: c.name, before: c.before})
		}
	}
	s.journal = append(s.journal[:since], first...)
}

func joinValues(c variableChange, now [][]string) [][]string {
	before := c.before
	if len(before) == 0 && c.name != argumentList {
		before = [][]string{{""}}
	}
	var missing [][]string
	for _, v := range before {
		if !hasValue(now, v) {
			missing = append(missing, v)
		}
	}
	return slices.Concat(missing, now)
}

// undoChanges ends a process: the shell around it keeps its variables.
func (s *evalState) undoChanges(since int) {
	for _, c := range slices.Backward(s.journal[since:]) {
		s.current[c.name] = c.before
	}
	s.journal = s.journal[:since]
}

// hasNewValues reports whether a variable can have a value that it could not
// have then.
func (s *evalState) hasNewValues(since int) bool {
	return s.hasValueThat(since, func(before [][]string, v []string) bool { return !hasValue(before, v) })
}

// hasForeignValues reports whether a variable can have a new value that did not
// grow out of an older one.
func (s *evalState) hasForeignValues(since int) bool {
	return s.hasValueThat(since, func(before [][]string, v []string) bool {
		text := strings.Join(v, " ")
		return !hasValue(before, v) && !slices.ContainsFunc(before, func(old []string) bool {
			part := strings.Join(old, " ")
			return part != "" && strings.Contains(text, part)
		})
	})
}

// hasValueThat asks about each value of the variables that changed since then,
// next to the values that the variable had before.
func (s *evalState) hasValueThat(since int, isWanted func(before [][]string, v []string) bool) bool {
	seen := map[string]bool{}
	for _, c := range s.journal[since:] {
		if seen[c.name] {
			continue
		}
		seen[c.name] = true
		if slices.ContainsFunc(s.current[c.name], func(v []string) bool { return isWanted(c.before, v) }) {
			return true
		}
	}
	return false
}
