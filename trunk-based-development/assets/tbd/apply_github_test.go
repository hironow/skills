package main

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// rulesetsGH gives only the first page of its rulesets to a caller that does not ask for all of them, as GitHub does.
var rulesetsGH = newFakeGH("rulesets", func(c ghCall) {
	body, _ := io.ReadAll(os.Stdin)
	path, _, _ := strings.Cut(c.endpoint(), "?")
	switch {
	case path == "repos/owner/repo":
		fmt.Print(`{"default_branch":"main","has_issues":true,"has_pull_requests":false}`)
	case strings.HasSuffix(path, "/rulesets") && len(body) == 0:
		fmt.Print(c.read("page 1"))
		if slices.Contains(c.args, "--paginate") {
			fmt.Print(c.read("page 2"))
		}
	case strings.HasSuffix(path, "/rulesets"):
		c.add("sent", string(body))
		fmt.Print("{}")
	case slices.Contains(c.args, "PUT"):
		c.add("updated", path+"\n")
		fmt.Print("{}")
	default:
		fmt.Print("{}")
	}
})

// settingsGH shows the same settings whatever it is told, and refuses a change of the setting that the test names.
var settingsGH = newFakeGH("settings", func(c ghCall) {
	body, _ := io.ReadAll(os.Stdin)
	if refused := c.read("refused"); refused != "" && strings.Contains(string(body), refused) {
		c.fail("gh: Not Found (HTTP 404)")
	}
	fmt.Print(c.read("settings"))
})

func TestDisablePullRequestsSaysWhatIsLeftToDo(t *testing.T) {
	t.Parallel()
	const on, off = `{"has_pull_requests":true}`, `{"has_pull_requests":false}`
	const byHand = "Settings > General > Features で「Pull requests」を無効にする"
	const lookLater = "「Pull requests」を無効にするよう GitHub に頼み、受け付けられた。反映されたかを、後で Settings > General > Features で確かめる"
	for name, tc := range map[string]struct {
		settings, refused, want string
	}{
		"they are off":               {settings: off},
		"they were off before":       {settings: off, refused: "has_pull_requests"},
		"GitHub refuses a change":    {settings: on, refused: "has_pull_requests", want: byHand},
		"GitHub shows a change late": {settings: on, want: lookLater},
		"GitHub refuses the policy":  {settings: on, refused: "pull_request_creation_policy", want: lookLater},
	} {
		dir := settingsGH.install(t)
		writeFile(t, filepath.Join(dir, "settings"), tc.settings, 0o600)
		writeFile(t, filepath.Join(dir, "refused"), tc.refused, 0o600)
		gh := newGHClient()
		gh.bin = filepath.Join(dir, ghFileName())
		if got := disablePullRequests(gh, "owner/repo", 0); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

type sentRuleset struct {
	Name, Target, Enforcement string
	Conditions                struct {
		RefName struct{ Include, Exclude []string } `json:"ref_name"`
	}
	Rules []struct {
		Type       string
		Parameters struct {
			Checks []struct {
				Context       string
				IntegrationID int64 `json:"integration_id"`
			} `json:"required_status_checks"`
		}
	}
	Bypass []any `json:"bypass_actors"`
}

// sentRulesets returns the new rulesets that tbd apply-github sends to a GitHub that has those on the two pages, and the
// ones there that it changes.
func sentRulesets(t *testing.T, page1, page2 string) (created []sentRuleset, updated string) {
	t.Helper()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	ghDir := rulesetsGH.install(t)
	writeFile(t, filepath.Join(ghDir, "page 1"), page1, 0o600)
	writeFile(t, filepath.Join(ghDir, "page 2"), page2, 0o600)
	t.Setenv("PATH", pathWith(ghDir))
	withCWD(t, repo)

	var out, errOut bytes.Buffer
	if rc := runApplyGitHub([]string{"owner/repo"}, &out, &errOut); rc != core.ExitOK {
		t.Fatalf("rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}
	raw, err := os.ReadFile(filepath.Join(ghDir, "sent"))
	if err != nil {
		t.Fatalf("no ruleset was sent: %v\n%s", err, errOut.String())
	}
	created, err = decodePaginatedObjects[sentRuleset](raw)
	if err != nil {
		t.Fatal(err)
	}
	return created, ghCall{dir: ghDir}.read("updated")
}

func TestApplyGitHubChangesItsRulesetOnALaterPage(t *testing.T) {
	const ofOrg = `[{"id":1,"name":"one of the organisation","source_type":"Organization"}]`
	created, updated := sentRulesets(t, ofOrg, `[{"id":7,"name":"tbd-trunk","source_type":"Repository"}]`)
	if slices.ContainsFunc(created, func(rs sentRuleset) bool { return rs.Name == "tbd-trunk" }) || updated != "repos/owner/repo/rulesets/7\n" {
		t.Errorf("created %+v, updated %q", created, updated)
	}
}

func TestApplyGitHubPinsTheVerifyCheckToGitHubActions(t *testing.T) {
	rulesets, _ := sentRulesets(t, "[]", "")
	for _, rs := range rulesets {
		for _, rule := range rs.Rules {
			if rs.Name != "tbd-trunk" || rule.Type != "required_status_checks" {
				continue
			}
			checks := rule.Parameters.Checks
			if len(checks) != 1 || checks[0].Context != core.VerifyCheckContext || checks[0].IntegrationID != core.GitHubActionsAppID {
				t.Fatalf("required checks = %+v, want only %s from app %d", checks, core.VerifyCheckContext, core.GitHubActionsAppID)
			}
			return
		}
	}
	t.Fatalf("no required check in the tbd-trunk ruleset: %+v", rulesets)
}

func TestApplyGitHubLetsNobodyDeleteOrRewindTheLine(t *testing.T) {
	refused := map[string]bool{}
	rulesets, _ := sentRulesets(t, "[]", "")
	for _, rs := range rulesets {
		if rs.Target != "branch" || rs.Enforcement != "active" || len(rs.Bypass) != 0 || !slices.Contains(rs.Conditions.RefName.Include, testLineRef) {
			continue
		}
		for _, rule := range rs.Rules {
			refused[rule.Type] = true
		}
	}
	if want := map[string]bool{"deletion": true, "non_fast_forward": true}; !maps.Equal(refused, want) {
		t.Errorf("GitHub refuses %v on %s, want %v", refused, testLineRef, want)
	}
}
