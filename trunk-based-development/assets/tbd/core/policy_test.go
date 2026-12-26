package core

import (
	"slices"
	"strings"
	"testing"
)

func TestIssuesOfAndApprovalSHA(t *testing.T) {
	msg := "fix: something #12 and (#3) not owner/repo#99 or foo#44\nCloses #12\n"
	if got := IssuesOf(msg); !slices.Equal(got, []int{3, 12}) {
		t.Fatalf("IssuesOf = %v, want [3 12]", got)
	}
	for body, want := range map[string]string{
		"/tbd approve abcdef1234567":                        "abcdef1234567",
		"/tbd approve abcdef1234567\r\n":                    "abcdef1234567",
		"\r\n  /tbd  approve   abcdef1234567! ":             "abcdef1234567",
		"/tbd approve abcdef1234567\r\n\r\nI read the diff": "abcdef1234567",
		"/tbd approve abcdef1extra":                         "",
		"not first /tbd approve abcdef1":                    "",
		"I read the diff\n/tbd approve abcdef1":             "",
		"/tbd\napprove abcdef1":                             "",
		"/tbd approve\nabcdef1":                             "",
		"/tbd\u3000approve abcdef1":                         "",
	} {
		if got := ApprovalSHA(body); got != want {
			t.Errorf("ApprovalSHA(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestCheckCommitMsg(t *testing.T) {
	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1)})
	if res := CheckCommitMsg("fix: ok #1\n# comment\n", false, cfg.IssuePatternRe); !res.OK {
		t.Fatalf("unexpected fail: %v", res.Errors)
	}
	if res := CheckCommitMsg("fix: missing assisted #1\n", true, cfg.IssuePatternRe); res.OK {
		t.Fatal("expected agent commit without Assisted-by to fail")
	}
	if res := CheckCommitMsg("fix: ok #1\nAssisted-by: AI\nReviewed-by: Human\n", true, cfg.IssuePatternRe); res.OK {
		t.Fatal("expected agent commit with Reviewed-by to fail")
	}
	if res := CheckCommitMsg("fix: ok #1\nAssisted-by: AI\nReviewed-by: <名前> <メール>\n", true, cfg.IssuePatternRe); res.OK {
		t.Fatal("expected agent commit with placeholder Reviewed-by to fail")
	}
	if res := CheckCommitMsg("fix: ok #1\nAssisted-by: AI\nTBD-Large-Change: reason\n", true, cfg.IssuePatternRe); res.OK {
		t.Fatal("expected agent commit with TBD-Large-Change to fail")
	}
	if res := CheckCommitMsg("fix: ok owner/other#1\nAssisted-by: AI\n", true, cfg.IssuePatternRe); res.OK {
		t.Fatal("expected cross-repo issue ref to be rejected")
	}
	if res := CheckCommitMsg("Reapply \"fix: bad\"\n\nThis reverts commit abcdef1234567.\n", true, cfg.IssuePatternRe); !res.OK {
		t.Fatalf("a revert of a revert is refused: %v", res.Errors)
	}
	if res := CheckCommitMsg("Revert \"fix: bad\"\n\nThis reverts commit abcdef1234567.\n", true, cfg.IssuePatternRe); !res.OK {
		t.Fatalf("expected Revert to skip Assisted-by and issue: %v", res.Errors)
	}
}

func TestCheckCommitsPolicies(t *testing.T) {
	cfg := mustCompile(t, RawConfig{
		SchemaVersion: intPtr(1),
		Limits:        &RawLimitsConfig{MaxLines: intPtr(10), MaxFiles: intPtr(2)},
	})
	baseCfg := mustCompile(t, RawConfig{
		SchemaVersion: intPtr(1),
		Policy:        &RawPolicyConfig{SensitivePaths: []string{`^secret/`}},
	})
	sha := "1234567890abcdef1234567890abcdef12345678"

	t.Run("large change and sensitive union await approval", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg: cfg,
			BaseCfg:    baseCfg,
			Commits: []CommitRecord{{
				SHA:          sha,
				Parents:      []string{"parent"},
				Subject:      "feat: big #42",
				Body:         "feat: big #42\n",
				Numstat:      []NumstatEntry{{Path: "secret/a.txt", Added: 8, Deleted: 5}, {Path: "old.txt", Added: 0, Deleted: 100}},
				ChangedFiles: []string{"secret/a.txt", ".tbd/quarantine"},
			}},
		})
		if res.ExitCode != ExitAwaiting {
			t.Fatalf("exit=%d, want %d; lines=%v", res.ExitCode, ExitAwaiting, res.Lines)
		}
		if !slices.Equal(res.NeedsApproval, []string{"TBD-NEEDS-APPROVAL " + sha + " 42"}) {
			t.Fatalf("NeedsApproval=%v", res.NeedsApproval)
		}
		wantReasons := []string{
			"TBD-APPROVAL-REASON " + sha + " approval-quarantine",
			"TBD-APPROVAL-REASON " + sha + " approval-sensitive-path",
			"TBD-APPROVAL-REASON " + sha + " approval-size",
		}
		if !slices.Equal(res.Reasons, wantReasons) {
			t.Fatalf("Reasons=%v, want %v", res.Reasons, wantReasons)
		}
	})

	t.Run("defer turns approval into OK", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg:    cfg,
			DeferApproval: true,
			Commits: []CommitRecord{{
				SHA:          sha,
				Parents:      []string{"parent"},
				Subject:      "feat: big #42",
				Body:         "feat: big #42\n",
				Numstat:      []NumstatEntry{{Path: "a.go", Added: 20}},
				ChangedFiles: []string{"a.go"},
			}},
		})
		if res.ExitCode != ExitOK {
			t.Fatalf("exit=%d, want 0", res.ExitCode)
		}
	})

	t.Run("delete-only commit ignores deleted lines in size", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg: cfg,
			Commits: []CommitRecord{{
				SHA:          sha,
				Parents:      []string{"parent"},
				Subject:      "chore: drop old #5",
				Body:         "chore: drop old #5\n",
				Numstat:      []NumstatEntry{{Path: "old.go", Added: 0, Deleted: 500}},
				ChangedFiles: []string{"old.go"},
			}},
		})
		if res.ExitCode != ExitOK {
			t.Fatalf("exit=%d, want 0; lines=%v", res.ExitCode, res.Lines)
		}
	})

	t.Run("invalid base config protects all paths", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg:        cfg,
			BaseConfigInvalid: true,
			Commits: []CommitRecord{{
				SHA:          sha,
				Parents:      []string{"parent"},
				Subject:      "fix: tiny #7",
				Body:         "fix: tiny #7\n",
				ChangedFiles: []string{"normal.txt"},
			}},
		})
		if res.ExitCode != ExitAwaiting {
			t.Fatalf("exit=%d, want awaiting", res.ExitCode)
		}
	})

	t.Run("test skip without trailer is hard fail", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg: cfg,
			Commits: []CommitRecord{{
				SHA:            sha,
				Parents:        []string{"parent"},
				Subject:        "test: mute #9",
				Body:           "test: mute #9\n",
				ChangedFiles:   []string{"foo_test.go"},
				AddedTestLines: []string{"\tt.Skip(\"flaky\")"},
			}},
		})
		if res.ExitCode != ExitViolation {
			t.Fatalf("exit=%d, want 1", res.ExitCode)
		}
	})

	t.Run("genuine revert bypasses size and issue", func(t *testing.T) {
		res := CheckCommits(CheckCommitsInput{
			CurrentCfg: cfg,
			Commits: []CommitRecord{{
				SHA:             sha,
				Parents:         []string{"parent"},
				Subject:         "Revert \"bad\"",
				Body:            "Revert \"bad\"\n\nThis reverts commit abcdef1234567.\n",
				IsGenuineRevert: true,
				Numstat:         []NumstatEntry{{Path: ".github/workflows/ci.yaml", Added: 100}},
				ChangedFiles:    []string{".github/workflows/ci.yaml"},
			}},
		})
		if res.ExitCode != ExitOK {
			t.Fatalf("exit=%d, want 0", res.ExitCode)
		}
	})
}

func TestEvalRedGateAndPrePushClassify(t *testing.T) {
	if res := EvalRedGate([]int{10}, []CommitRecord{{SHA: "abcdef1", Subject: "fix: #100", Body: "fix: #100"}}); res.OK {
		t.Fatal("expected #100 not to match #10")
	}
	if res := EvalRedGate([]int{10}, []CommitRecord{{SHA: "abcdef1", Subject: "fix: #10", Body: "fix: #10"}}); !res.OK {
		t.Fatalf("expected #10 to pass: %s", res.Message)
	}
	if res := EvalRedGate([]int{10}, []CommitRecord{{SHA: "abcdef1", Subject: "Revert x", Body: "Revert x"}}); res.OK {
		t.Fatal("expected a commit that only says Revert to be refused")
	}
	if res := EvalRedGate([]int{10}, []CommitRecord{{SHA: "abcdef1", Subject: "Revert x", Body: "Revert x", IsGenuineRevert: true}}); !res.OK {
		t.Fatalf("expected a genuine revert to pass: %s", res.Message)
	}

	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Mode: strPtr("queue")})
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/main"}, false, false); d.Action != PrePushReject {
		t.Fatalf("expected direct main push rejected in queue mode, got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/queue/abc"}, false, false); d.Action != PrePushCheck || !d.DeferApproval {
		t.Fatalf("expected queue push to check with defer, got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: ZeroSHA, RemoteRef: "refs/heads/queue/abc"}, false, false); d.Action != PrePushSkip {
		t.Fatalf("expected queue delete to skip, got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/release/1.0"}, false, false); d.Action != PrePushReject {
		t.Fatalf("expected release push rejected without flag, got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/release/1.0"}, false, true); d.Action != PrePushSkip {
		t.Fatalf("expected release push allowed with flag, got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/queue/line"}, false, false); d.Action != PrePushSkip {
		t.Errorf("the line of the queue: got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: ZeroSHA, RemoteRef: "refs/heads/queue/line"}, false, false); d.Action != PrePushReject {
		t.Errorf("deleting the line of the queue: got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: LastGreenRef}, false, false); d.Action != PrePushReject {
		t.Errorf("last-green: got %+v", d)
	}
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: "refs/heads/feat/x"}, false, false); d.Action != PrePushReject || !strings.Contains(d.Reason, "feat/x") {
		t.Fatalf("expected stray branch rejected, got %+v", d)
	}
}

func TestHasReviewedByPlaceholders(t *testing.T) {
	for _, msg := range []string{
		"Reviewed-by: <名前> <メール>\n",
		"Reviewed-by: Name <email>\n",
		"Reviewed-by:   \n",
	} {
		if HasReviewedBy(msg) {
			t.Fatalf("expected placeholder rejected: %q", msg)
		}
	}
	for _, msg := range []string{
		"Reviewed-by: Dev <dev@example.invalid>\n",
		"Reviewed-by: Human\n",
		"Reviewed-by: A <a@b>\n",
	} {
		if !HasReviewedBy(msg) {
			t.Fatalf("expected valid trailer accepted: %q", msg)
		}
	}
	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1)})
	res := CheckCommits(CheckCommitsInput{
		CurrentCfg: cfg,
		Commits: []CommitRecord{{
			SHA:          "1234567890abcdef1234567890abcdef12345678",
			Parents:      []string{"parent"},
			Subject:      "ci: edit #1",
			Body:         "ci: edit #1\n\nReviewed-by: <名前> <メール>\n",
			ChangedFiles: []string{".github/workflows/ci.yaml"},
		}},
	})
	if res.ExitCode != ExitAwaiting {
		t.Fatalf("expected placeholder Reviewed-by to await approval, got %d (%v)", res.ExitCode, res.Lines)
	}
}

func TestIsValidReleaseTag(t *testing.T) {
	for _, ver := range []string{"v0", "v9", "v0.1.0", "v12.3.4-rc.1"} {
		if !IsValidReleaseTag(ver) {
			t.Fatalf("expected valid release tag: %q", ver)
		}
	}
	for _, ver := range []string{"", "v", "v/", "v:", "vfoo", "V1.0.0", "1.0.0", "v１"} {
		if IsValidReleaseTag(ver) {
			t.Fatalf("expected invalid release tag: %q", ver)
		}
	}
}

func TestWhoMayApprove(t *testing.T) {
	for role, want := range map[string]bool{"admin": true, "maintain": true, "write": false, "triage": false, "": false} {
		if got := CanApprovePermission(role); got != want {
			t.Errorf("role %q: got %v", role, got)
		}
	}
}

func TestACommitDoesNotTakeItsAuthorOffTheListOfAgents(t *testing.T) {
	listing := func(login string) *Config { return &Config{Policy: PolicyConfig{AgentLogins: []string{login}}} }
	in := CheckCommitsInput{CurrentCfg: listing("now"), BaseCfg: listing("before"), Commits: []CommitRecord{{CommitCfg: listing("between")}, {}}}
	if got := in.AgentLogins(); !slices.Equal(got, []string{"now", "before", "between"}) {
		t.Errorf("got %v", got)
	}
}

func TestHasTrailerNeedsAValue(t *testing.T) {
	for msg, want := range map[string]bool{"x\n\nReviewed-by: a\r\n": true, "x\n\nReviewed-by:  \n": false, "x\n\nReviewed-by:": false} {
		if got := HasTrailer("Reviewed-by", msg); got != want {
			t.Errorf("%q: got %v", msg, got)
		}
	}
}

func TestRevertTargets(t *testing.T) {
	const body = "This reverts commit aaaaaaa.\nThis reverts commit bbbbbbb.\n"
	for subject, want := range map[string][]string{
		`Revert "x"`:    {"aaaaaaa", "bbbbbbb"},
		`Reapply "x"`:   {"aaaaaaa", "bbbbbbb"},
		"fix: Revert x": nil,
	} {
		if got := RevertTargets(subject, body); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", subject, got, want)
		}
	}
	if got := RevertTargets(`Revert "x"`, "no commit named"); len(got) != 0 {
		t.Errorf("without a commit: got %q", got)
	}
}

func TestParseRepoSlug(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:owner/repo.git\n": "owner/repo",
		"https://github.com/owner/repo":   "owner/repo",
		"https://github.com/owner/.git":   "",
		"/srv/git/repo.git":               "",
	} {
		if got := ParseRepoSlug(url); got != want {
			t.Errorf("%q: got %q, want %q", url, got, want)
		}
	}
}

func TestCheckCommitsOneRuleAtATime(t *testing.T) {
	const issue = "feat: x #1\n"
	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{MaxLines: intPtr(10), MaxFiles: intPtr(2)}, Policy: &RawPolicyConfig{SkipPatterns: []string{"MUTED"}}})
	big := []NumstatEntry{{Path: "a.go", Added: 11}}
	for _, tc := range []struct {
		name       string
		commit     CommitRecord
		want       int
		wantReason string
	}{
		{name: "a person's commit without an issue", commit: CommitRecord{Body: "feat: x"}, want: ExitViolation},
		{name: "the bot's commit without an issue", commit: CommitRecord{Body: "chore: x", AuthorEmail: BotUserEmail}, want: ExitOK},
		{name: "exactly the limits", commit: CommitRecord{Body: issue, Numstat: []NumstatEntry{{Path: "a.go", Added: 5}, {Path: "b.go", Added: 4, Deleted: 1}}}, want: ExitOK},
		{name: "a line too many", commit: CommitRecord{Body: issue, Numstat: big}, want: ExitAwaiting, wantReason: "approval-size"},
		{name: "a file too many", commit: CommitRecord{Body: issue, Numstat: []NumstatEntry{{Path: "a", Added: 1}, {Path: "b", Added: 1}, {Path: "c", Added: 1}}}, want: ExitAwaiting, wantReason: "approval-size"},
		{name: "a binary file", commit: CommitRecord{Body: issue, Numstat: []NumstatEntry{{Path: "a.png", Added: 99, Binary: true}}}, want: ExitOK},
		{name: "a lock file", commit: CommitRecord{Body: issue, Numstat: []NumstatEntry{{Path: "go.sum", Added: 99}}}, want: ExitOK},
		{name: "a person allows the size", commit: CommitRecord{Body: issue + "\nTBD-Large-Change: a move\n", Numstat: big}, want: ExitOK},
		{name: "an agent allows the size", commit: CommitRecord{Body: issue + "\nTBD-Large-Change: a move\nAssisted-by: agent\n", Numstat: big}, want: ExitAwaiting, wantReason: "approval-size"},
		{name: "a person reviewed the agent's size", commit: CommitRecord{Body: issue + "\nTBD-Large-Change: a move\nAssisted-by: agent\nReviewed-by: Alice <alice@example.com>\n", Numstat: big}, want: ExitOK},
		{name: "a skip outside the tests", commit: CommitRecord{Body: issue, ChangedFiles: []string{"a.go"}, AddedTestLines: []string{"MUTED"}}, want: ExitOK},
		{name: "a skip in a test", commit: CommitRecord{Body: issue, ChangedFiles: []string{"a_test.go"}, AddedTestLines: []string{"MUTED"}}, want: ExitViolation},
		{name: "a deleted test", commit: CommitRecord{Body: issue, ChangedFiles: []string{"a_test.go"}, DeletedFiles: []string{"a_test.go"}}, want: ExitViolation},
		{name: "a deleted test with a reason", commit: CommitRecord{Body: issue + "\nTBD-Test-Change: replaced\n", ChangedFiles: []string{"a_test.go"}, DeletedFiles: []string{"a_test.go"}}, want: ExitOK},
		{name: "a changed test and a deleted file that is none", commit: CommitRecord{Body: issue, ChangedFiles: []string{"a_test.go", "b.go"}, DeletedFiles: []string{"b.go"}}, want: ExitOK},
		{name: "only the quarantine", commit: CommitRecord{Body: issue, ChangedFiles: []string{".tbd/quarantine"}}, want: ExitAwaiting, wantReason: "approval-quarantine"},
		{name: "only a workflow", commit: CommitRecord{Body: issue, ChangedFiles: []string{".github/workflows/a.yaml"}}, want: ExitAwaiting, wantReason: "approval-sensitive-path"},
	} {
		tc.commit.SHA, tc.commit.Subject, tc.commit.Parents = "abcdef1234567", "feat: x", []string{"p"}
		got := CheckCommits(CheckCommitsInput{CurrentCfg: cfg, Commits: []CommitRecord{tc.commit}})
		if got.ExitCode != tc.want {
			t.Errorf("%s: exit %d, want %d: %q", tc.name, got.ExitCode, tc.want, got.Lines)
		}
		var want []string
		if tc.wantReason != "" {
			want = []string{"TBD-APPROVAL-REASON abcdef1234567 " + tc.wantReason}
		}
		if !slices.Equal(got.Reasons, want) {
			t.Errorf("%s: got %q, want %q", tc.name, got.Reasons, want)
		}
	}
}

func TestCommitsWithoutASignature(t *testing.T) {
	const missing = "git rebase --no-ff --gpg-sign origin/main"
	requiring := func(set *bool) *Config {
		return mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{RequireSignedCommits: set}})
	}
	silent, off, on := requiring(nil), requiring(new(false)), requiring(new(true))
	for _, tc := range []struct {
		name      string
		now, base *Config
		commit    CommitRecord
		refused   bool
	}{
		{"the repository does not say anything", silent, silent, CommitRecord{}, false},
		{"the repository does not ask for one", off, off, CommitRecord{}, false},
		{"the repository asks for one", on, on, CommitRecord{}, true},
		{"the change brings the setting", on, silent, CommitRecord{}, true},
		{"the change takes the setting away", off, on, CommitRecord{}, true},
		{"it has one", on, on, CommitRecord{Signed: true}, false},
		{"a person reverts", on, on, CommitRecord{IsGenuineRevert: true}, true},
		{"a person reverts with a signature", on, on, CommitRecord{IsGenuineRevert: true, Signed: true}, false},
		{"tbd reverts", on, nil, CommitRecord{AuthorEmail: BotUserEmail, IsGenuineRevert: true}, false},
		{"another commit in the name of the bot", on, on, CommitRecord{AuthorEmail: BotUserEmail}, true},
	} {
		tc.commit.SHA, tc.commit.Subject, tc.commit.Body, tc.commit.Parents = "abcdef1234567", "feat: x", "feat: x #1", []string{"p"}
		got := CheckCommits(CheckCommitsInput{CurrentCfg: tc.now, BaseCfg: tc.base, Commits: []CommitRecord{tc.commit}})
		if said := strings.Contains(strings.Join(got.Lines, "\n"), missing); (got.ExitCode == ExitViolation) != tc.refused || said != tc.refused {
			t.Errorf("%s: exit %d, want it refused: %v\n%q", tc.name, got.ExitCode, tc.refused, got.Lines)
		}
	}
}

func TestHasSignature(t *testing.T) {
	const header = "tree 1\nparent 2\nauthor a <a@example.com> 1 +0000\ncommitter a <a@example.com> 1 +0000\n"
	const signature = " -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n"
	for name, tc := range map[string]struct {
		commit string
		want   bool
	}{
		"none":                         {header + "\nfeat: x\n", false},
		"one":                          {header + "gpgsig" + signature + "\nfeat: x\n", true},
		"in a repository with SHA-256": {header + "gpgsig-sha256" + signature + "\nfeat: x\n", true},
		"an empty one":                 {header + "gpgsig \n\nfeat: x\n", false},
		"only in the message":          {header + "\nfeat: x\n\ngpgsig" + signature, false},
		"another header":               {header + "gpgsigner x\n x gpgsig" + signature + "\nfeat: x\n", false},
	} {
		if got := HasSignature(tc.commit); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestACommitThatNeedsAPersonNamesAnIssue(t *testing.T) {
	const missing = "✗ abcdef1: issue 参照（#123）が必要"
	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{MaxLines: intPtr(10)}})
	otherIDs := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{IssuePattern: strPtr("TASK-[0-9]+")}})
	workflow := []string{".github/workflows/a.yaml"}
	for _, tc := range []struct {
		name    string
		cfg     *Config
		commit  CommitRecord
		refused bool
	}{
		{"the bot changes a protected path", cfg, CommitRecord{Body: "chore: x", AuthorEmail: BotUserEmail, ChangedFiles: workflow}, true},
		{"the bot changes the quarantine", cfg, CommitRecord{Body: "chore: x", AuthorEmail: BotUserEmail, ChangedFiles: []string{".tbd/quarantine"}}, true},
		{"the bot changes too much", cfg, CommitRecord{Body: "chore: x", AuthorEmail: BotUserEmail, Numstat: []NumstatEntry{{Path: "a.go", Added: 11}}}, true},
		{"the bot has a config that cannot be read", cfg, CommitRecord{Body: "chore: x", AuthorEmail: BotUserEmail, ChangedFiles: []string{"a.go"}, CommitConfigInvalid: true}, true},
		{"the bot names an issue of another repository", cfg, CommitRecord{Body: "chore: x (owner/other#1)", AuthorEmail: BotUserEmail, ChangedFiles: workflow}, true},
		{"a person names an issue of another tracker", otherIDs, CommitRecord{Body: "chore: x TASK-1", ChangedFiles: workflow}, true},
		{"a person names no issue", cfg, CommitRecord{Body: "chore: x", ChangedFiles: workflow}, true},
		{"the bot names an issue", cfg, CommitRecord{Body: "chore: x #1", AuthorEmail: BotUserEmail, ChangedFiles: workflow}, false},
		{"a person reviewed the bot's commit", cfg, CommitRecord{Body: "chore: x\n\nReviewed-by: Alice <alice@example.com>", AuthorEmail: BotUserEmail, ChangedFiles: workflow}, false},
		{"tbd reverts", cfg, CommitRecord{Body: "Revert x", AuthorEmail: BotUserEmail, ChangedFiles: workflow, IsGenuineRevert: true}, false},
	} {
		tc.commit.SHA, tc.commit.Subject, tc.commit.Parents = "abcdef1234567", "chore: x", []string{"p"}
		want := 0
		if tc.refused {
			want = 1
		}
		for _, deferred := range []bool{false, true} {
			got := CheckCommits(CheckCommitsInput{CurrentCfg: tc.cfg, Commits: []CommitRecord{tc.commit}, DeferApproval: deferred})
			said := strings.Count(strings.Join(got.Lines, "\n"), missing)
			if (got.ExitCode == ExitViolation) != tc.refused || said != want {
				t.Errorf("%s, deferred %v: exit %d, refused %v wanted, %q", tc.name, deferred, got.ExitCode, tc.refused, got.Lines)
			}
		}
	}
}

func TestARedTrunkTakesOnlyItsOwnIssue(t *testing.T) {
	for body, want := range map[string]bool{"#10 fix": true, "fix #100, then #10": true, "fix #109": false, "fix #1": false} {
		if got := EvalRedGate([]int{10}, []CommitRecord{{SHA: "abcdef1", Subject: "fix", Body: body}}); got.OK != want {
			t.Errorf("%q: got %+v", body, got)
		}
	}
}

func TestParsePrePushStdin(t *testing.T) {
	got, err := ParsePrePushStdin("\nrefs/heads/a 1 refs/heads/b 2\n\n")
	if want := []PrePushRef{{LocalRef: "refs/heads/a", LocalSHA: "1", RemoteRef: "refs/heads/b", RemoteSHA: "2"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := ParsePrePushStdin("refs/heads/a 1 refs/heads/b\n"); err == nil {
		t.Error("three fields are accepted")
	}
}

func TestWhoMayPushToTheTrunk(t *testing.T) {
	for _, tc := range []struct {
		mode, sha string
		admin     bool
		want      PrePushAction
	}{
		{"queue", "abc", false, PrePushReject},
		{"queue", "abc", true, PrePushCheck},
		{"direct", "abc", false, PrePushCheck},
		{"direct", ZeroSHA, false, PrePushReject},
		{"queue", ZeroSHA, true, PrePushReject},
	} {
		cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Mode: strPtr(tc.mode)})
		if got := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: tc.sha, RemoteRef: "refs/heads/main"}, tc.admin, false); got.Action != tc.want {
			t.Errorf("%s mode, %s, admin %v: got %+v", tc.mode, tc.sha, tc.admin, got)
		}
	}
}

func TestShortTexts(t *testing.T) {
	if got := ParseAddedDiffLines("+++ b/x\n+new\n-old\n same\n++i\n"); !slices.Equal(got, []string{"new", "+i"}) {
		t.Errorf("added lines: %q", got)
	}
	for _, tc := range []struct {
		limit int
		want  string
	}{{4, "日本語版"}, {3, "日本…"}, {1, "日"}} {
		if got := TruncateRunes("日本語版", tc.limit); got != tc.want {
			t.Errorf("%d characters: got %q, want %q", tc.limit, got, tc.want)
		}
	}
	if got := shortSHA("abcdef12"); got != "abcdef1" {
		t.Errorf("got %q", got)
	}
}
