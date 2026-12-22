package core

import (
	"slices"
	"testing"
)

func TestV1FilesIn(t *testing.T) {
	tracked := []string{".tbd/bin/land.sh", ".tbd/bin/mine.sh", ".tbd/config.yaml", ".tbd/config/local.txt", ".tbd/version"}
	if got, want := V1FilesIn(tracked), []string{".tbd/bin/land.sh", ".tbd/version"}; !slices.Equal(got, want) {
		t.Errorf("V1FilesIn = %v, want %v", got, want)
	}
}

func TestUncommittedWork(t *testing.T) {
	status := " D .tbd/bin/lib.sh\nD  .tbd/bin/land.sh\n M .tbd/config\nMD .tbd/version\n?? .githooks/pre-push\n"
	want := []string{" M .tbd/config", "MD .tbd/version", "?? .githooks/pre-push"}
	if got := UncommittedWork(status); !slices.Equal(got, want) {
		t.Errorf("UncommittedWork = %q, want %q", got, want)
	}
	if got := UncommittedWork(""); len(got) != 0 {
		t.Errorf("UncommittedWork of a clean checkout = %q", got)
	}
}
