package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Not parallel: it reads the process's allocation counter.
func TestStagingALargeUnchangedFileKeepsNoCopyOfItInMemory(t *testing.T) {
	// given a module with an 8 MiB data file next to the source
	const size = 8 << 20
	root := t.TempDir()
	data := bytes.Repeat([]byte("0123456789abcdef"), size/16)
	if err := os.WriteFile(filepath.Join(root, "model.bin"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "a.py")
	if err := os.WriteFile(src, []byte("x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// when one mutant's workspace is staged
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	work, err := stageWorkspace(root, map[string][]byte{src: []byte("x = 2\n")})
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("stageWorkspace: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	// then the data file was copied through a small buffer, not read whole
	if got := after.TotalAlloc - before.TotalAlloc; got >= size/4 {
		t.Fatalf("staging allocated %d bytes for a %d byte file, want a small buffer", got, size)
	}
	copied, err := os.ReadFile(filepath.Join(work, "model.bin"))
	if err != nil || !bytes.Equal(copied, data) {
		t.Fatalf("staged model.bin differs from the original (err %v)", err)
	}
}

func TestCopyFileReportsAFailedRead(t *testing.T) {
	// given a source that opens but cannot be read: a directory
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "copy")

	// when it is copied
	err := copyFile(src, dst, 0o600)

	// then the copy fails, rather than leave a short file as if it worked
	if err == nil {
		t.Fatal("copyFile of a directory = nil, want the read error")
	}
}

func TestStagingAModuleGivenThroughASymlinkCopiesTheModule(t *testing.T) {
	t.Parallel()
	// given a module, and a link to it, as -module . gives in a shell that
	// entered the module through that link
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{"lease.ts": "a > b\n", "other.ts": "x\n"} {
		if err := os.WriteFile(filepath.Join(root, "src", name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "module")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}

	// when a mutant keyed under the link is staged
	work, err := stageWorkspace(link, map[string][]byte{filepath.Join(link, "src", "lease.ts"): []byte("a >= b\n")})
	if err != nil {
		t.Fatalf("stageWorkspace: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	// then the staged copy holds the mutant and the module's other files
	for name, want := range map[string]string{"lease.ts": "a >= b\n", "other.ts": "x\n"} {
		got, err := os.ReadFile(filepath.Join(work, "src", name))
		if err != nil || string(got) != want {
			t.Errorf("staged src/%s is %q (err %v), want %q", name, got, err, want)
		}
	}
}
