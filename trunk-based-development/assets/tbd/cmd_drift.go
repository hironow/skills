package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runDrift(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("drift", flag.ContinueOnError)
	fs.SetOutput(stderr)
	runsOnFlag := fs.String("runs-on", core.DefaultRunsOn, "expected runs-on in workflow templates")
	lightRunsOn := fs.String("light-runs-on", "", "expected runs-on of the jobs that only judge and push (default: --runs-on)")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: tbd drift [--runs-on <label>] [--light-runs-on <label>]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd drift: %v\n", err)
		return core.ExitConfigError
	}
	return reportDrift(root, *runsOnFlag, *lightRunsOn, stdout, stderr)
}

// reportDrift compares the repository at root with the parts of this release.
func reportDrift(root, runsOn, lightRunsOn string, stdout, stderr io.Writer) int {
	in := core.DriftInput{BinaryVersion: version, GOOS: runtime.GOOS}
	pins := core.ReleaseExternal()
	if lock, err := loadLock(root); err == nil {
		pins = lock.External
		in.LockValid = true
		in.LockVersion = lock.Version
	}
	cfg, cfgErr := loadConfig(root)
	if cfgErr != nil {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(configRelPath))); os.IsNotExist(statErr) {
			in.ConfigMissing = true
		} else {
			in.ConfigInvalid = true
		}
	} else {
		in.RepoFiles = cfg.RepoFiles
	}

	known := make(map[string]bool, len(managedTemplates))
	for _, mt := range managedTemplates {
		known[mt.dst] = true
		want, err := readTemplate(mt.src)
		if err != nil {
			fmt.Fprintf(stderr, "tbd drift: %v\n", err)
			return core.ExitConfigError
		}
		if strings.HasPrefix(mt.dst, ".github/workflows/") {
			want = core.RenderWorkflow(want, runsOn, lightRunsOn, pins)
		}
		p := filepath.Join(root, filepath.FromSlash(mt.dst))
		info, err := os.Stat(p)
		state := core.ManagedFileState{
			Path:     mt.dst,
			MustExec: mt.mustExec,
			AllowFit: mt.allowFit,
		}
		if err == nil && !info.IsDir() {
			state.Exists = true
			state.Executable = info.Mode().Perm()&0o111 != 0
			got, readErr := os.ReadFile(p) //nolint:gosec // G304: managed repo-relative path
			if readErr == nil {
				got = core.WithoutCheckoutCRLF(runtime.GOOS, got)
				state.Matches = bytes.Equal(got, want)
				state.OtherCheckout = core.UsesOtherCheckout(got, pins)
			}
		}
		in.Managed = append(in.Managed, state)
	}

	settingsTmpl, err := readTemplate("templates/claude/settings.json")
	if err != nil {
		fmt.Fprintf(stderr, "tbd drift: %v\n", err)
		return core.ExitConfigError
	}
	missing, fitted, err := inspectClaudeSettings(root, settingsTmpl)
	if err != nil {
		fmt.Fprintf(stderr, "tbd drift: %v\n", err)
		return core.ExitConfigError
	}
	in.SettingsMissing = missing
	in.SettingsFitted = fitted

	in.ExtraPaths = collectExtraManagedPaths(root, known)
	res := core.EvalDrift(in)
	for _, line := range core.FormatDriftLines(res.Items) {
		fmt.Fprintln(stdout, line)
	}
	if res.Problems == 0 {
		fmt.Fprintf(stdout, "✓ tbd %s と同じ部品で動いている。合わせ込み %d 件\n", version, res.Fits)
		return core.ExitOK
	}
	fmt.Fprintf(stdout, "✗ tbd %s と違う部品が %d 件ある（合わせ込み %d 件）\n", version, res.Problems, res.Fits)
	return core.ExitViolation
}

func collectExtraManagedPaths(root string, known map[string]bool) []string {
	var extras []string
	for _, dir := range []string{".tbd/bin", ".githooks"} {
		abs := filepath.Join(root, filepath.FromSlash(dir))
		_ = filepath.WalkDir(abs, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil //nolint:nilerr // skip missing or unreadable managed directories during drift scan
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil //nolint:nilerr // ignore paths that cannot be made relative to repo root
			}
			rel = filepath.ToSlash(rel)
			if !known[rel] {
				extras = append(extras, rel)
			}
			return nil
		})
	}
	wfDir := filepath.Join(root, ".github", "workflows")
	if entries, err := os.ReadDir(wfDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "tbd-") || !strings.HasSuffix(e.Name(), ".yaml") {
				continue
			}
			rel := ".github/workflows/" + e.Name()
			if !known[rel] {
				extras = append(extras, rel)
			}
		}
	}
	slices.Sort(extras)
	return extras
}
