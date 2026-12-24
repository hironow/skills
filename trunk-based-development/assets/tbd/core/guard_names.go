package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// variableNames tells which names stand for the same variable. After
// declare -n r=f, r is another name of f.
type variableNames struct {
	sameAs     map[string]string
	isShared   map[string]bool
	references map[string]bool
}

func newVariableNames() variableNames {
	return variableNames{map[string]string{}, map[string]bool{}, map[string]bool{}}
}

// variable returns the name under which the values of a variable are kept.
func (n variableNames) variable(name string) string {
	for n.sameAs[name] != "" {
		name = n.sameAs[name]
	}
	return name
}

// refer makes name another name of each variable that the words can spell.
func (s *evalState) refer(a Assignment) {
	s.references[a.Name] = true
	forms := newValueForms(a.Words, s.valuesOf)
	for round := range max(1, forms.rounds) {
		for _, w := range forms.fill(a.Words, round) {
			target, _, _ := strings.Cut(w.Value, "[")
			if regexp.MustCompile(patVariableName).MatchString(target) {
				s.shareVariable(a.Name, target)
			}
		}
	}
}

// shareVariable lets two names share what each of them can hold. What one of
// them loses, the other can still have.
func (s *evalState) shareVariable(name, target string) {
	from, to := s.variable(name), s.variable(target)
	s.unknownNames[name], s.unknownNames[target] = true, true
	s.isShared[to] = true
	if from == to {
		return
	}
	values := slices.Concat(s.current[from], s.current[to])
	s.values[to] = slices.Concat(s.values[from], s.values[to])
	s.sameAs[from] = to
	s.setCurrent(to, values, false)
}

// isReference reports whether an assignment chooses the variable that a name
// stands for: declare -n r=f, or the first value of r after declare -n r.
func (s *evalState) isReference(a Assignment) bool {
	return a.isReference || s.references[a.Name] && (a.EachWord || s.sameAs[a.Name] == "")
}

// assignText reads an assignment that is the text of a word: declare "$n=$v".
func (s *evalState) assignText(a Assignment) {
	forms := newValueForms(a.Words, s.valuesOf)
	for round := range max(1, forms.rounds) {
		for _, w := range forms.fill(a.Words, round) {
			name, value, ok := strings.Cut(w.Value, "=")
			switch {
			case !ok:
			case a.isReference:
				s.refer(Assignment{Name: name, Words: []Word{{Value: value}}})
			default:
				s.addValue(strings.TrimSuffix(name, "+"), []string{value})
			}
		}
	}
}

// valuesOfName returns the values of a variable or of an argument such as $1.
func (s *evalState) valuesOfName(name string) [][]string {
	if position, err := strconv.Atoi(name); err == nil && position > 0 {
		return s.argumentsAt(position)
	}
	if s.isWorkDir(name) {
		return s.shownDirs(name)
	}
	if name == "*" {
		name = argumentList
	}
	return s.possibleValues(name)
}

// valuesBehind returns the values of each variable that the value of name
// names, as ${!name} does. ${!#} is the last argument.
func (s *evalState) valuesBehind(name string) [][]string {
	var values [][]string
	if name == "#" {
		for _, list := range s.possibleValues(argumentList) {
			if len(list) == 0 {
				list = []string{""}
			}
			values = append(values, list[len(list)-1:])
		}
		return values
	}
	for _, target := range s.valuesOfName(name) {
		values = append(values, s.valuesOfName(strings.Join(target, " "))...)
	}
	return values
}
