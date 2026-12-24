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

func TestIsApprovalCandidate(t *testing.T) {
	full := "abcdef1234567890abcdef1234567890abcdef12"
	c := IssueComment{UserLogin: "alice", UserType: "User", CreatedAt: "2026-12-18T10:00:00Z", Body: "/tbd approve abcdef1"}
	if !IsApprovalCandidate(c, full, "2026-12-18T09:00:00Z", []string{"bot-agent"}) {
		t.Fatal("expected approval candidate")
	}
	if IsApprovalCandidate(c, full, "2026-12-18T11:00:00Z", nil) {
		t.Fatal("expected comment before since to be ignored")
	}
	if IsApprovalCandidate(c, full, "", []string{"alice"}) {
		t.Fatal("expected agent login to be rejected")
	}
	bot := c
	bot.UserType = "Bot"
	if IsApprovalCandidate(bot, full, "", nil) {
		t.Fatal("expected Bot user to be rejected")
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
	if d := ClassifyPrePushRef(cfg, PrePushRef{LocalSHA: "abc", RemoteRef: LineRef}, false, false); d.Action != PrePushSkip {
		t.Errorf("the line of the queue: got %+v", d)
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
