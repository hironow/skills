package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDecideAndDeleteRemovesOldRecords(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "pin-c"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(1200 * time.Millisecond)

	removed, err := DecideAndDelete(dir, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Errorf("removed %d records, want 2", removed)
	}
	if n, _ := Count(dir); n != 1 {
		t.Errorf("%d records left, want the pinned one", n)
	}
}
