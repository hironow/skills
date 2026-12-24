package core

import (
	"slices"
	"strings"
)

// openPart is a part of the script that the judge is in: a subshell, a branch
// or a command with an input. It keeps what the shell had in front of it.
type openPart struct {
	dirs    workDirs
	after   *workDirs
	traps   int
	changes int
	inputs  int
	printed int
	outputs []Redirect

	knewInput     bool
	hadOwnInput   bool
	knewArguments bool
	at            int
	body          *unknownParts
}

func (s *evalState) walkEvents(events []ScriptEvent) {
	var open []openPart
	var body *unknownParts
	at := 0
	enter := func() {
		open = append(open, openPart{s.workDirs, nil, len(s.traps), len(s.journal), len(s.inputs), len(s.printed), nil, s.knowsInput, s.hasOwnInput, s.knowsArguments, at, body})
		body = nil
	}
	leave := func() openPart {
		last := open[len(open)-1]
		open = open[:len(open)-1]
		return last
	}
	for i, ev := range events {
		at = i
		change := s.lastChange
		s.lastChange = nil
		switch ev.Kind {
		case EventCommand:
			s.judgeCommand(ev)
			s.lastChange = s.lastChange.of(ev, s.functions)
		case EventNegation:
			s.lastChange = change.negated()
		case EventAssign:
			for _, a := range ev.Assignments {
				s.assign(a)
			}
		case EventDefine:
			s.defineFunction(ev.Words[0].Value, shellFunction{body: ev.Body}, ev.isCertain)
			body = s.startBody(ev.Words[0].Value)
		case EventLoop:
			s.walkLoop(ev.Body)
		case EventSubstitution:
			enter()
			outer, passedInput := s.printed, s.passesInput
			s.printed, s.passesInput, s.hasOwnInput = nil, false, false
			s.walkEvents(ev.Body)
			output := s.printed
			if s.passesInput {
				output = slices.Concat(s.inputs, output)
			}
			s.printed, s.passesInput = outer, passedInput
			s.endProcess(leave())
			s.keepOutput(ev.Words[0].Value, output)
			s.knownOutputs[ev.Words[0].Value] = len(output) > 0 && s.printsKnownText(ev.Body)
		case EventPipeline:
			s.pipelines++
			enter()
		case EventPipe:
			pipeline := open[len(open)-1]
			s.inputs = append(slices.Clip(s.inputs), s.printed[pipeline.printed:]...)
			s.knowsInput = i-pipeline.at < maxKnownEvents && s.printsKnownText(events[pipeline.at:i])
			s.hasOwnInput = true
		case EventSubshellEnter:
			enter()
		case EventSubshellExit:
			s.endProcess(leave())
		case EventInput:
			enter()
			s.judgeCommand(ev)
			s.knowsInput = s.knowsInput && !readsFile(ev.Redirects)
			s.hasOwnInput = s.hasOwnInput || readsFile(ev.Redirects)
			open[len(open)-1].outputs = s.outputsOf(ev.Redirects)
		case EventInputEnd:
			part := leave()
			s.inputs, s.knowsInput, s.hasOwnInput = s.inputs[:part.inputs], part.knewInput, part.hadOwnInput
			s.keepWritten(part.outputs, part.printed, false)
		case EventBranchEnter:
			if change == nil || !ev.isAfterSuccess {
				enter()
				break
			}
			s.workDirs = change.failed
			enter()
			s.workDirs = change.done
		case EventElse:
			last := &open[len(open)-1]
			if change == nil {
				change = &directoryChange{done: s.workDirs, failed: s.or(last.dirs)}
			}
			last.after, last.changes = &change.done, len(s.journal)
			s.workDirs = change.failed
		case EventBranchExit:
			part := leave()
			s.endBranch(part, ev.isFinal)
			s.endBody(part.body, part.changes)
		}
	}
	s.lastChange = nil
}

// outputsOf returns the redirects of a group of commands that write files,
// with the values that their targets have in front of it.
func (s *evalState) outputsOf(redirects []Redirect) []Redirect {
	files := outputFiles(redirects)
	for i, r := range files {
		if filled := newValueForms([]Word{r.Target}, s.valuesOf).fill([]Word{r.Target}, 0); len(filled) > 0 {
			files[i].Target = filled[0]
		}
	}
	return files
}

// print keeps a text that a command prints, or gets as its input.
func (s *evalState) print(text string) {
	s.texts = append(s.texts, text)
	s.printed = append(s.printed, text)
}

// keepOutput gives a substitution its values: each text that it can print, and
// all of them in a row.
func (s *evalState) keepOutput(name string, texts []string) {
	if !s.spend(2 * len(texts)) {
		return
	}
	s.setCurrent(name, nil, false)
	for _, text := range append(slices.Clip(texts), strings.Join(texts, "")) {
		if text = strings.TrimRight(text, "\n"); text != "" {
			s.keepValue(name, []string{text})
		}
	}
}

// endProcess gives the shell back what it had before a process of its own.
func (s *evalState) endProcess(p openPart) {
	s.judgeTraps(p.traps)
	s.undoChanges(p.changes)
	s.workDirs, s.knowsArguments, s.hasOwnInput = p.dirs, p.knewArguments, p.hadOwnInput
}

// endBranch keeps what the shell has when the branch ran and when it did not.
// A branch that is final ends with exit or return.
func (s *evalState) endBranch(p openPart, isFinal bool) {
	s.joinChanges(p.changes)
	otherwise := p.dirs
	if p.after != nil {
		otherwise = *p.after
	}
	if isFinal {
		s.workDirs = otherwise
	} else {
		s.workDirs = s.or(otherwise)
	}
}
