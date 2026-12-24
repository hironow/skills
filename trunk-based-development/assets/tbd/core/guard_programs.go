package core

import (
	"slices"
	"strings"
)

const (
	patBeforeCode    = `^(--?[\w-]+=|[A-Za-z_]\w*=|(Proxy|Local)Command |spawn |[%0-9,$+]*(silent!? *)?!)+`
	patParallelValue = `^-([jnNLPdCIS]|-(jobs|max-args|max-procs|delimiter|colsep|joblog|results|timeout|retries|delay|tmpdir|workdir))$`
	patGitTool       = `^(?i:(core|sequence|interactive|gpg)\.(pager|editor|sshCommand|askPass|fsmonitor|diffFilter|program)|diff\.external|pager\..+|credential\.(.+\.)?helper|.+\.(command|cmd|textconv|driver|clean|smudge|process))$`
)

// runsTexts reports whether a program hands its arguments of several words to a
// shell.
func runsTexts(name string) bool {
	switch name {
	case "tar", "bsdtar", "rsync", "sort", "rg", "man", "zip", "script", "su", "runuser", "watch", "hyperfine", "tmux", "screen",
		"entr", "flock", "concurrently", "nodemon", "mise", "nix", "nix-shell", "ssh", "expect":
		return true
	default:
		return false
	}
}

// sendsTexts reports whether a program only sends or shows its arguments of
// several words.
func sendsTexts(name string) bool {
	switch name {
	case "curl", "wget", "http", "notify-send", "logger", "mail":
		return true
	default:
		return false
	}
}

// judgeTexts judges the arguments of a program that can be code for a shell. In
// a program that is not known to run them, a text counts when it starts with cd or a
// command that changes files and names a guard rail.
func (s *evalState) judgeTexts(name string, args []Word) {
	switch {
	case isInterpreter(name):
		return
	case name == "man":
		args = flagValues(args, "P", "--pager")
	case name == "rg":
		args = flagValues(args, "", "--pre")
	case takesNoCommand(name) || isReader(name) || sendsTexts(name):
		return
	}
	outer := s.mayRunElsewhere
	s.mayRunElsewhere = true
	for _, a := range args {
		if !strings.ContainsAny(a.Value, " \t\n") {
			continue
		}
		code := s.compiled(patBeforeCode).ReplaceAllString(strings.ReplaceAll(a.Value, "=exec=", "="), "")
		first, _, _ := strings.Cut(code, " ")
		isCode := runsTexts(name) || (first == "cd" || isJudgedOperand(first) || isWriter(first)) && s.mentionsGuardPath(code)
		if !isCode {
			continue
		}
		writes, isUnresolved := s.writesGuardrail, s.targetUnresolved
		s.judgeShellCode([]Word{{Value: code}})
		if name == "ssh" && !strings.Contains(a.Value, "Command") {
			s.writesGuardrail, s.targetUnresolved = writes, isUnresolved
		}
	}
	s.mayRunElsewhere = outer
}

// judgeParallel judges the command that GNU parallel runs for each argument
// behind :::, or for each line of its input as xargs does.
func (s *evalState) judgeParallel(args []Word) {
	for len(args) > 0 && strings.HasPrefix(args[0].Value, "-") {
		args = args[min(len(args), 1+len(s.compiled(patParallelValue).FindAllString(args[0].Value, 1))):]
	}
	end := slices.IndexFunc(args, func(w Word) bool { return strings.HasPrefix(w.Value, ":::") })
	if end < 0 {
		var command []Word
		for _, a := range args {
			for _, field := range strings.Fields(a.Value) {
				command = append(command, Word{Value: field, Source: field, HasExpansion: a.HasExpansion})
			}
		}
		s.judgeXargs(command)
		return
	}
	command := joinWords(args[:end], wordValue)
	if !strings.Contains(command, "{") {
		command += " {}"
	}
	for _, a := range args[end+1:] {
		s.judgeShellCode(fillFound([]Word{{Value: command, HasExpansion: a.HasExpansion}}, a.Value))
	}
}

// holdsShellCode reports whether a program runs the value of a variable in a shell.
func holdsShellCode(variable string) bool {
	switch variable {
	case "EDITOR", "VISUAL", "PAGER", "MANPAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_PAGER", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_EXTERNAL_DIFF",
		"GIT_ASKPASS", "SSH_ASKPASS", "LESSOPEN", "BROWSER", "PROMPT_COMMAND":
		return true
	default:
		return false
	}
}

// judgeTool judges the value of a variable or of a setting of git that names a
// tool: a shell runs it.
func (s *evalState) judgeTool(code string) {
	s.judgeShellCode([]Word{{Value: strings.TrimPrefix(code, "!")}})
}
