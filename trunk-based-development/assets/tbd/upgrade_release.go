package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const releaseTimeout = 10 * time.Minute

// ownTemplates writes the parts of this tbd into dir, which it makes, and reads them back.
func ownTemplates(dir string, s core.InitSettings) (map[string]core.TreeFile, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	if _, _, err := installParts(dir, "", s.Mode, s.RunsOn, s.LightRunsOn); err != nil {
		return nil, err
	}
	return readFolder(dir)
}

func downloadRelease(lock core.Lock, dir string, assets []string) error {
	tag := lock.TagPrefix + lock.Version
	args := []string{"release", "download", tag, "--repo", lock.ReleaseRepo, "--dir", dir}
	for _, name := range assets {
		args = append(args, "--pattern", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	if res, err := runExec(ctx, "", withoutGitEnv(os.Environ()), nil, "gh", args...); err != nil {
		return fmt.Errorf("リリース %s を取得できない: gh release download: %w: %s", tag, err, res.stderr)
	}
	return nil
}

// runReleaseBinary runs a release binary that the caller has compared with its lock.
func runReleaseBinary(bin, dir string, args ...string) (cmdResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	return runExec(ctx, dir, withoutGitEnv(os.Environ()), nil, bin, args...)
}

// templatesOfRelease has a release binary that the caller has compared with its lock write its parts into dir.
func templatesOfRelease(bin, dir string, s core.InitSettings) (map[string]core.TreeFile, error) {
	if err := os.Chmod(bin, 0o755); err != nil { //nolint:gosec // G302: the release binary has to run
		return nil, err
	}
	if res, err := gitRun(defaultCmdTimeout, dir, "init", "--quiet"); err != nil {
		return nil, gitFailure("init", res, err)
	}
	help, _ := runReleaseBinary(bin, dir, "init", "-h") // tbd prints its options and exits with an error
	if res, err := runReleaseBinary(bin, dir, core.InitArgs(s, string(help.stderr))...); err != nil {
		return nil, fmt.Errorf("前の版の雛形を作れない: tbd init: %w: %s", err, res.stderr)
	}
	return readFolder(dir)
}

// readFolder reads the files under dir, outside .git, by slash path.
func readFolder(dir string) (map[string]core.TreeFile, error) {
	files := map[string]core.TreeFile{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: a file in a folder that tbd made
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = core.TreeFile{Data: data, Mode: "100644"}
		return err
	})
	return files, err
}
