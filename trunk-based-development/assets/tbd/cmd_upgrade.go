package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runUpgrade(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	lockPath := fs.String("lock", "", "the tbd.lock of the release that this tbd belongs to")
	if err := fs.Parse(args); err != nil || !core.UpgradeArgs(*lockPath, fs.Args()) {
		fmt.Fprintln(stderr, "usage: tbd upgrade <version>（例: 0.1.0）\n       tbd upgrade --lock <tbd.lock>（この tbd と同じリリースの tbd.lock）")
		return core.ExitConfigError
	}
	root, rootErr := currentRepoRoot()
	program, programErr := os.Executable()
	if err := errors.Join(rootErr, programErr); err != nil {
		fmt.Fprintf(stderr, "tbd upgrade: %v\n", err)
		return core.ExitConfigError
	}
	u := upgrader{
		goos: runtime.GOOS, goarch: runtime.GOARCH, program: program, stdout: stdout, stderr: stderr,
		download: downloadRelease, templatesOf: templatesOfRelease, run: runReleaseBinary,
	}
	if *lockPath == "" {
		return u.toRelease(root, fs.Arg(0))
	}
	return u.toThisRelease(root, *lockPath)
}

// upgrader moves a repository from one release of tbd to another. It never commits, pushes, or changes a GitHub setting.
type upgrader struct {
	goos, goarch string
	// program is the file of this tbd.
	program        string
	stdout, stderr io.Writer
	// download puts the named assets of a release into dir.
	download func(release core.Release, dir string, assets []string) error
	// templatesOf has the release binary bin write its parts into the empty folder dir.
	templatesOf func(bin, dir string, s core.InitSettings) (map[string]core.TreeFile, error)
	// run runs a release binary in dir.
	run func(bin, dir string, args ...string) (cmdResult, error)
}

// errMayHaveWritten also covers what a person changed in the meantime, so it does not tell anybody to undo everything.
var errMayHaveWritten = errors.New("ファイルを書きかけたかもしれない。git status を見て、tbd の書いた変更だけを git restore と git clean で戻す")

// toRelease gets the wanted release and has its tbd upgrade the repository at root: the parts and the checks of a release
// are its own, and this tbd may be older.
func (u upgrader) toRelease(root, wanted string) int {
	res, err := u.runNewer(root, wanted)
	fmt.Fprintf(u.stdout, "%s", res.stdout)
	fmt.Fprintf(u.stderr, "%s", res.stderr)
	if err == nil {
		return res.exitCode
	}
	fmt.Fprintf(u.stderr, "tbd upgrade: %v\n", err)
	if errors.Is(err, errMayHaveWritten) {
		return core.ExitViolation
	}
	return core.ExitConfigError
}

func (u upgrader) runNewer(root, wanted string) (cmdResult, error) {
	target, err := readUpgradeTarget(root)
	if err != nil {
		return cmdResult{}, err
	}
	current, err := core.LockInUse(target.files)
	if err != nil {
		return cmdResult{}, err
	}
	dir, err := os.MkdirTemp("", "tbd-upgrade")
	if err != nil {
		return cmdResult{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	asked := current
	asked.Version = wanted
	name := core.ReleaseBinaryName(u.goos, u.goarch)
	if err := u.download(asked, dir, []string{"tbd.lock", name}); err != nil {
		return cmdResult{}, err
	}
	lockPath, bin := filepath.Join(dir, "tbd.lock"), filepath.Join(dir, name)
	text, err := os.ReadFile(lockPath) //nolint:gosec // G304: in a folder that tbd made
	if err != nil {
		return cmdResult{}, err
	}
	next, err := core.ParseLockOfAnyRelease(string(text))
	if err != nil {
		return cmdResult{}, err
	}
	if err := errors.Join(core.CheckNextLock(current, next, wanted), u.checkBinary(next, bin)); err != nil {
		return cmdResult{}, err
	}
	if err := os.Chmod(bin, 0o755); err != nil { //nolint:gosec // G302: the release binary has to run
		return cmdResult{}, err
	}
	res, err := u.run(bin, root, "upgrade", "--lock", lockPath)
	if res.exitCode >= 0 {
		return res, nil
	}
	// It did not start, or something stopped it. The checkout was clean before, so it says whether files may be written.
	if _, changed := managedTree(root); changed != nil {
		return res, fmt.Errorf("tbd %s が途中で止まった（%w）。%w", wanted, err, errMayHaveWritten)
	}
	return res, fmt.Errorf("tbd %s を動かせない: %w", wanted, err)
}

// toThisRelease moves the repository at root to the release of this tbd, whose lock is the file at lockPath.
func (u upgrader) toThisRelease(root, lockPath string) int {
	plan, err := u.plan(root, lockPath)
	if err != nil {
		fmt.Fprintf(u.stderr, "tbd upgrade: %v\n", err)
		return core.ExitConfigError
	}
	outcome, err := u.apply(root, plan)
	if err != nil {
		fmt.Fprintf(u.stderr, "tbd upgrade: 書き込みを始めた後で止まった。git restore と git clean で戻せる: %v\n", err)
		return core.ExitViolation
	}
	fmt.Fprintln(u.stdout, "\n残りの作業:")
	for i, step := range core.UpgradeStepsLeft(outcome) {
		fmt.Fprintf(u.stdout, "  %d. %s\n", i+1, step)
	}
	if outcome.Open() {
		return core.ExitViolation
	}
	return core.ExitOK
}

// upgradePlan is what an upgrade knows before it writes the first file.
type upgradePlan struct {
	current, next core.Release
	settings      core.InitSettings
	ours          map[string]core.TreeFile
	changes       []core.UpgradeChange
}

func (u upgrader) plan(root, lockPath string) (upgradePlan, error) {
	var none upgradePlan
	lockText, err := os.ReadFile(lockPath) //nolint:gosec // G304: explicit CLI flag path
	if err != nil {
		return none, err
	}
	lock, err := core.ParseLock(string(lockText))
	if err != nil {
		return none, err
	}
	next := lock.Release
	if err := u.checkBinary(next, u.program); err != nil {
		return none, fmt.Errorf("動いている tbd が、渡された lock のものではない: %w", err)
	}
	target, err := readUpgradeTarget(root)
	if err != nil {
		return none, err
	}
	ours := target.files
	current, err := core.LockInUse(ours)
	if err != nil {
		return none, err
	}
	if err := core.CheckNextLock(current, next, version); err != nil {
		return none, err
	}
	settings, err := core.ReadInitSettings(ours)
	if err != nil {
		return none, err
	}
	work, err := os.MkdirTemp("", "tbd-upgrade")
	if err != nil {
		return none, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	theirs, err := ownTemplates(filepath.Join(work, "new"), settings)
	if err != nil {
		return none, err
	}
	base := theirs
	if next != current {
		if base, err = u.templatesInUse(filepath.Join(work, "old"), current, settings); err != nil {
			return none, err
		}
	}
	changes := core.PlanUpgrade(base, ours, theirs, lockText, lock.External)
	if err := settleUpgrade(root, ours, changes); err != nil {
		return none, err
	}
	if now, err := managedTree(root); err != nil || !slices.Equal(now, target.tree) {
		return none, errors.Join(errors.New("調べている間に、リポジトリが変わった。もう一度動かす"), err)
	}
	return upgradePlan{current: current, next: next, settings: settings, ours: ours, changes: changes}, nil
}

func (u upgrader) apply(root string, p upgradePlan) (core.UpgradeOutcome, error) {
	fmt.Fprintf(u.stdout, "%s: tbd %s → %s\n", root, p.current.Version, p.next.Version)
	if err := writeUpgrade(root, p.changes); err != nil {
		return core.UpgradeOutcome{}, err
	}
	if err := u.report(root, p.changes); err != nil {
		return core.UpgradeOutcome{}, err
	}
	outcome := core.UpgradeOutcome{
		Mode: p.settings.Mode, Changed: core.UpgradeChanges(p.changes),
		Conflicts: core.UpgradeConflicts(p.changes), NeedChmod: core.UpgradeNeedsChmod(p.changes, p.ours, u.goos),
	}
	if !outcome.Open() {
		fmt.Fprintln(u.stdout)
		outcome.Drift = reportDrift(root, p.settings.RunsOn, p.settings.LightRunsOn, u.stdout, u.stderr) != core.ExitOK
	}
	return outcome, nil
}

// templatesInUse gets the release that the repository runs, and has it write the parts that the repository started from.
func (u upgrader) templatesInUse(dir string, current core.Release, s core.InitSettings) (map[string]core.TreeFile, error) {
	assets, empty := filepath.Join(dir, "assets"), filepath.Join(dir, "parts")
	if err := errors.Join(os.MkdirAll(assets, 0o750), os.MkdirAll(empty, 0o750)); err != nil {
		return nil, err
	}
	name := core.ReleaseBinaryName(u.goos, u.goarch)
	if err := u.download(current, assets, []string{name}); err != nil {
		return nil, err
	}
	bin := filepath.Join(assets, name)
	if err := u.checkBinary(current, bin); err != nil {
		return nil, err
	}
	return u.templatesOf(bin, empty, s)
}

func (u upgrader) checkBinary(release core.Release, path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // G304: this program, or a release that tbd has downloaded
	if err != nil {
		return err
	}
	return core.CheckReleaseBinary(release, u.goos, u.goarch, core.SHA256Hex(data))
}

// report names every change, and shows how a workflow or a conflicting file differs from the new template: `tbd drift`
// passes a workflow that differs, so a stale one would go unnoticed.
func (u upgrader) report(root string, changes []core.UpgradeChange) error {
	for _, line := range core.FormatUpgradeChanges(changes) {
		fmt.Fprintln(u.stdout, line)
	}
	for _, c := range core.UpgradeChangesToShow(changes) {
		diff, err := diffFromTemplate(root, c.Path, c.New.Data)
		if err != nil {
			return err
		}
		if len(diff) > 0 {
			fmt.Fprintf(u.stdout, "\n雛形との差（このリポジトリの独自の部分だけなら正しい）:\n%s", diff)
		}
	}
	return nil
}
