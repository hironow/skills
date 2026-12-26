package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var errWorkflowsOfNoBranch = errors.New("GitHub は、今どの branch にも無い workflow を持つコミットへ、job が ref を動かすことを断る")

func runOnGreen(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd on-green")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-green: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-green: %v\n", err)
		return core.ExitConfigError
	}
	greenSHA := os.Getenv("GREEN_SHA")
	if greenSHA == "" {
		greenSHA = os.Getenv("GITHUB_SHA")
	}
	if greenSHA == "" {
		fmt.Fprintln(stderr, "tbd on-green: GREEN_SHA/GITHUB_SHA is required")
		return core.ExitConfigError
	}
	short := greenSHA[:min(7, len(greenSHA))]
	newest, err := moveLastGreen(root, cfg.Trunk, greenSHA)
	switch {
	case errors.Is(err, errWorkflowsOfNoBranch):
		fmt.Fprintf(stdout, "::notice::検査は通ったが、last-green は %s に進めない（%v）。次に緑になったコミットへ進む\n", short, errWorkflowsOfNoBranch)
	case err != nil:
		fmt.Fprintf(stderr, "tbd on-green: %v\n", err)
		return core.ExitViolation
	case newest != greenSHA:
		fmt.Fprintf(stdout, "last-green (%s) は既に %s 以降\n", newest[:min(7, len(newest))], short)
	default:
		fmt.Fprintf(stdout, "last-green -> %s\n", short)
	}
	if err := retireOldLine(root); err != nil { // the next run tries again
		fmt.Fprintf(stderr, "! TBD: 前の版の列を閉じられなかった: %v\n", err)
	}

	slug, err := resolveRepoSlug(root)
	if err != nil {
		return core.ExitOK
	}
	gh := newGHClient()
	issues, err := gh.listIssues(slug, "trunk-red", "open")
	if err != nil {
		return core.ExitOK
	}
	for _, it := range issues {
		texts := []string{it.Body}
		if comments, err := gh.issueComments(slug, it.Number); err == nil {
			for _, cm := range comments {
				texts = append(texts, cm.Body)
			}
		}
		red := core.ExtractLastRedSHA(texts)
		if red == "" {
			closeRedIssue(gh, slug, it.Number, short, stdout)
			continue
		}
		if _, err := gitRevParse(root, red+"^{commit}"); err == nil && gitIsAncestor(root, red, greenSHA) {
			closeRedIssue(gh, slug, it.Number, short, stdout)
		}
	}
	return core.ExitOK
}

// moveLastGreen moves last-green forward to sha, and returns the commit that it names afterwards. The checks of several commits
// can end at the same moment, so it tries again as long as somebody else moves it.
func moveLastGreen(root, trunk, sha string) (newest string, err error) {
	for before := ""; ; before = newest {
		if res, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--force", "origin", trunk, "+refs/tbd/*:refs/tbd/*"); err != nil {
			return "", gitFailure("fetch "+core.LastGreenRef, res, err)
		}
		newest, _ = gitRevParse(root, core.LastGreenRef+"^{commit}")
		switch {
		case newest != "" && gitIsAncestor(root, sha, newest):
			return newest, nil
		case err != nil && newest == before:
			return "", err
		}
		args := []string{"push", "--quiet", "origin", sha + ":" + core.LastGreenRef}
		if newest != "" && !gitIsAncestor(root, newest, sha) {
			args = append(args, "--force") // the trunk got another history
		}
		res, pushErr := gitRun(gitFetchTimeout, root, args...)
		if pushErr == nil {
			return sha, nil
		}
		err = gitFailure("push "+core.LastGreenRef, res, pushErr)
		if core.LacksWorkflowPermission(string(res.stderr), core.LastGreenRef) {
			err = errWorkflowsOfNoBranch
		}
	}
}

func closeRedIssue(gh *ghClient, slug string, num int, greenShort string, stdout io.Writer) {
	_ = gh.createIssueComment(slug, num, fmt.Sprintf("🟢 `%s` で緑に戻った", greenShort))
	if err := gh.patchIssue(slug, num, map[string]any{"state": "closed"}); err == nil {
		fmt.Fprintf(stdout, "closed #%d\n", num)
	}
}
