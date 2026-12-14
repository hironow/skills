package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

func TestSourceFilesAreTheBuildsNonTestFiles(t *testing.T) {
	// given a directory with a file in the build, a test file and a file a
	// build constraint leaves out
	dir := filepath.Join("testdata", "selection")

	// when its files are selected
	got, err := SourceFiles(dir)
	if err != nil {
		t.Fatalf("SourceFiles: %v", err)
	}

	// then only the file the build compiles is there, with its bytes
	if len(got) != 1 || got[0].Name != "kept.go" {
		t.Fatalf("got %v, want only kept.go", names(got))
	}
	want, err := os.ReadFile(filepath.Join(dir, "kept.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[0].Src, want) {
		t.Error("kept.go's bytes differ from the file's")
	}
}

func TestSourceFilesOfADirectoryWithNoGoFilesIsAnError(t *testing.T) {
	if got, err := SourceFiles(t.TempDir()); err == nil {
		t.Errorf("got %v, want an error", names(got))
	}
}

func names(files []SourceFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

func TestSourceReadersRefuseAFileTooLargeToSweep(t *testing.T) {
	tests := []struct {
		name   string
		file   string
		head   string
		read   func(dir string) ([]SourceFile, error)
		advice string
	}{
		// a Go package is its whole directory, so the file must move out
		{"Go", "gen.go", "package p\n\n", SourceFiles, "move it to its own package"},
		{"TypeScript", "gen.ts", "", TSSourceFiles, "narrow -package"},
		{"Python", "gen.py", "", PythonSourceFiles, "narrow -package"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a source file one byte over the limit, all one comment
			dir := t.TempDir()
			src := tt.head + "//" + strings.Repeat("x", sweepcore.MaxSourceFile-len(tt.head)-1)
			if tt.name == "Python" {
				src = "#" + src[1:]
			}
			if err := os.WriteFile(filepath.Join(dir, tt.file), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}

			// when the sources are read
			_, err := tt.read(dir)

			// then the file is refused by name, with what to do about it
			if err == nil || !strings.Contains(err.Error(), tt.file+" is 17 MiB") || !strings.Contains(err.Error(), tt.advice) {
				t.Fatalf("read: %v, want %s refused with %q", err, tt.file, tt.advice)
			}
		})
	}
}
