package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func newUpgradeTarget(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := initTestRepo(t)
	runGitOut(t, repo, "config", "core.autocrlf", "false")
	for name, text := range files {
		mode := os.FileMode(0o644)
		if core.Executable(name) {
			mode = 0o755
		}
		writeFile(t, filepath.Join(repo, filepath.FromSlash(name)), text, mode)
	}
	runGitOut(t, repo, "add", "-A")
	runGitOut(t, repo, "commit", "-q", "-m", "fixture")
	return repo
}

func TestReadUpgradeTargetReadsWhatHeadHas(t *testing.T) {
	t.Parallel()
	repo := newUpgradeTarget(t, map[string]string{core.LockPath: "one\ntwo\n", ".github/workflows/a.yaml": "a\n", "app.txt": "app\n", ".tbd/dev/tbd": "x"})
	runGitOut(t, repo, "config", "core.autocrlf", "true")
	if err := os.Remove(filepath.Join(repo, ".tbd", "tbd.lock")); err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "checkout", "--", ".")
	target, err := readUpgradeTarget(repo)
	if err != nil {
		t.Fatal(err)
	}
	if files := target.files; len(files) != 2 || string(files[core.LockPath].Data) != "one\ntwo\n" || files[core.LockPath].Mode != "100644" {
		t.Errorf("readUpgradeTarget = %v", files)
	}
}

func TestReadUpgradeTargetRefusesUncommittedWork(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(repo string){
		"an edited file": func(repo string) { writeFile(t, filepath.Join(repo, "app.txt"), "edited\n", 0o644) },
		"an unknown file that the configuration hides": func(repo string) {
			runGitOut(t, repo, "config", "status.showUntrackedFiles", "no")
			writeFile(t, filepath.Join(repo, "new.txt"), "x\n", 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newUpgradeTarget(t, map[string]string{core.LockPath: "x\n", "app.txt": "app\n"})
			change(repo)
			if _, err := readUpgradeTarget(repo); err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestWriteUpgradeKeepsWhatNeedsAPerson(t *testing.T) {
	t.Parallel()
	const text = "first\n1\n2\n3\n4\nlast\n"
	file := func(from, to string) core.TreeFile {
		return core.TreeFile{Data: []byte(strings.Replace(text, from, to, 1)), Mode: "100644"}
	}
	root := t.TempDir()
	ours := map[string]core.TreeFile{"both": file("last", "mine"), "clash": file("first", "mine"), "gone": file("", ""), ".githooks/old": file("", "")}
	for name, f := range ours {
		writeFile(t, filepath.Join(root, filepath.FromSlash(name)), string(f.Data), 0o644)
	}
	writeFile(t, filepath.Join(root, "unknown"), "precious\n", 0o644)
	changes := []core.UpgradeChange{
		{Path: "both", Action: core.UpgradeMerge, Base: file("", ""), Ours: ours["both"], New: file("first", "new")},
		{Path: "clash", Action: core.UpgradeMerge, Base: file("", ""), Ours: ours["clash"], New: file("first", "new")},
		{Path: "unknown", Action: core.UpgradeWrite, New: file("", "")},
		{Path: ".githooks/new", Action: core.UpgradeWrite, New: file("first", "new")},
		{Path: ".githooks/old", Action: core.UpgradeWrite, New: file("first", "new")},
		{Path: "gone", Action: core.UpgradeDelete},
		{Path: "kept", Action: core.UpgradeKeep},
	}
	if err := settleUpgrade(root, ours, changes); err != nil {
		t.Fatal(err)
	}
	if err := writeUpgrade(root, changes); err != nil {
		t.Fatal(err)
	}
	if got := core.UpgradeConflicts(changes); !slices.Equal(got, []string{"clash", "unknown"}) {
		t.Errorf("conflicts: %v", got)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got, want := read("both"), "new\n1\n2\n3\n4\nmine\n"; got != want {
		t.Errorf("both sides' changes = %q, want %q", got, want)
	}
	if got := read("clash"); !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "mine\n") || !strings.Contains(got, "new\n") {
		t.Errorf("no conflict markers:\n%s", got)
	}
	if read("unknown") != "precious\n" || !strings.HasPrefix(read(".githooks/new"), "new\n") || !strings.HasPrefix(read(".githooks/old"), "new\n") {
		t.Error("a file that git does not know changed, or a new template is not there")
	}
	for _, name := range []string{"gone", "kept"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is there: %v", name, err)
		}
	}
	if info, err := os.Stat(filepath.Join(root, ".githooks", "new")); err != nil || info.Mode().Perm()&0o111 == 0 && os.PathSeparator == '/' {
		t.Errorf("the new hook is not executable: %v", err)
	}
}
