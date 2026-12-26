package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const (
	gitLookupTimeout = 5 * time.Second
	maxRailFiles     = 500
)

type hookPayload struct {
	ToolName  string          `json:"tool_name"`
	CWD       string          `json:"cwd"`
	ToolInput json.RawMessage `json:"tool_input"`
}

type toolInputFields struct {
	Command      string `json:"command"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
}

type askEnvelope struct {
	HookSpecificOutput askOutput `json:"hookSpecificOutput"`
}

type askOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason"`
}

// runGuardTool gives git lookupLimit to answer all that the guard asks about branches.
func runGuardTool(stdin io.Reader, stdout, stderr io.Writer, lookupLimit time.Duration) int {
	raw, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		fmt.Fprintln(stderr, "TBD ガード: 標準入力を読めない")
		return core.ExitConfigError
	}
	var payload hookPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		fmt.Fprintln(stderr, "TBD ガード: 入力 JSON を読めない")
		return core.ExitConfigError
	}
	var fields toolInputFields
	if len(payload.ToolInput) > 0 {
		_ = json.Unmarshal(payload.ToolInput, &fields)
	}
	in := core.GuardInput{
		GOOS:     runtime.GOOS,
		ToolName: payload.ToolName,
		RawInput: string(raw),
		Command:  fields.Command,
		CWD:      filepath.ToSlash(payload.CWD),
		FilePath: filepath.ToSlash(core.FirstNonEmpty(fields.FilePath, fields.NotebookPath)),
	}
	if payload.ToolName == "Bash" {
		in.Script = core.ParseBashScript(fields.Command)
	}
	lookups := core.ResolveGuardLookups(in)
	in.DotGitDirs = probeDirs(lookups.Dirs, "/.git")
	in.Directories = probeDirs(lookups.Dirs, "/")
	known := core.ResolveKnownLookups(in, lookups)
	in.RemoteBranches, in.UncheckedBranches = probeRemoteBranches(known.RemoteBranches, lookupLimit)
	in.RailFiles = probeRailFiles(known.Repositories)
	return writeGuardDecision(core.DecideGuard(in), stdout, stderr)
}

func writeGuardDecision(d core.GuardDecision, stdout, stderr io.Writer) int {
	msg := "TBD ガード: " + d.Reason
	if d.Checkpoint != "" {
		msg = "TBD-HUMAN-CHECK " + d.Checkpoint + " " + msg
	}
	switch d.Kind {
	case core.DecisionAllow:
		return core.ExitOK
	case core.DecisionBlock:
		fmt.Fprintln(stderr, msg)
		return core.ExitConfigError
	case core.DecisionAsk:
		env := askEnvelope{
			HookSpecificOutput: askOutput{
				HookEventName:            "PreToolUse",
				PermissionDecision:       "ask",
				PermissionDecisionReason: msg,
			},
		}
		data, err := json.Marshal(env)
		if err != nil {
			fmt.Fprintln(stderr, "TBD ガード: 応答 JSON を作れない")
			return core.ExitConfigError
		}
		fmt.Fprintln(stdout, string(data))
		return core.ExitOK
	default:
		fmt.Fprintln(stderr, "TBD ガード: 不明な判定結果")
		return core.ExitConfigError
	}
}

// probeDirs returns the directories where a path with the suffix exists. The
// suffix "/" finds the directories themselves, and no files.
func probeDirs(dirs []string, suffix string) map[string]bool {
	out := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if _, err := os.Stat(strings.TrimSuffix(diskPath(dir), string(filepath.Separator)) + filepath.FromSlash(suffix)); err == nil {
			out[dir] = true
		}
	}
	return out
}

// probeRailFiles returns the files and directories of the guard rails in each
// repository, up to a limit. Directories end in a slash.
func probeRailFiles(repositories []string) map[string][]string {
	out := make(map[string][]string, len(repositories))
	for _, repository := range repositories {
		root := diskPath(repository)
		for _, dir := range core.GuardRailDirs() {
			_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(file string, entry fs.DirEntry, err error) error {
				if err != nil {
					return fs.SkipDir
				}
				if len(out[repository]) == maxRailFiles {
					return fs.SkipAll
				}
				name := strings.TrimPrefix(filepath.ToSlash(file), strings.TrimSuffix(filepath.ToSlash(root), "/")+"/")
				if entry.IsDir() {
					name += "/"
				}
				if core.HoldsOtherWork(name) {
					return fs.SkipDir
				}
				out[repository] = append(out[repository], name)
				return nil
			})
		}
	}
	return out
}

func diskPath(dir string) string {
	home, _ := os.UserHomeDir()
	return filepath.FromSlash(core.DiskPath(runtime.GOOS, dir, filepath.ToSlash(home), filepath.ToSlash(os.TempDir())))
}

// probeRemoteBranches asks git which of the names only a remote has as a branch. A name is unchecked when git gives no answer.
func probeRemoteBranches(keys []core.RemoteBranchKey, limit time.Duration) (refs map[core.RemoteBranchKey]string, unchecked map[core.RemoteBranchKey]bool) {
	refs, unchecked = make(map[core.RemoteBranchKey]string, len(keys)), make(map[core.RemoteBranchKey]bool, len(keys))
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	env := withoutGitEnv(os.Environ())
	for _, key := range keys {
		ref, err := lookupRemoteOnlyBranch(ctx, diskPath(key.Dir), key.Name, env)
		refs[key], unchecked[key] = ref, err != nil
	}
	return refs, unchecked
}
