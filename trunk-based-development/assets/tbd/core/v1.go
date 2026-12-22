package core

import (
	"slices"
	"strings"
)

// V1Files lists the files that only v1, the Bash version, installed. v2 overwrites the other files of v1 in place.
func V1Files() []string {
	files := []string{".tbd/config", ".tbd/version"}
	for _, script := range []string{
		"apply-github", "approve-requeue", "ask-approval", "audit", "badge", "build", "build-needed", "called-checks",
		"check-commits", "claude-guard", "ensure-gh", "external-check", "guard", "land", "lib", "on-green", "on-red",
		"queue-land", "queue-verify", "red-gate", "release", "report-flaky", "setup-local",
	} {
		files = append(files, ".tbd/bin/"+script+".sh")
	}
	return files
}

// V1FilesIn picks the files of v1 out of paths.
func V1FilesIn(paths []string) []string {
	v1 := V1Files()
	return slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return !slices.Contains(v1, path) })
}

// UncommittedWork picks out of `git status --porcelain` the lines of files that hold work git does not have: a file
// that was only deleted holds none.
func UncommittedWork(status string) []string {
	return slices.DeleteFunc(strings.Split(status, "\n"), func(line string) bool {
		return len(line) < 2 || strings.Trim(line[:2], " D") == ""
	})
}
