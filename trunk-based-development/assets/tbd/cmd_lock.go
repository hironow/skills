package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// runLock prints the lock of the release that this tbd belongs to. The workflow that publishes a release runs it.
func runLock(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lock", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("release-repo", "", "the owner/repo that publishes the release")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: tbd lock --release-repo <owner/repo> <checksums.txt>")
		return core.ExitConfigError
	}
	checksums, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "tbd lock: %v\n", err)
		return core.ExitConfigError
	}
	lock, err := core.LockOfRelease(version, *repo, string(checksums))
	if err != nil {
		fmt.Fprintf(stderr, "tbd lock: %v\n", err)
		return core.ExitConfigError
	}
	fmt.Fprint(stdout, core.FormatLock(lock))
	return core.ExitOK
}
