package core

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

type DetectFinding struct {
	ID     string
	Detail string
}

func (f DetectFinding) String() string {
	if f.Detail == "" {
		return f.ID
	}
	return f.ID + " " + f.Detail
}

func ParseAdoptCatalog(data string) (map[string]string, error) {
	out := make(map[string]string)
	for i, raw := range strings.Split(data, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, how, ok := strings.Cut(line, "\t")
		if !ok || id == "" || how == "" {
			return nil, fmt.Errorf("adopt-checks:%d: expected id<TAB>guidance", i+1)
		}
		out[id] = how
	}
	return out, nil
}

func ClassifyDetectStart(hasTBDDir, hasLock bool, findings []DetectFinding) (string, []DetectFinding) {
	if hasTBDDir {
		if hasLock {
			return "current", findings
		}
		return "foreign", append([]DetectFinding{{ID: "foreign-tbd"}}, findings...)
	}
	if len(findings) > 0 {
		return "B", findings
	}
	return "A", nil
}

func FormatDetectReport(start string, findings []DetectFinding, catalog map[string]string) (string, error) {
	var b strings.Builder
	b.WriteString("TBD-START " + start + "\n")
	for _, f := range findings {
		how, ok := catalog[f.ID]
		if !ok {
			return "", fmt.Errorf("adopt catalog missing id %q", f.ID)
		}
		b.WriteString("TBD-ADOPT-CHECK " + f.String() + "\n")
		b.WriteString("  対処: " + how + "\n")
	}
	return b.String(), nil
}

func DetectTrunkFromSymbolicRef(raw, fallback string) string {
	if s := strings.TrimPrefix(strings.TrimSpace(raw), "origin/"); s != "" {
		return s
	}
	return fallback
}

type HookFile struct {
	Path            string
	Dir, Executable bool
}

// HooksThatRun picks what git runs from the entries of a hooks folder. Windows has no executable bit, and git runs every hook there.
func HooksThatRun(goos string, entries []HookFile) []string {
	var hooks []string
	for _, e := range entries {
		if !e.Dir && !strings.HasSuffix(e.Path, ".sample") && (e.Executable || goos == "windows") {
			hooks = append(hooks, e.Path)
		}
	}
	return hooks
}

const hintOwnHooks = "自分だけの hook は、git の設定 hook.<名前>.event と hook.<名前>.command に書けば動く（Git 2.54 から）"

func isHooksFolderOfTBD(root, dir string) bool {
	return path.Clean(strings.TrimPrefix(dir, root+"/")) == ".githooks"
}

// IgnoredHooksWarning names what git ignores when the clone at root looks for hooks only in .githooks: the other folders that its
// settings name, and the hooks in the clone's own folder. hooksPaths has one line for each setting: its scope, a tab, and the folder.
// The setting of a worktree stays in force.
func IgnoredHooksWarning(root, hooksPaths string, ofClone []string) string {
	var ignored []string
	for line := range strings.SplitSeq(hooksPaths, "\n") {
		scope, dir, set := strings.Cut(strings.TrimSpace(line), "\t")
		if set && scope != "worktree" && !isHooksFolderOfTBD(root, dir) {
			ignored = append(ignored, "core.hooksPath="+dir)
		}
	}
	if ignored = append(ignored, ofClone...); len(ignored) == 0 {
		return ""
	}
	return "! 次の hook は、この clone では動かない（git は .githooks だけを見る）。皆に要る検査は .tbd/config.yaml の build.local_cmd に移す。" +
		hintOwnHooks + ":\n" + strings.Join(ignored, "\n") + "\n"
}

// CheckHooksFolder fails when git looks for hooks in another folder than .githooks at root, and tells how to change that.
// inForce is the setting that counts, as git config --show-scope --show-origin prints it: its scope, its origin and the folder.
func CheckHooksFolder(root, inForce string) error {
	setting := strings.TrimSuffix(inForce, "\n")
	if isHooksFolderOfTBD(root, setting[strings.LastIndex(setting, "\t")+1:]) {
		return nil
	}
	remove := "この設定を消してから"
	if strings.HasPrefix(setting, "worktree\t") {
		remove = "この設定を消してから（git config --worktree --unset-all core.hooksPath）"
	}
	return errors.New("ここでは TBD の hook が動かない。clone の core.hooksPath=.githooks より、次の設定（範囲、場所、値）が優先される:\n" + setting + "\n" +
		"TBD の hook を動かすには、" + remove + "、tbd setup を実行する。" + hintOwnHooks)
}

type WorkflowFile struct {
	Rel string
	Doc map[string]any
}

func DetectWorkflowFindings(files []WorkflowFile) []DetectFinding {
	var out []DetectFinding
	for _, wf := range files {
		triggers := extractWorkflowTriggers(wf.Doc)
		dispatch := "no"
		var others []string
		for _, t := range triggers {
			if t == "workflow_dispatch" {
				dispatch = "yes"
			} else {
				others = append(others, t)
			}
		}
		onStr := "none"
		if len(others) > 0 {
			onStr = strings.Join(others, ",")
		}
		out = append(out, DetectFinding{ID: "existing-ci", Detail: fmt.Sprintf("%s on=%s dispatch=%s", wf.Rel, onStr, dispatch)})
		if usesWorkflowInConcurrency(wf.Doc) {
			out = append(out, DetectFinding{ID: "concurrency-workflow-name", Detail: wf.Rel})
		}
	}
	return out
}

func extractWorkflowTriggers(doc map[string]any) []string {
	var onVal any
	if v, ok := doc["on"]; ok {
		onVal = v
	} else if v, ok := doc["true"]; ok {
		onVal = v
	}
	var out []string
	switch v := onVal.(type) {
	case string:
		out = append(out, v)
	case []any:
		for _, it := range v {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
	case map[string]any:
		for k := range v {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func usesWorkflowInConcurrency(doc map[string]any) bool {
	if checkConcurrencyNode(doc["concurrency"]) {
		return true
	}
	jobs, _ := doc["jobs"].(map[string]any)
	for _, j := range jobs {
		jm, _ := j.(map[string]any)
		if checkConcurrencyNode(jm["concurrency"]) {
			return true
		}
	}
	return false
}

func checkConcurrencyNode(node any) bool {
	switch v := node.(type) {
	case string:
		return strings.Contains(v, "github.workflow")
	case map[string]any:
		g, _ := v["group"].(string)
		return strings.Contains(g, "github.workflow")
	}
	return false
}

func DetectBranchFindings(trunk, localRefs, lsRemote string, hasLiveOrigin bool, remoteRefs, worktreePorcelain string) []DetectFinding {
	var out []DetectFinding
	for line := range strings.SplitSeq(localRefs, "\n") {
		if b := strings.TrimSpace(line); b != "" && b != trunk {
			out = append(out, DetectFinding{ID: "other-branches", Detail: "local " + b})
		}
	}
	if hasLiveOrigin {
		for line := range strings.SplitSeq(lsRemote, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 {
				b := strings.TrimPrefix(fields[1], "refs/heads/")
				if b != "" && b != trunk {
					out = append(out, DetectFinding{ID: "other-branches", Detail: "remote origin/" + b})
				}
			}
		}
	}
	for line := range strings.SplitSeq(remoteRefs, "\n") {
		b := strings.TrimPrefix(strings.TrimSpace(line), "refs/remotes/")
		remote, rest, ok := strings.Cut(b, "/")
		if !ok || (hasLiveOrigin && remote == "origin") || rest == "HEAD" || rest == trunk {
			continue
		}
		out = append(out, DetectFinding{ID: "other-branches", Detail: "remote " + b})
	}
	var wtPath string
	for line := range strings.SplitSeq(worktreePorcelain, "\n") {
		if after, ok := strings.CutPrefix(line, "worktree "); ok {
			wtPath = after
		} else if after, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && after != trunk {
			out = append(out, DetectFinding{ID: "other-branches", Detail: "worktree " + after + " " + wtPath})
		}
	}
	return out
}

type ClassicProtectionCheck struct {
	Context string
	AppID   *int64
}

type ClassicProtection struct {
	Contexts              []string
	Checks                []ClassicProtectionCheck
	HasRequiredPRReviews  bool
	HasRestrictions       bool
	HasRequiredSignatures bool
	HasLockBranch         bool
}

func DetectClassicProtectionFindings(p ClassicProtection) []DetectFinding {
	var out []DetectFinding
	seen := make(map[string]bool)
	for _, c := range p.Checks {
		if c.Context == VerifyCheckContext && (c.AppID == nil || *c.AppID == -1 || *c.AppID == GitHubActionsAppID) {
			seen[c.Context] = true
			continue
		}
		if !seen[c.Context] {
			seen[c.Context] = true
			out = append(out, DetectFinding{ID: "classic-required-check", Detail: c.Context})
		}
	}
	for _, ctx := range p.Contexts {
		if !seen[ctx] && ctx != VerifyCheckContext {
			out = append(out, DetectFinding{ID: "classic-required-check", Detail: ctx})
		}
	}
	if p.HasRequiredPRReviews {
		out = append(out, DetectFinding{ID: "classic-blocks-fast-forward", Detail: "required_pull_request_reviews"})
	}
	if p.HasRestrictions {
		out = append(out, DetectFinding{ID: "classic-blocks-fast-forward", Detail: "restrictions"})
	}
	if p.HasRequiredSignatures {
		out = append(out, DetectFinding{ID: "classic-blocks-fast-forward", Detail: "required_signatures"})
	}
	if p.HasLockBranch {
		out = append(out, DetectFinding{ID: "classic-blocks-fast-forward", Detail: "lock_branch"})
	}
	return out
}

type BranchRuleCheck struct {
	Context       string
	IntegrationID *int64
}

type BranchRule struct {
	Type                 string
	RulesetID            int64
	RequiredStatusChecks []BranchRuleCheck
}

func DetectBranchRuleFindings(rules []BranchRule) []DetectFinding {
	var out []DetectFinding
	for _, r := range rules {
		switch r.Type {
		case "pull_request", "update", "merge_queue", "required_deployments", "required_signatures":
			out = append(out, DetectFinding{ID: "ruleset-blocks-fast-forward", Detail: fmt.Sprintf("%s ruleset=%d", r.Type, r.RulesetID)})
		case "required_status_checks":
			if len(r.RequiredStatusChecks) == 0 {
				out = append(out, DetectFinding{ID: "ruleset-blocks-fast-forward", Detail: fmt.Sprintf("%s ruleset=%d", r.Type, r.RulesetID)})
				continue
			}
			for _, c := range r.RequiredStatusChecks {
				if c.Context != VerifyCheckContext || (c.IntegrationID != nil && *c.IntegrationID != GitHubActionsAppID) {
					out = append(out, DetectFinding{ID: "ruleset-blocks-fast-forward", Detail: fmt.Sprintf("%s ruleset=%d", r.Type, r.RulesetID)})
					break
				}
			}
		}
	}
	return out
}
