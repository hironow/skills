// Package store keeps lease records as files, one per lease.
package store

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DecideAndDelete removes every lease record in dir that is older than grace,
// except the pinned ones, and returns how many it removed.
func DecideAndDelete(dir string, grace time.Duration) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	removed := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return removed, err
		}
		age := now.Sub(info.ModTime())
		if age > grace && !strings.HasPrefix(e.Name(), "pin-") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

// Count is how many lease records dir holds.
func Count(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	return len(entries), err
}
