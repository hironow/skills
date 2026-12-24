package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// upgradeTarget is a checkout as HEAD has it, so that one with CRLF line ends compares equal.
type upgradeTarget struct {
	// tree lists the files that TBD may manage, with the digests that git gives them.
	tree  []core.GitBlob
	files map[string]core.TreeFile
}

// managedTree lists the files that TBD may manage. It refuses a checkout with uncommitted work: git could not undo an
// upgrade there.
func managedTree(root string) ([]core.GitBlob, error) {
	status, err := gitRun(defaultCmdTimeout, root, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return nil, gitFailure("status", status, err)
	}
	if len(status.stdout) > 0 {
		return nil, fmt.Errorf("先に、commit していない変更を片付ける:\n%s", status.stdout)
	}
	listing, err := gitRun(defaultCmdTimeout, root, "ls-tree", "-z", "--full-tree", "HEAD", "--",
		".tbd/", ".tbd/bin/", ".githooks/", ".github/workflows/", settingsRelPath)
	if err != nil {
		return nil, gitFailure("ls-tree", listing, err)
	}
	return core.ParseGitTreeZ(listing.stdout), nil
}

func readUpgradeTarget(root string) (upgradeTarget, error) {
	tree, err := managedTree(root)
	if err != nil {
		return upgradeTarget{}, err
	}
	var objects strings.Builder
	for _, blob := range tree {
		objects.WriteString(blob.Object + "\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	res, err := runExec(ctx, root, withoutGitEnv(os.Environ()), strings.NewReader(objects.String()), "git", "cat-file", "--batch")
	if err != nil {
		return upgradeTarget{}, gitFailure("cat-file --batch", res, err)
	}
	files, err := core.ParseGitBatch(res.stdout, tree)
	return upgradeTarget{tree: tree, files: files}, err
}

// settleUpgrade merges what both sides changed. What git cannot merge, and what would overwrite a file that git does not
// know, becomes a conflict.
func settleUpgrade(target string, ours map[string]core.TreeFile, changes []core.UpgradeChange) error {
	root, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for i := range changes {
		c := &changes[i]
		_, tracked := ours[c.Path]
		switch {
		case c.Action == core.UpgradeMerge:
			merged, clean, err := mergeTexts(c.Ours.Data, c.Base.Data, c.New.Data)
			if err != nil {
				return fmt.Errorf("%s: %w", c.Path, err)
			}
			c.Merged = merged
			if !clean {
				c.Action, c.Reason = core.UpgradeConflict, "同じところを、このリポジトリと新しい版の両方が変えている"
			}
		case c.Action == core.UpgradeWrite && !tracked:
			if _, err := root.Lstat(filepath.FromSlash(c.Path)); !errors.Is(err, fs.ErrNotExist) {
				c.Action, c.Reason = core.UpgradeConflict, "git が管理していないファイルがある"
			}
		}
	}
	return nil
}

func writeUpgrade(target string, changes []core.UpgradeChange) error {
	root, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	put := func(path string, data []byte) error {
		perm := os.FileMode(0o644)
		if core.Executable(path) {
			perm = 0o755
		}
		name := filepath.FromSlash(path)
		return errors.Join(root.MkdirAll(filepath.Dir(name), 0o755), root.WriteFile(name, data, perm))
	}
	for _, c := range changes {
		switch {
		case c.Merged != nil:
			err = put(c.Path, c.Merged)
		case c.Action == core.UpgradeWrite:
			err = put(c.Path, c.New.Data)
		case c.Action == core.UpgradeAlign:
			err = put(c.Path, c.Ours.Data)
		case c.Action == core.UpgradeDelete:
			err = root.Remove(filepath.FromSlash(c.Path))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// mergeTexts runs git's 3-way file merge; clean is false when the result holds conflict markers.
func mergeTexts(ours, base, theirs []byte) (merged []byte, clean bool, err error) {
	dir, err := os.MkdirTemp("", "tbd-upgrade-merge")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, data := range map[string][]byte{"ours": ours, "base": base, "theirs": theirs} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return nil, false, err
		}
	}
	res, err := gitRun(defaultCmdTimeout, dir, "merge-file", "-p", "-L", "このリポジトリ", "-L", "前の雛形", "-L", "新しい雛形", "ours", "base", "theirs")
	if res.exitCode > 0 && res.exitCode < 128 {
		return res.stdout, false, nil
	}
	if err != nil {
		return nil, false, gitFailure("merge-file", res, err)
	}
	return res.stdout, true, nil
}

// diffFromTemplate shows how a file of the target differs from its template. A link is shown as git stores it: what it
// points to may be private.
func diffFromTemplate(target, path string, template []byte) ([]byte, error) {
	root, err := os.OpenRoot(target)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	here, err := root.ReadFile(filepath.FromSlash(path))
	if link, linkErr := root.Readlink(filepath.FromSlash(path)); linkErr == nil {
		here, err = []byte(link), nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	here = bytes.ReplaceAll(here, []byte("\r\n"), []byte("\n"))
	scratch, err := os.MkdirTemp("", "tbd-upgrade-diff")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	for side, data := range map[string][]byte{"template": template, "here": here} {
		file := filepath.Join(scratch, side, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			return nil, err
		}
	}
	res, err := gitRun(defaultCmdTimeout, scratch, "diff", "--no-index", "--no-ext-diff", "--no-color", "--no-prefix", "template/"+path, "here/"+path)
	if err != nil && res.exitCode != 1 {
		return nil, gitFailure("diff "+path, res, err)
	}
	return res.stdout, nil
}
