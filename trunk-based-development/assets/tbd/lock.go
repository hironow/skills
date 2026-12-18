package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const lockRelPath = ".tbd/tbd.lock"

func loadLock(repoRoot string) (core.Lock, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(lockRelPath))) //nolint:gosec // G304: fixed repo-relative lock path
	if err != nil {
		return core.Lock{}, fmt.Errorf("read %s: %w", lockRelPath, err)
	}
	return core.ParseLock(string(data))
}

func writeLock(repoRoot string, lock core.Lock) error {
	if err := lock.Validate(); err != nil {
		return err
	}
	target := filepath.Join(repoRoot, filepath.FromSlash(lockRelPath))
	return os.WriteFile(target, []byte(core.FormatLock(lock)), 0o644) //nolint:gosec // G306: lockfile is committed and world-readable
}
