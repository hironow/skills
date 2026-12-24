//go:build unix

package main

import (
	"os"
	"path/filepath"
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
