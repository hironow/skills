package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const ghAPITimeout = 30 * time.Second

type ghAPIError struct {
	method   string
	endpoint string
	exitCode int
	reason   string
}

func (e *ghAPIError) Error() string {
	msg := fmt.Sprintf("gh api %s %s failed (exit %d)", e.method, e.endpoint, e.exitCode)
	if e.reason != "" {
		msg += ": " + e.reason
	}
	return msg
}

type ghClient struct {
	bin     string
	timeout time.Duration
	env     []string
}

func newGHClient() *ghClient {
	return &ghClient{
		bin:     "gh",
		timeout: ghAPITimeout,
		env:     filterGHEnv(os.Environ()),
	}
}

func filterGHEnv(env []string) []string                 { return core.FilterGHEnv(env, runtime.GOOS) }
func splitRepoSlug(slug string) (string, string, error) { return core.SplitRepoSlug(slug) }
func escapeRefSegments(ref string) (string, error)      { return core.EscapeRefSegments(ref) }

func (c *ghClient) api(method, endpoint string, body any, paginate bool, flags ...string) ([]byte, error) {
	if _, err := exec.LookPath(c.bin); err != nil {
		return nil, fmt.Errorf("gh unavailable: %w", err)
	}
	args := append([]string{"api", "--method", method}, flags...)
	if paginate {
		args = append(args, "--paginate")
	}
	var stdin io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		args = append(args, "--input", "-")
		stdin = bytes.NewReader(raw)
	}
	args = append(args, "--", endpoint)

	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	// runExec returns a cmdResult value struct, never a nil pointer; exitCode is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	res, err := runExec(ctx, "", c.env, stdin, c.bin, args...)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, &ghAPIError{method: method, endpoint: endpoint, exitCode: res.exitCode, reason: core.GHFailureReason(string(res.stderr))}
		}
		return nil, fmt.Errorf("gh api %s %s: %w", method, endpoint, err)
	}
	return res.stdout, nil
}

func decodePaginatedArrays[T any](raw []byte) ([]T, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var out []T
	for {
		var page []T
		err := dec.Decode(&page)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
	}
}

func decodePaginatedObjects[T any](raw []byte) ([]T, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var out []T
	for {
		var page T
		err := dec.Decode(&page)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, page)
	}
}

func resolveRepoSlug(repoRoot string) (string, error) {
	if env := strings.TrimSpace(os.Getenv("GITHUB_REPOSITORY")); env != "" {
		return env, nil
	}
	if remoteURL, err := gitRemoteURL(repoRoot, "origin"); err == nil {
		if slug := core.ParseRepoSlug(remoteURL); slug != "" {
			return slug, nil
		}
	}
	return "", errors.New("could not determine GitHub repository slug (set GITHUB_REPOSITORY or origin remote)")
}

type ghRepoInfo struct {
	DefaultBranch   string `json:"default_branch"`
	Private         bool   `json:"private"`
	HasIssues       bool   `json:"has_issues"`
	HasPullRequests bool   `json:"has_pull_requests"`
	Owner           struct {
		Type string `json:"type"`
	} `json:"owner"`
}

func (c *ghClient) getRepo(slug string) (ghRepoInfo, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return ghRepoInfo{}, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo, nil, false)
	if err != nil {
		return ghRepoInfo{}, err
	}
	var info ghRepoInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return ghRepoInfo{}, fmt.Errorf("decode repo: %w", err)
	}
	return info, nil
}

func (c *ghClient) patchRepo(slug string, patch map[string]any) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("PATCH", "repos/"+owner+"/"+repo, patch, false)
	return err
}

func (c *ghClient) disableAutomatedSecurityFixes(slug string) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("DELETE", "repos/"+owner+"/"+repo+"/automated-security-fixes", nil, false)
	return err
}

type ghIssue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	State       string          `json:"state"`
	CreatedAt   string          `json:"created_at"`
	ClosedAt    string          `json:"closed_at"`
	PullRequest json.RawMessage `json:"pull_request"`
	Assignees   []struct {
		Login string `json:"login"`
	} `json:"assignees"`
}

func (c *ghClient) listIssues(slug, label, state string) ([]ghIssue, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("state", state)
	q.Set("per_page", "100")
	if label != "" {
		q.Set("labels", label)
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/issues?"+q.Encode(), nil, true)
	if err != nil {
		return nil, err
	}
	items, err := decodePaginatedArrays[ghIssue](raw)
	if err != nil {
		return nil, fmt.Errorf("decode issues: %w", err)
	}
	var out []ghIssue
	for _, it := range items {
		if core.IsPullRequestMarker(it.PullRequest) {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func (c *ghClient) openIssuesByLabel(slug, label string) ([]int, error) {
	items, err := c.listIssues(slug, label, "open")
	if err != nil {
		return nil, err
	}
	nums := make([]int, len(items))
	for i, it := range items {
		nums[i] = it.Number
	}
	return nums, nil
}

func (c *ghClient) createIssue(slug, title, body string, labels, assignees []string) (int, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return 0, err
	}
	payload := map[string]any{
		"title":  title,
		"body":   body,
		"labels": labels,
	}
	if len(assignees) > 0 {
		payload["assignees"] = assignees
	}
	raw, err := c.api("POST", "repos/"+owner+"/"+repo+"/issues", payload, false)
	if err != nil {
		return 0, err
	}
	var created struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return 0, fmt.Errorf("decode created issue: %w", err)
	}
	return created.Number, nil
}

func (c *ghClient) patchIssue(slug string, num int, patch map[string]any) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("PATCH", "repos/"+owner+"/"+repo+"/issues/"+strconv.Itoa(num), patch, false)
	return err
}

func (c *ghClient) createIssueComment(slug string, num int, body string) (int64, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return 0, err
	}
	raw, err := c.api("POST", "repos/"+owner+"/"+repo+"/issues/"+strconv.Itoa(num)+"/comments", map[string]string{"body": body}, false)
	if err != nil {
		return 0, err
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(raw, &resp)
	return resp.ID, nil
}

func (c *ghClient) updateIssueComment(slug string, commentID int64, body string) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("PATCH", "repos/"+owner+"/"+repo+"/issues/comments/"+strconv.FormatInt(commentID, 10), map[string]string{"body": body}, false)
	return err
}

func (c *ghClient) createCommitComment(slug, sha, body string) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("POST", "repos/"+owner+"/"+repo+"/commits/"+url.PathEscape(sha)+"/comments", map[string]string{"body": body}, false)
	return err
}

func (c *ghClient) commitAuthorLogin(slug, sha string) string {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return ""
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/commits/"+url.PathEscape(sha), nil, false)
	if err != nil {
		return ""
	}
	var resp struct {
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}
	return resp.Author.Login
}

func (c *ghClient) ensureLabel(slug string, spec core.LabelSpec) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	body := map[string]string{
		"name":        spec.Name,
		"color":       spec.Color,
		"description": spec.Description,
	}
	if _, err := c.api("POST", "repos/"+owner+"/"+repo+"/labels", body, false); err == nil {
		return nil
	}
	patch := map[string]string{
		"color":       spec.Color,
		"description": spec.Description,
	}
	_, err = c.api("PATCH", "repos/"+owner+"/"+repo+"/labels/"+url.PathEscape(spec.Name), patch, false)
	return err
}

type ghRuleset struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	SourceType string `json:"source_type"`
}

func (c *ghClient) listRulesets(slug string) ([]ghRuleset, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/rulesets", nil, false)
	if err != nil {
		return nil, err
	}
	var out []ghRuleset
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode rulesets: %w", err)
	}
	return out, nil
}

func (c *ghClient) upsertRuleset(slug, name string, payload map[string]any) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	list, err := c.listRulesets(slug)
	if err != nil {
		return err
	}
	summaries := make([]core.RulesetSummary, len(list))
	for i, r := range list {
		summaries[i] = core.RulesetSummary{ID: r.ID, Name: r.Name, SourceType: r.SourceType}
	}
	if id, ok := core.FindRepoRulesetID(summaries, name); ok {
		_, err = c.api("PUT", "repos/"+owner+"/"+repo+"/rulesets/"+strconv.FormatInt(id, 10), payload, false)
		return err
	}
	_, err = c.api("POST", "repos/"+owner+"/"+repo+"/rulesets", payload, false)
	return err
}

type ghCommentItem struct {
	ID       int64  `json:"id"`
	IssueURL string `json:"issue_url"`
	User     struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Body      string `json:"body"`
}

func (c *ghClient) issueComments(slug string, issueNum int) ([]core.IssueComment, error) {
	return c.listComments(slug, "issues/"+strconv.Itoa(issueNum)+"/comments?per_page=100")
}

// freezeCommands returns the commands since a time. When it cannot read everything, there may be one that it does not know.
func (c *ghClient) freezeCommands(slug string, since time.Time, agentLogins []string) ([]core.FreezeCommand, error) {
	comments, err := c.listComments(slug, "issues/comments?per_page=100&since="+since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	var commands []core.FreezeCommand
	for _, cm := range comments {
		command, ok := core.FreezeCommandOf(cm, agentLogins)
		if !ok {
			continue
		}
		role, err := c.collaboratorPermission(slug, cm.UserLogin)
		if err != nil {
			return nil, err
		}
		if core.CanApprovePermission(role) {
			commands = append(commands, command)
		}
	}
	return commands, nil
}

func (c *ghClient) listComments(slug, list string) ([]core.IssueComment, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	endpoint := "repos/" + owner + "/" + repo + "/" + list
	raw, err := c.api("GET", endpoint, nil, true)
	if err != nil {
		return nil, err
	}
	items, err := decodePaginatedArrays[ghCommentItem](raw)
	if err != nil {
		return nil, fmt.Errorf("decode comments: %w", err)
	}
	out := make([]core.IssueComment, len(items))
	for i, it := range items {
		out[i] = core.IssueComment{
			ID:        it.ID,
			Issue:     core.IssueOfURL(it.IssueURL),
			UserLogin: it.User.Login,
			UserType:  it.User.Type,
			CreatedAt: it.CreatedAt,
			UpdatedAt: it.UpdatedAt,
			Body:      it.Body,
		}
	}
	return out, nil
}

type ghIssueEvent struct {
	Event     string `json:"event"`
	CreatedAt string `json:"created_at"`
	Label     struct {
		Name string `json:"name"`
	} `json:"label"`
}

func (c *ghClient) issueEvents(slug string, issueNum int) ([]ghIssueEvent, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/issues/"+strconv.Itoa(issueNum)+"/events?per_page=100", nil, true)
	if err != nil {
		return nil, err
	}
	return decodePaginatedArrays[ghIssueEvent](raw)
}

// collaboratorPermission returns the role, because the field permission says write for a maintainer.
func (c *ghClient) collaboratorPermission(slug, login string) (string, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return "", err
	}
	endpoint := "repos/" + owner + "/" + repo + "/collaborators/" + url.PathEscape(login) + "/permission"
	raw, err := c.api("GET", endpoint, nil, false)
	if err != nil {
		return "", err
	}
	var resp struct {
		RoleName string `json:"role_name"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("decode permission: %w", err)
	}
	if resp.RoleName == "" {
		return "", fmt.Errorf("GitHub did not say the role of %s", login)
	}
	return resp.RoleName, nil
}

func (c *ghClient) isApproved(slug, fullSHA string, issues []int, since string, agentLogins []string) (string, error) {
	for _, n := range issues {
		comments, err := c.issueComments(slug, n)
		if err != nil {
			return "", err
		}
		for _, cm := range comments {
			if !core.IsApprovalCandidate(cm, fullSHA, since, agentLogins) {
				continue
			}
			perm, err := c.collaboratorPermission(slug, cm.UserLogin)
			if err != nil {
				continue
			}
			if core.CanApprovePermission(perm) {
				return cm.UserLogin, nil
			}
		}
	}
	return "", nil
}

type ghWorkflowRun struct {
	ID           int64  `json:"id"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	RunAttempt   int    `json:"run_attempt"`
	RunStartedAt string `json:"run_started_at"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	HeadSHA      string `json:"head_sha"`
	HeadBranch   string `json:"head_branch"`
}

func (c *ghClient) listWorkflowRuns(slug, workflow string, params url.Values) ([]ghWorkflowRun, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	endpoint := "repos/" + owner + "/" + repo + "/actions/workflows/" + url.PathEscape(workflow) + "/runs"
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	raw, err := c.api("GET", endpoint, nil, false)
	if err != nil {
		return nil, err
	}
	var resp struct {
		WorkflowRuns []ghWorkflowRun `json:"workflow_runs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode workflow runs: %w", err)
	}
	return resp.WorkflowRuns, nil
}

func (c *ghClient) greenRunsCount(slug, sha string) int {
	var conclusions []string
	for _, wf := range []string{"tbd-queue.yaml", "tbd-trunk.yaml"} {
		q := url.Values{}
		q.Set("head_sha", sha)
		q.Set("per_page", "100")
		runs, err := c.listWorkflowRuns(slug, wf, q)
		if err != nil {
			continue
		}
		for _, r := range runs {
			conclusions = append(conclusions, r.Conclusion)
		}
	}
	return core.CountSuccessRuns(conclusions)
}

// newestQueueRun returns the newest tbd-queue run of one commit in the queue. Without a run its ID is 0.
func (c *ghClient) newestQueueRun(slug, branch, sha string) (ghWorkflowRun, error) {
	q := url.Values{}
	q.Set("branch", branch)
	q.Set("head_sha", sha)
	q.Set("per_page", "1")
	runs, err := c.listWorkflowRuns(slug, "tbd-queue.yaml", q)
	if err != nil || len(runs) == 0 {
		return ghWorkflowRun{}, err
	}
	return c.getWorkflowRun(slug, runs[0].ID)
}

func (c *ghClient) getWorkflowRun(slug string, runID int64) (ghWorkflowRun, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return ghWorkflowRun{}, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/actions/runs/"+strconv.FormatInt(runID, 10), nil, false)
	if err != nil {
		return ghWorkflowRun{}, err
	}
	var r ghWorkflowRun
	if err := json.Unmarshal(raw, &r); err != nil {
		return ghWorkflowRun{}, err
	}
	return r, nil
}

func (c *ghClient) getWorkflowRunAttempt(slug string, runID int64, attempt int) (ghWorkflowRun, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return ghWorkflowRun{}, err
	}
	endpoint := "repos/" + owner + "/" + repo + "/actions/runs/" + strconv.FormatInt(runID, 10) + "/attempts/" + strconv.Itoa(attempt)
	raw, err := c.api("GET", endpoint, nil, false)
	if err != nil {
		return ghWorkflowRun{}, err
	}
	var r ghWorkflowRun
	if err := json.Unmarshal(raw, &r); err != nil {
		return ghWorkflowRun{}, err
	}
	return r, nil
}

type ghJob struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	Steps      []struct {
		Name       string `json:"name"`
		Conclusion string `json:"conclusion"`
	} `json:"steps"`
}

func (j ghJob) workflowJob() core.WorkflowJob {
	wj := core.WorkflowJob{ID: j.ID, Name: j.Name, Steps: make([]core.JobStep, len(j.Steps))}
	for i, s := range j.Steps {
		wj.Steps[i] = core.JobStep{Name: s.Name, Conclusion: s.Conclusion}
	}
	return wj
}

func (c *ghClient) listAttemptJobs(slug string, runID int64, attempt int) ([]core.WorkflowJob, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	endpoint := "repos/" + owner + "/" + repo + "/actions/runs/" + strconv.FormatInt(runID, 10) + "/attempts/" + strconv.Itoa(attempt) + "/jobs?per_page=100"
	raw, err := c.api("GET", endpoint, nil, true)
	if err != nil {
		return nil, err
	}
	jobs, err := decodeJobPages(raw)
	if err != nil {
		return nil, err
	}
	out := make([]core.WorkflowJob, len(jobs))
	for i, j := range jobs {
		out[i] = j.workflowJob()
	}
	return out, nil
}

func decodeJobPages(raw []byte) ([]ghJob, error) {
	pages, err := decodePaginatedObjects[struct {
		Jobs []ghJob `json:"jobs"`
	}](raw)
	var jobs []ghJob
	for _, p := range pages {
		jobs = append(jobs, p.Jobs...)
	}
	return jobs, err
}

// failedRun reads one attempt: approve-requeue can start the next one at any time.
func (c *ghClient) failedRun(slug string, runID int64, attempt int) core.FailedRun {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return core.FailedRun{Unread: []string{err.Error()}}
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/actions/runs/"+strconv.FormatInt(runID, 10)+"/attempts/"+strconv.Itoa(attempt)+"/jobs?per_page=100", nil, true)
	if err != nil {
		return core.FailedRun{Unread: []string{err.Error()}}
	}
	jobs, err := decodeJobPages(raw)
	if err != nil {
		return core.FailedRun{Unread: []string{fmt.Sprintf("decode jobs: %v", err)}}
	}
	var failed core.FailedRun
	for _, j := range jobs {
		j.Name = core.StripTerminalControls(j.Name)
		failed.Jobs = append(failed.Jobs, j.workflowJob())
		if !core.IsFailedJobConclusion(j.Conclusion) {
			continue
		}
		log, err := c.jobLog("repos/" + owner + "/" + repo + "/actions/jobs/" + strconv.FormatInt(j.ID, 10) + "/logs")
		if err != nil {
			failed.Unread = append(failed.Unread, fmt.Sprintf("%s: %v", j.Name, err))
			continue
		}
		failed.Logs = append(failed.Logs, core.JobLog{Job: j.Name, Text: core.StripJobLogPrefix(core.StripTerminalControls(string(log)))})
	}
	return failed
}

// jobLog asks gh 2.97 or later to pass a log's colour codes through; an older gh has no such flag and always does.
func (c *ghClient) jobLog(endpoint string) ([]byte, error) {
	log, err := c.api("GET", endpoint, nil, false, "--allow-escape-sequences")
	var apiErr *ghAPIError
	if errors.As(err, &apiErr) && apiErr.reason == core.GHUnknownFlag {
		return c.api("GET", endpoint, nil, false)
	}
	return log, err
}

func (c *ghClient) dispatchWorkflow(slug, workflow, ref string) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	endpoint := "repos/" + owner + "/" + repo + "/actions/workflows/" + url.PathEscape(workflow) + "/dispatches"
	_, err = c.api("POST", endpoint, map[string]string{"ref": ref}, false)
	return err
}

func (c *ghClient) rerunFailedJobs(slug string, runID int64) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("POST", "repos/"+owner+"/"+repo+"/actions/runs/"+strconv.FormatInt(runID, 10)+"/rerun-failed-jobs", nil, false)
	return err
}

// rerunJob runs one job again, and the jobs that need it.
func (c *ghClient) rerunJob(slug string, jobID int64) error {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return err
	}
	_, err = c.api("POST", "repos/"+owner+"/"+repo+"/actions/jobs/"+strconv.FormatInt(jobID, 10)+"/rerun", nil, false)
	return err
}

func (c *ghClient) listCheckRuns(slug, sha, checkName string, appID int64) ([]core.CheckRun, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("check_name", checkName)
	q.Set("app_id", strconv.FormatInt(appID, 10))
	q.Set("filter", "latest")
	q.Set("per_page", "100")
	endpoint := "repos/" + owner + "/" + repo + "/commits/" + url.PathEscape(sha) + "/check-runs?" + q.Encode()
	raw, err := c.api("GET", endpoint, nil, false)
	if err != nil {
		return nil, err
	}
	var resp struct {
		CheckRuns []struct {
			ID         int64  `json:"id"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			App        struct {
				ID int64 `json:"id"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make([]core.CheckRun, len(resp.CheckRuns))
	for i, r := range resp.CheckRuns {
		out[i] = core.CheckRun{ID: r.ID, AppID: r.App.ID, Status: r.Status, Conclusion: r.Conclusion}
	}
	return out, nil
}

type ghMatchingRef struct {
	Ref    string `json:"ref"`
	Object struct {
		SHA string `json:"sha"`
	} `json:"object"`
}

func (c *ghClient) matchingHeadRefs(slug, prefix string) ([]ghMatchingRef, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	esc, err := escapeRefSegments(prefix)
	if err != nil {
		return nil, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/git/matching-refs/heads/"+esc, nil, false)
	if err != nil {
		return nil, err
	}
	var out []ghMatchingRef
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *ghClient) compareStatus(slug, base, head string) string {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return ""
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/compare/"+url.PathEscape(base)+"..."+url.PathEscape(head), nil, false)
	if err != nil {
		return ""
	}
	var resp struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}
	return resp.Status
}

type ghPullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Head   struct {
		Ref string `json:"ref"`
	} `json:"head"`
}

func (c *ghClient) listOpenPRs(slug string) ([]ghPullRequest, error) {
	owner, repo, err := splitRepoSlug(slug)
	if err != nil {
		return nil, err
	}
	raw, err := c.api("GET", "repos/"+owner+"/"+repo+"/pulls?state=open&per_page=100", nil, true)
	if err != nil {
		return nil, err
	}
	return decodePaginatedArrays[ghPullRequest](raw)
}

func writeGitHubOutput(pairs map[string]string) error {
	path := os.Getenv("GITHUB_OUTPUT")
	if path == "" || len(pairs) == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // GITHUB_OUTPUT is set by the Actions runner
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.WriteString(f, core.FormatGitHubOutput(pairs))
	return err
}
