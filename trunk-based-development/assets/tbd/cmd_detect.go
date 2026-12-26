package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goccy/go-json"
	"github.com/goccy/go-yaml"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runDetect(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd detect")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd detect: %v\n", err)
		return core.ExitConfigError
	}
	catRaw, err := readTemplate("templates/tbd/adopt-checks.txt")
	if err != nil {
		fmt.Fprintf(stderr, "tbd detect: %v\n", err)
		return core.ExitConfigError
	}
	catalog, err := core.ParseAdoptCatalog(string(catRaw))
	if err != nil {
		fmt.Fprintf(stderr, "tbd detect: %v\n", err)
		return core.ExitConfigError
	}

	tbdInfo, err := os.Stat(filepath.Join(root, ".tbd"))
	if err == nil && tbdInfo.IsDir() {
		_, lockErr := os.Stat(filepath.Join(root, filepath.FromSlash(lockRelPath)))
		start, findings := core.ClassifyDetectStart(true, lockErr == nil, nil)
		report, err := core.FormatDetectReport(start, findings, catalog)
		if err != nil {
			fmt.Fprintf(stderr, "tbd detect: %v\n", err)
			return core.ExitConfigError
		}
		fmt.Fprint(stdout, report)
		return core.ExitOK
	}

	var findings []core.DetectFinding
	add := func(id, detail string) { findings = append(findings, core.DetectFinding{ID: id, Detail: detail}) }

	gh := newGHClient()
	symRefRaw := ""
	if res, err := gitRun(defaultCmdTimeout, root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		symRefRaw = string(res.stdout)
	}
	trunk := core.DetectTrunkFromSymbolicRef(symRefRaw, core.DefaultTrunk)
	slug, slugErr := resolveRepoSlug(root)
	trunkNamed := false
	if slugErr != nil {
		add("gh-unavailable", "repository")
	} else if info, err := gh.getRepo(slug); err == nil && info.DefaultBranch != "" {
		trunk = info.DefaultBranch
		trunkNamed = true
	} else {
		add("gh-unavailable", "default-branch")
	}

	detectWorkflows(root, add)
	detectHooks(root, add)
	detectPRBots(root, add)
	detectBranches(root, trunk, add)
	if slugErr == nil {
		detectGitHub(gh, slug, trunk, trunkNamed, add)
	}

	start, all := core.ClassifyDetectStart(false, false, findings)
	report, err := core.FormatDetectReport(start, all, catalog)
	if err != nil {
		fmt.Fprintf(stderr, "tbd detect: %v\n", err)
		return core.ExitConfigError
	}
	fmt.Fprint(stdout, report)
	return core.ExitOK
}

func detectWorkflows(root string, add func(string, string)) {
	dir := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []core.WorkflowFile
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // G304: workflow files inside repo
		if err != nil {
			continue
		}
		var doc map[string]any
		_ = yaml.Unmarshal(raw, &doc)
		files = append(files, core.WorkflowFile{Rel: ".github/workflows/" + e.Name(), Doc: doc})
	}
	for _, f := range core.DetectWorkflowFindings(files) {
		add(f.ID, f.Detail)
	}
}

func detectHooks(root string, add func(string, string)) {
	if entries, err := os.ReadDir(filepath.Join(root, ".githooks")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				add("hook-overlap", ".githooks/"+e.Name())
			}
		}
	}
	for _, p := range []string{".husky", ".pre-commit-config.yaml", ".pre-commit-config.yml", "prek.toml", "lefthook.yml", "lefthook.yaml", ".lefthook.yml", ".lefthook.yaml"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			add("hook-overlap", p)
		}
	}
	if res, err := gitRun(defaultCmdTimeout, root, "config", "--local", "--get", "core.hooksPath"); err == nil {
		if v := strings.TrimSpace(string(res.stdout)); v != "" {
			add("hook-overlap", "core.hooksPath="+v)
		}
	}
	for _, hook := range hooksOfClone(root) {
		add("hook-overlap", hook)
	}
}

// hooksOfClone lists the hooks in the folder where git looks as long as core.hooksPath names no other one.
func hooksOfClone(root string) []string {
	res, err := gitRun(defaultCmdTimeout, root, "rev-parse", "--git-common-dir")
	if err != nil {
		return nil
	}
	dir := filepath.Join(strings.TrimSpace(string(res.stdout)), "hooks")
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []core.HookFile
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			files = append(files, core.HookFile{Path: filepath.Join(dir, e.Name()), Dir: e.IsDir(), Executable: info.Mode().Perm()&0o111 != 0})
		}
	}
	return core.HooksThatRun(runtime.GOOS, files)
}

func detectPRBots(root string, add func(string, string)) {
	for _, p := range []string{".github/dependabot.yml", ".github/dependabot.yaml", "renovate.json", "renovate.json5", ".renovaterc", ".renovaterc.json", ".github/renovate.json", ".github/renovate.json5"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil {
			add("pr-bot", p)
		}
	}
	if res, err := gitRun(defaultCmdTimeout, root, "grep", "--untracked", "-lE", `gh pr (create|merge)|create-pull-request|gh api [^|]*pulls`, "--", ":!*.md", ":!.claude/settings*.json"); err == nil {
		for line := range strings.SplitSeq(string(res.stdout), "\n") {
			if s := strings.TrimSpace(line); s != "" {
				add("pr-bot", s)
			}
		}
	}
}

func detectBranches(root, trunk string, add func(string, string)) {
	var localRefs, lsRemote, remoteRefs, worktrees string
	hasLiveOrigin := false
	if res, err := gitRun(defaultCmdTimeout, root, "for-each-ref", "--format=%(refname:short)", "refs/heads"); err == nil {
		localRefs = string(res.stdout)
	}
	if res, err := gitRun(defaultCmdTimeout, root, "ls-remote", "--heads", "origin"); err == nil {
		hasLiveOrigin = true
		lsRemote = string(res.stdout)
	}
	if res, err := gitRun(defaultCmdTimeout, root, "for-each-ref", "--format=%(refname)", "refs/remotes"); err == nil {
		remoteRefs = string(res.stdout)
	}
	if res, err := gitRun(defaultCmdTimeout, root, "worktree", "list", "--porcelain"); err == nil {
		worktrees = string(res.stdout)
	}
	for _, f := range core.DetectBranchFindings(trunk, localRefs, lsRemote, hasLiveOrigin, remoteRefs, worktrees) {
		add(f.ID, f.Detail)
	}
}

func detectGitHub(gh *ghClient, slug, trunk string, trunkNamed bool, add func(string, string)) {
	if !trunkNamed {
		add("gh-unavailable", "classic-required-check")
		add("gh-unavailable", "classic-blocks-fast-forward")
		add("gh-unavailable", "ruleset-blocks-fast-forward")
	} else {
		owner, repo, err := splitRepoSlug(slug)
		if err == nil {
			branch := url.PathEscape(trunk)
			if raw, err := gh.api("GET", "repos/"+owner+"/"+repo+"/branches/"+branch+"/protection", nil, false); err == nil {
				inspectClassicProtection(raw, add)
			} else if !branchNotProtected(err) {
				add("gh-unavailable", "classic-required-check")
				add("gh-unavailable", "classic-blocks-fast-forward")
			}
			if raw, err := gh.api("GET", "repos/"+owner+"/"+repo+"/rules/branches/"+branch, nil, true); err == nil {
				inspectBranchRules(raw, add)
			} else {
				add("gh-unavailable", "ruleset-blocks-fast-forward")
			}
		}
	}
	if prs, err := gh.listOpenPRs(slug); err == nil {
		for _, pr := range prs {
			add("open-prs", fmt.Sprintf("#%d %s", pr.Number, pr.Head.Ref))
		}
	} else {
		add("gh-unavailable", "open-prs")
	}
}

func branchNotProtected(err error) bool {
	var apiErr *ghAPIError
	return errors.As(err, &apiErr) && apiErr.reason == core.GHBranchNotProtected
}

func inspectClassicProtection(raw []byte, add func(string, string)) {
	var p struct {
		RequiredStatusChecks *struct {
			Contexts []string `json:"contexts"`
			Checks   []struct {
				Context string `json:"context"`
				AppID   *int64 `json:"app_id"`
			} `json:"checks"`
		} `json:"required_status_checks"`
		RequiredPRReviews  any `json:"required_pull_request_reviews"`
		Restrictions       any `json:"restrictions"`
		RequiredSignatures *struct {
			Enabled bool `json:"enabled"`
		} `json:"required_signatures"`
		LockBranch *struct {
			Enabled bool `json:"enabled"`
		} `json:"lock_branch"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	cp := core.ClassicProtection{
		HasRequiredPRReviews:  p.RequiredPRReviews != nil,
		HasRestrictions:       p.Restrictions != nil,
		HasRequiredSignatures: p.RequiredSignatures != nil && p.RequiredSignatures.Enabled,
		HasLockBranch:         p.LockBranch != nil && p.LockBranch.Enabled,
	}
	if p.RequiredStatusChecks != nil {
		cp.Contexts = p.RequiredStatusChecks.Contexts
		for _, c := range p.RequiredStatusChecks.Checks {
			cp.Checks = append(cp.Checks, core.ClassicProtectionCheck{Context: c.Context, AppID: c.AppID})
		}
	}
	for _, f := range core.DetectClassicProtectionFindings(cp) {
		add(f.ID, f.Detail)
	}
}

func inspectBranchRules(raw []byte, add func(string, string)) {
	type rule struct {
		Type       string `json:"type"`
		RulesetID  int64  `json:"ruleset_id"`
		Parameters *struct {
			RequiredStatusChecks []struct {
				Context       string `json:"context"`
				IntegrationID *int64 `json:"integration_id"`
			} `json:"required_status_checks"`
		} `json:"parameters"`
	}
	rules, err := decodePaginatedArrays[rule](raw)
	if err != nil {
		return
	}
	converted := make([]core.BranchRule, len(rules))
	for i, r := range rules {
		br := core.BranchRule{Type: r.Type, RulesetID: r.RulesetID}
		if r.Parameters != nil {
			for _, c := range r.Parameters.RequiredStatusChecks {
				br.RequiredStatusChecks = append(br.RequiredStatusChecks, core.BranchRuleCheck{Context: c.Context, IntegrationID: c.IntegrationID})
			}
		}
		converted[i] = br
	}
	for _, f := range core.DetectBranchRuleFindings(converted) {
		add(f.ID, f.Detail)
	}
}
