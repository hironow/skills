package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const (
	queueWorkflow = core.WorkflowsDir + "tbd-queue.yaml"
	guardWorkflow = core.WorkflowsDir + "tbd-guard.yaml"
	shimPath      = ".tbd/bin/tbd"
)

func upgradeRelease(version string) core.Release {
	digest := func(platform string) string { return core.SHA256Hex([]byte(platform + " " + version)) }
	return core.Release{
		Version: version, ReleaseRepo: "o/r", TagPrefix: "tbd/v",
		SHA256LinuxAMD64: digest("linux/amd64"), SHA256LinuxARM64: digest("linux/arm64"),
		SHA256DarwinARM64: digest("darwin/arm64"), SHA256WindowsAMD64: digest("windows/amd64"),
	}
}

func lockText(release core.Release) string {
	return core.FormatLock(core.Lock{Release: release, External: core.ReleaseExternal()})
}

// oldPins is what release 1.0.0 pins.
var oldPins = core.External{CheckoutSHA: strings.Repeat("d", 40), CheckoutVersion: "v6.0.0"}

const ownCheckout = "      - uses: actions/checkout@"

// upgradeWorld is a repository that runs release 1.0.0. The next release is the tbd under test, whose version is "dev".
type upgradeWorld struct {
	t        *testing.T
	repo     string
	old      map[string]core.TreeFile
	lockPath string
	binary   string
	during   func()
	u        upgrader
	out      bytes.Buffer
}

func newUpgradeWorld(t *testing.T) *upgradeWorld {
	t.Helper()
	next, err := ownTemplates(t.TempDir(), upgradeSettings)
	if err != nil {
		t.Fatal(err)
	}
	w := &upgradeWorld{t: t, old: maps.Clone(next), binary: "linux/amd64 1.0.0"}
	edit := func(name, from, to string) {
		text := string(w.old[name].Data)
		if !strings.Contains(text, from) {
			t.Fatalf("%s has no %q", name, from)
		}
		w.old[name] = core.TreeFile{Data: []byte(strings.Replace(text, from, to, 1)), Mode: w.old[name].Mode}
	}
	edit(guardWorkflow, "\njobs:\n", "\n# an old line\njobs:\n")
	edit(queueWorkflow, "\njobs:\n", "\n# an old line\njobs:\n")
	edit(shimPath, "\n", "\n# the old shim\n")
	for name, f := range w.old {
		w.old[name] = core.TreeFile{Data: core.AlignCheckout(f.Data, oldPins), Mode: f.Mode}
	}
	w.old[".tbd/dropped"] = core.TreeFile{Data: []byte("x\n"), Mode: "100644"}
	delete(w.old, ".githooks/commit-msg")

	files := map[string]string{core.LockPath: lockText(upgradeRelease("1.0.0")), "app.txt": "app\n"}
	for name, f := range w.old {
		files[name] = string(f.Data)
	}
	files[queueWorkflow] += "  own:\n    steps:\n" + ownCheckout + oldPins.CheckoutSHA + " # v6.0.0\n# my own line\n"
	w.repo = newUpgradeTarget(t, files)

	w.lockPath = filepath.Join(t.TempDir(), "tbd.lock")
	writeFile(t, w.lockPath, lockText(upgradeRelease(version)), 0o644)
	program := filepath.Join(t.TempDir(), "tbd")
	writeFile(t, program, "linux/amd64 "+version, 0o644)
	w.u = upgrader{
		goos: "linux", goarch: "amd64", program: program, stdout: &w.out, stderr: &w.out,
		download: func(lock core.Release, dir string, assets []string) error {
			if lock != upgradeRelease("1.0.0") || !slices.Equal(assets, []string{"tbd-linux-amd64"}) {
				return errors.New("no release " + lock.Version + " with " + strings.Join(assets, " "))
			}
			if w.during != nil {
				w.during()
			}
			writeFile(t, filepath.Join(dir, "tbd-linux-amd64"), w.binary, 0o644)
			return nil
		},
		templatesOf: func(bin, _ string, s core.InitSettings) (map[string]core.TreeFile, error) {
			if data, err := os.ReadFile(bin); err != nil || string(data) != "linux/amd64 1.0.0" || s != upgradeSettings {
				w.t.Errorf("ran %q with %+v, %v", data, s, err)
			}
			return w.old, nil
		},
	}
	return w
}

func (w *upgradeWorld) commit() {
	w.t.Helper()
	runGitOut(w.t, w.repo, "add", "-A")
	runGitOut(w.t, w.repo, "commit", "-q", "--allow-empty", "-m", "fixture")
}

func (w *upgradeWorld) write(name, text string) {
	w.t.Helper()
	writeFile(w.t, filepath.Join(w.repo, filepath.FromSlash(name)), text, 0o644)
}

func (w *upgradeWorld) read(name string) string {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.repo, filepath.FromSlash(name)))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(data)
}

func (w *upgradeWorld) upgrade() int {
	w.t.Helper()
	w.out.Reset()
	return w.u.toThisRelease(w.repo, w.lockPath)
}

func (w *upgradeWorld) wants(code, got int, texts ...string) {
	w.t.Helper()
	if got != code {
		w.t.Errorf("exit %d, want %d", got, code)
	}
	for _, text := range texts {
		if !strings.Contains(w.out.String(), text) {
			w.t.Errorf("the output does not name %q", text)
		}
	}
	if w.t.Failed() {
		w.t.Logf("output:\n%s", w.out.String())
	}
}

func TestUpgradeChangesLockAndPartsTogether(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	head := headOf(t, w.repo)
	w.wants(core.ExitOK, w.upgrade(), "1.0.0 → dev", "+# my own line", "合わせ込み 1 件", "1 つの commit", "tbd land")
	if w.read(core.LockPath) != lockText(upgradeRelease(version)) || strings.Contains(w.read(guardWorkflow)+w.read(shimPath), "old") {
		t.Error("the lock and the parts are not those of the new release")
	}
	if got := w.read(queueWorkflow); strings.Contains(got, "# an old line") || !strings.HasSuffix(got, "# my own line\n") {
		t.Errorf("the repository's own line and the new release's change:\n%s", got)
	}
	if status := runGitOut(t, w.repo, "status", "--porcelain", "--", ".tbd/dropped", ".githooks", "app.txt"); status != "D .tbd/dropped\n?? .githooks/commit-msg" {
		t.Errorf("status:\n%s", status)
	}
	if headOf(t, w.repo) != head || runGitOut(t, w.repo, "diff", "--cached", "--name-only") != "" {
		t.Error("tbd committed or staged something")
	}
}

func TestUpgradeMovesEveryCheckout(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	audit := core.WorkflowsDir + "tbd-audit.yaml"
	ahead := strings.Repeat("e", 40)
	w.write(audit, strings.ReplaceAll(w.read(audit), oldPins.CheckoutSHA+" # v6.0.0", ahead+" # v8.0.0")+"# my own audit\n")
	w.write(core.WorkflowsDir+"own.yaml", "steps:\n"+ownCheckout+ahead+"\n")
	w.commit()
	pins := core.ReleaseExternal()
	now := " → " + pins.CheckoutSHA + " # " + pins.CheckoutVersion + "\n"
	w.wants(core.ExitOK, w.upgrade(), "actions/checkout を lock の版にした: "+audit,
		"  actions/checkout: "+oldPins.CheckoutSHA+" # v6.0.0"+now, "  actions/checkout: "+ahead+" # v8.0.0"+now)
	entries, err := os.ReadDir(filepath.Join(w.repo, ".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		text := w.read(core.WorkflowsDir + e.Name())
		if own := e.Name() == "own.yaml"; own != strings.Contains(text, ahead) || !own && strings.Contains(text, oldPins.CheckoutSHA) {
			t.Errorf("%s:\n%s", e.Name(), text)
		}
	}
	if got := w.read(queueWorkflow); !strings.Contains(got, "  own:\n    steps:\n"+ownCheckout+pins.CheckoutSHA+" # "+pins.CheckoutVersion+"\n") {
		t.Errorf("the repository's own job:\n%s", got)
	}
	if !strings.HasSuffix(w.read(audit), "# my own audit\n") {
		t.Error("the repository's own line is gone")
	}
}

func TestUpgradeLeavesConflictsToAPerson(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	w.write(guardWorkflow, strings.Replace(w.read(guardWorkflow), "# an old line", "# mine", 1))
	w.commit()
	w.wants(core.ExitViolation, w.upgrade(), "競合を解く: "+guardWorkflow, "bash .tbd/bin/tbd drift")
	if !strings.Contains(w.read(guardWorkflow), "<<<<<<<") || w.read(core.LockPath) != lockText(upgradeRelease(version)) {
		t.Error("the conflict is not marked, or the rest was not upgraded")
	}
	if strings.Contains(w.out.String(), "TBD-DRIFT") {
		t.Error("drift judged files with conflict markers")
	}
}

func TestUpgradeReportsDrift(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	w.write(".tbd/bin/unknown", "x\n")
	w.commit()
	w.wants(core.ExitViolation, w.upgrade(), "TBD-DRIFT", ".tbd/bin/unknown", "tbd drift が挙げた問題を直し")
}

func TestUpgradeOnWindowsNamesTheExecutableBit(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	w.u.goos = "windows"
	writeFile(t, w.u.program, "windows/amd64 "+version, 0o644)
	w.binary = "windows/amd64 1.0.0"
	download := w.u.download
	w.u.download = func(lock core.Release, dir string, _ []string) error {
		if err := download(lock, dir, []string{"tbd-linux-amd64"}); err != nil {
			return err
		}
		return os.Rename(filepath.Join(dir, "tbd-linux-amd64"), filepath.Join(dir, "tbd-windows-amd64.exe"))
	}
	w.u.templatesOf = func(string, string, core.InitSettings) (map[string]core.TreeFile, error) { return w.old, nil }
	w.wants(core.ExitOK, w.upgrade(), "git add --chmod=+x .githooks/commit-msg")
}

func TestUpgradeToTheReleaseInUse(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	w.wants(core.ExitOK, w.upgrade())
	w.write(".tbd/config", "v1\n")
	w.commit()
	w.u.download = func(core.Release, string, []string) error { return errors.New("nothing has to be downloaded") }
	w.wants(core.ExitOK, w.upgrade(), "1 つの commit")
	if status := runGitOut(t, w.repo, "status", "--porcelain"); status != "D .tbd/config" {
		t.Errorf("only what v1 left may change:\n%s", status)
	}
}

func TestUpgradeStopsBeforeItWrites(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(w *upgradeWorld){
		"a lock that is not there":    func(w *upgradeWorld) { w.lockPath += ".none" },
		"the lock of another version": func(w *upgradeWorld) { writeFile(t, w.lockPath, lockText(upgradeRelease("2.0.0")), 0o644) },
		"the lock of another publisher": func(w *upgradeWorld) {
			fork := upgradeRelease(version)
			fork.ReleaseRepo = "o/fork"
			writeFile(t, w.lockPath, lockText(fork), 0o644)
		},
		"another program than the lock pins":  func(w *upgradeWorld) { writeFile(t, w.u.program, "other", 0o644) },
		"another old binary than the lock's":  func(w *upgradeWorld) { w.binary = "other" },
		"a repository without a lock":         func(w *upgradeWorld) { runGitOut(t, w.repo, "rm", "-q", core.LockPath); w.commit() },
		"an edit while the release is loaded": func(w *upgradeWorld) { w.during = func() { w.write("app.txt", "edited\n") } },
		"a commit while the release is loaded": func(w *upgradeWorld) {
			w.during = func() { w.write(guardWorkflow, "edited\n"); w.commit() }
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newUpgradeWorld(t)
			prepare(w)
			w.wants(core.ExitConfigError, w.upgrade())
			if status := runGitOut(t, w.repo, "status", "--porcelain"); status != "" && status != "M app.txt" {
				t.Errorf("changed:\n%s", status)
			}
		})
	}
}

// git status is silent about a file that skip-worktree hides, so tbd first meets the folder when it writes.
func TestUpgradeThatStopsHalfWayIsNotUnchanged(t *testing.T) {
	t.Parallel()
	w := newUpgradeWorld(t)
	runGitOut(t, w.repo, "update-index", "--skip-worktree", shimPath)
	shim := filepath.Join(w.repo, filepath.FromSlash(shimPath))
	if err := errors.Join(os.Remove(shim), os.Mkdir(shim, 0o755)); err != nil {
		t.Fatal(err)
	}
	w.wants(core.ExitViolation, w.upgrade(), filepath.FromSlash(shimPath), "git restore")
	if status := runGitOut(t, w.repo, "status", "--porcelain"); status == "" {
		t.Error("the fixture must stop after the first write")
	}
}

// nextRelease lets the world download release 2.0.0, whose lock has a key that this tbd does not know.
func (w *upgradeWorld) nextRelease(next core.Release, binary string, code int) {
	w.u.download = func(asked core.Release, dir string, assets []string) error {
		if asked.Version != "2.0.0" || asked.ReleaseRepo != "o/r" || asked.TagPrefix != "tbd/v" || !slices.Equal(assets, []string{"tbd.lock", "tbd-linux-amd64"}) {
			return errors.New("no release " + asked.Version + " with " + strings.Join(assets, " "))
		}
		writeFile(w.t, filepath.Join(dir, "tbd.lock"), lockText(next)+"later=1\n", 0o644)
		writeFile(w.t, filepath.Join(dir, "tbd-linux-amd64"), binary, 0o644)
		return nil
	}
	w.u.run = func(bin, dir string, args ...string) (cmdResult, error) {
		data, err := os.ReadFile(bin)
		info, statErr := os.Stat(bin)
		if err := errors.Join(err, statErr); err != nil || string(data) != "linux/amd64 2.0.0" || info.Mode().Perm()&0o100 == 0 && os.PathSeparator == '/' {
			w.t.Errorf("ran %q, %v", data, err)
		}
		if len(args) != 3 || args[0] != "upgrade" || args[1] != "--lock" || dir != w.repo {
			w.t.Fatalf("ran it in %s with %q", dir, args)
		}
		if text, err := os.ReadFile(args[2]); err != nil || !strings.HasSuffix(string(text), "later=1\n") {
			w.t.Errorf("handed over the lock %q, %v", text, err)
		}
		return cmdResult{stdout: []byte("the new tbd says\n"), stderr: []byte("and warns\n"), exitCode: code}, errors.New("exit status")
	}
}

func TestUpgradeToAVersionRunsItsOwnTBD(t *testing.T) {
	t.Parallel()
	for _, code := range []int{core.ExitOK, core.ExitViolation, core.ExitConfigError} {
		w := newUpgradeWorld(t)
		w.nextRelease(upgradeRelease("2.0.0"), "linux/amd64 2.0.0", code)
		w.wants(code, w.u.toRelease(w.repo, "2.0.0"), "the new tbd says", "and warns")
	}
}

// Somebody can stop the new release at any moment, and only the checkout says how far it came.
func TestUpgradeToAVersionThatStopsHalfWayIsNotUnchanged(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(w *upgradeWorld){
		"it changed a file":        func(w *upgradeWorld) { w.write(shimPath, "half") },
		"it added a file":          func(w *upgradeWorld) { w.write(".tbd/later", "half") },
		"the checkout is unusable": func(w *upgradeWorld) { w.write(".git/HEAD", "half") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newUpgradeWorld(t)
			w.nextRelease(upgradeRelease("2.0.0"), "linux/amd64 2.0.0", 0)
			w.u.run = func(string, string, ...string) (cmdResult, error) {
				write(w)
				return cmdResult{stdout: []byte("the new tbd says\n"), exitCode: -1}, context.DeadlineExceeded
			}
			w.wants(core.ExitViolation, w.u.toRelease(w.repo, "2.0.0"), "the new tbd says", "git status", "git restore", context.DeadlineExceeded.Error())
		})
	}
}

func TestUpgradeToAVersionChecksWhatItRuns(t *testing.T) {
	t.Parallel()
	const program = "linux/amd64 2.0.0"
	for name, prepare := range map[string]func(w *upgradeWorld){
		"an unknown version": func(w *upgradeWorld) {
			w.u.download = func(core.Release, string, []string) error { return errors.New("none") }
		},
		"a lock of another version": func(w *upgradeWorld) {
			lock := upgradeRelease("2.0.0")
			lock.Version = "3.0.0"
			w.nextRelease(lock, program, 0)
		},
		"a binary that the lock does not pin": func(w *upgradeWorld) { w.nextRelease(upgradeRelease("2.0.0"), "other", 0) },
		"a new release that cannot run": func(w *upgradeWorld) {
			w.nextRelease(upgradeRelease("2.0.0"), program, 0)
			w.u.run = func(string, string, ...string) (cmdResult, error) {
				return cmdResult{exitCode: -1}, errors.New("no such file")
			}
		},
		"uncommitted work": func(w *upgradeWorld) {
			w.nextRelease(upgradeRelease("2.0.0"), program, 0)
			w.write("app.txt", "edited\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newUpgradeWorld(t)
			prepare(w)
			w.wants(core.ExitConfigError, w.u.toRelease(w.repo, "2.0.0"), "tbd upgrade: ")
		})
	}
}

func TestUpgradeArguments(t *testing.T) {
	withCWD(t, newUpgradeTarget(t, map[string]string{"app.txt": "app\n"}))
	for arg, want := range map[string]string{"v1.0.0": "usage: tbd upgrade", "1.0.0": core.LockPath + " がない", "--lock=missing.lock": "missing.lock"} {
		var out bytes.Buffer
		if code := runUpgrade([]string{arg}, &out, &out); code != core.ExitConfigError || !strings.Contains(out.String(), want) {
			t.Errorf("tbd upgrade %s = %d:\n%s", arg, code, out.String())
		}
	}
}

func TestLockOfARelease(t *testing.T) {
	t.Parallel()
	release := upgradeRelease(version)
	checksums := filepath.Join(t.TempDir(), "checksums.txt")
	writeFile(t, checksums, release.SHA256LinuxAMD64+"  tbd-linux-amd64\n"+release.SHA256LinuxARM64+"  tbd-linux-arm64\n"+
		release.SHA256DarwinARM64+"  tbd-darwin-arm64\n"+release.SHA256WindowsAMD64+"  tbd-windows-amd64.exe\n", 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"lock", "--release-repo", "o/r", checksums}, nil, &out, &errOut); code != core.ExitOK || out.String() != lockText(release) {
		t.Errorf("exit %d, %s\n%s", code, errOut.String(), out.String())
	}
	for name, args := range map[string][]string{
		"no checksums": {"lock", "--release-repo", "o/r"}, "no repository": {"lock", checksums},
		"a missing file": {"lock", "--release-repo", "o/r", checksums + ".none"},
	} {
		out.Reset()
		if code := run(args, nil, &out, &errOut); code != core.ExitConfigError || out.Len() != 0 {
			t.Errorf("%s: exit %d, %s", name, code, out.String())
		}
	}
}
