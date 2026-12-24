//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestWriteUpgradeStaysInsideTheCheckout(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, ".tbd")); err != nil {
		t.Fatal(err)
	}
	changes := []core.UpgradeChange{{Path: ".tbd/flags", Action: core.UpgradeWrite, New: core.TreeFile{Data: []byte("x")}}}
	if err := settleUpgrade(root, nil, nil, changes); err != nil {
		t.Fatal(err)
	}
	if changes[0].Action != core.UpgradeConflict {
		t.Errorf("a link out of the checkout: %v", changes[0].Action)
	}
	changes[0].Action = core.UpgradeWrite
	if err := writeUpgrade(root, changes); err == nil {
		t.Error("writeUpgrade followed the link")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("written outside: %v", entries)
	}
}

func TestUpgradeShowsNothingFromOutsideTheCheckout(t *testing.T) {
	w := newUpgradeWorld(t)
	outside, link := filepath.Join(t.TempDir(), "private"), filepath.Join(w.repo, filepath.FromSlash(guardWorkflow))
	writeFile(t, outside, "a private line\n", 0o600)
	if err := errors.Join(os.Remove(link), os.Symlink(outside, link)); err != nil {
		t.Fatal(err)
	}
	w.commit()
	w.wants(core.ExitViolation, w.upgrade(), "競合を解く: "+guardWorkflow, "+"+outside)
	if strings.Contains(w.out.String(), "a private line") {
		t.Error("tbd printed a file that a link in the repository points to")
	}
}
