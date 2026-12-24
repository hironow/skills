package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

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
	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--force", "origin", cfg.Trunk, "+refs/tbd/*:refs/tbd/*"); err != nil {
		fmt.Fprintln(stderr, "tbd on-green: fetch failed")
		return core.ExitConfigError
	}
	short := greenSHA[:min(7, len(greenSHA))]
	if cur, err := gitRevParse(root, core.LastGreenRef+"^{commit}"); err == nil && cur != "" && gitIsAncestor(root, greenSHA, cur) {
		fmt.Fprintf(stdout, "last-green (%s) は既に %s 以降\n", cur[:min(7, len(cur))], short)
	} else {
		if _, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "--force", "origin", greenSHA+":"+core.LastGreenRef); err != nil {
			fmt.Fprintln(stderr, "tbd on-green: push last-green failed")
			return core.ExitViolation
		}
		fmt.Fprintf(stdout, "last-green -> %s\n", short)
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

func closeRedIssue(gh *ghClient, slug string, num int, greenShort string, stdout io.Writer) {
	_, _ = gh.createIssueComment(slug, num, fmt.Sprintf("🟢 `%s` で緑に戻った", greenShort))
	if err := gh.patchIssue(slug, num, map[string]any{"state": "closed"}); err == nil {
		fmt.Fprintf(stdout, "closed #%d\n", num)
	}
}
