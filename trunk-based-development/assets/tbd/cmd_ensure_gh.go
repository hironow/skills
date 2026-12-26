package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// runEnsureGH gives the next steps of a job a gh. One that is already there stays, whatever its version.
func runEnsureGH(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd ensure-gh")
		return core.ExitConfigError
	}
	gh, err := exec.LookPath("gh")
	if errors.Is(err, exec.ErrNotFound) {
		gh, err = installGH()
	}
	if err != nil {
		fmt.Fprintf(stderr, "tbd ensure-gh: %v\n", err)
		return core.ExitConfigError
	}
	res, err := runExec(context.Background(), "", os.Environ(), nil, gh, "--version")
	if err != nil {
		fmt.Fprintf(stderr, "tbd ensure-gh: %v\n", commandFailure("gh --version", res, err))
		return core.ExitConfigError
	}
	first, _, _ := strings.Cut(string(res.stdout), "\n")
	fmt.Fprintln(stdout, first)
	return core.ExitOK
}

// installGH puts the gh that the lock pins into a new folder, and that folder on the path of the job's next steps.
func installGH() (string, error) {
	root, err := currentRepoRoot()
	if err != nil {
		return "", err
	}
	lock, err := loadLock(root)
	if err != nil {
		return "", err
	}
	archive, err := lock.GHArchive(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(os.Getenv("RUNNER_TEMP"), "tbd-gh-")
	if err != nil {
		return "", err
	}
	file, gh := filepath.Join(dir, "gh.tar.gz"), filepath.Join(dir, "gh")
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	if err := download(ctx, archive.URL, file, time.Second); err != nil {
		return "", err
	}
	data, err := os.ReadFile(file) //nolint:gosec // G304: a file in a folder that tbd made
	if err != nil {
		return "", err
	}
	if err := archive.Check(data); err != nil {
		return "", err
	}
	program, err := fileInTarGz(data, archive.Program)
	if err != nil {
		return "", err
	}
	err = errors.Join(
		os.Remove(file),                  //nolint:gosec // G703: a file in a folder that tbd made
		os.WriteFile(gh, program, 0o755), //nolint:gosec // G306: gh has to run
	)
	if err != nil {
		return "", err
	}
	return gh, appendToRunnerFile("GITHUB_PATH", dir+"\n")
}

// download repeats a failed download as the entry script does. The digest tells whether the file is the right one.
func download(ctx context.Context, url, file string, pause time.Duration) error {
	for repeats := 3; ; repeats-- {
		res, err := runExec(ctx, "", os.Environ(), nil, "curl", "-fsSL", "--connect-timeout", "10", "--speed-time", "15", "-o", file, url)
		if err == nil {
			return nil
		}
		if repeats == 0 {
			return commandFailure("curl "+url, res, err)
		}
		time.Sleep(pause)
		pause *= 2
	}
}

func fileInTarGz(archive []byte, name string) ([]byte, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	for files := tar.NewReader(unzipped); ; {
		file, err := files.Next()
		if err != nil {
			return nil, fmt.Errorf("%s を取り出せない: %w", name, err)
		}
		if file.Name == name {
			return io.ReadAll(files)
		}
	}
}
