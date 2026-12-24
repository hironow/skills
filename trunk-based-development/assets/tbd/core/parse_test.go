package core

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseBashScript(t *testing.T) {
	t.Run("basic command and fd dup", func(t *testing.T) {
		facts := ParseBashScript("echo hi 2>&1 >out.txt")
		if facts.TooLarge || facts.HasUnseenCode || facts.IsUnparsed {
			t.Fatalf("unexpected flags: %+v", facts)
		}
		if len(facts.Events) != 1 || facts.Events[0].Kind != EventCommand {
			t.Fatalf("events = %+v", facts.Events)
		}
		if len(facts.Events[0].Redirects) != 1 || facts.Events[0].Redirects[0].Target.Value != "out.txt" {
			t.Fatalf("redirects = %+v", facts.Events[0].Redirects)
		}
	})

	t.Run("nul byte fails closed", func(t *testing.T) {
		if !ParseBashScript("echo a\x00b").HasUnseenCode {
			t.Fatal("expected HasUnseenCode for NUL byte")
		}
	})

	t.Run("size limit", func(t *testing.T) {
		if !ParseBashScript(strings.Repeat("a", maxGuardLineBytes+1)).TooLarge {
			t.Fatal("expected TooLarge for oversized line")
		}
		line := strings.Repeat("a", 1000) + "\n"
		if !ParseBashScript(strings.Repeat(line, 70)).TooLarge {
			t.Fatal("expected TooLarge for oversized total")
		}
	})

	t.Run("unclosed quote", func(t *testing.T) {
		facts := ParseBashScript("echo 'unterminated")
		if !facts.HasUnseenCode || !facts.IsUnparsed {
			t.Fatalf("expected unclosed quote: %+v", facts)
		}
	})

	t.Run("command substitution and code lines", func(t *testing.T) {
		facts := ParseBashScript(`echo "$(date)" 'secret'`)
		if len(facts.Substitutions) != 1 || facts.Substitutions[0] != "date" {
			t.Fatalf("substitutions = %v", facts.Substitutions)
		}
		if len(facts.CodeLines) != 1 || strings.Contains(facts.CodeLines[0], "secret") {
			t.Fatalf("code lines = %v", facts.CodeLines)
		}
	})

	t.Run("each command starts a line", func(t *testing.T) {
		facts := ParseBashScript("a 'x;y' | b && c; d \\\n -n & $(e; f)")
		want := []string{"a 'x;y' ", "| b ", "&& c", "; d  -n ", "& $(e; f)"}
		if !slices.Equal(facts.Lines, want) {
			t.Fatalf("lines = %q, want %q", facts.Lines, want)
		}
	})

	t.Run("heredoc unclosed and cmd subst", func(t *testing.T) {
		if !ParseBashScript("cat <<EOF\n$(id)\nEOF\n").HasUnseenCode {
			t.Fatal("expected HasUnseenCode for unquoted heredoc with cmd subst")
		}
		if ParseBashScript("cat <<'EOF'\n$(id)\nEOF\n").HasUnseenCode {
			t.Fatal("expected quoted heredoc to stay clean")
		}
	})
}

func TestParseStringAndEnvHelpers(t *testing.T) {
	if got := FirstNonEmpty("", "  ", "ok", "later"); got != "ok" {
		t.Errorf("FirstNonEmpty = %q", got)
	}
	if got := FirstNonEmpty("", " "); got != "" {
		t.Errorf("FirstNonEmpty empty = %q", got)
	}
	if got := ParseNonEmptyLines(" a \n\n  b\n"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("ParseNonEmptyLines = %v", got)
	}
	if got := ParseNULStrings([]byte("a\x00\x00b\x00")); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("ParseNULStrings = %v", got)
	}

	env := []string{"PATH=/bin", "GIT_DIR=.git", "GIT_CONFIG_COUNT=1"}
	if got := WithoutGitEnv(env, false); !slices.Equal(got, []string{"PATH=/bin"}) {
		t.Errorf("WithoutGitEnv(false) = %v", got)
	}
	if got := WithoutGitEnv(env, true); !slices.Equal(got, []string{"PATH=/bin", "GIT_CONFIG_COUNT=1"}) {
		t.Errorf("WithoutGitEnv(true) = %v", got)
	}
	if got := SetEnvVar([]string{"A=1"}, "A", "2"); !slices.Equal(got, []string{"A=2"}) {
		t.Errorf("SetEnvVar replace = %v", got)
	}
	if got := SetEnvVar([]string{"A=1"}, "B", "2"); !slices.Equal(got, []string{"A=1", "B=2"}) {
		t.Errorf("SetEnvVar append = %v", got)
	}

	ghOut := FormatGitHubOutput(map[string]string{"b": "line1\nline2", "a": "ok"})
	wantOut := "a=ok\nb<<TBD_EOF_8f3a9c2e\nline1\nline2\nTBD_EOF_8f3a9c2e\n"
	if ghOut != wantOut {
		t.Errorf("FormatGitHubOutput = %q, want %q", ghOut, wantOut)
	}
	filtered := FilterGHEnv([]string{"PATH=/bin", "Path=/ignored", "SECRET=x", "GH_TOKEN=t", "TEMP=/tmp", "TMP=/tmp", "NOEQ"}, "linux")
	if !slices.Equal(filtered, []string{"PATH=/bin", "GH_TOKEN=t", "TEMP=/tmp", "TMP=/tmp"}) {
		t.Errorf("FilterGHEnv linux = %v", filtered)
	}
	winFiltered := FilterGHEnv([]string{"Path=C:\\bin", "SystemRoot=C:\\Windows", "Temp=C:\\t", "Tmp=C:\\t2", "Secret=x", "GH_TOKEN=t"}, "windows")
	if !slices.Equal(winFiltered, []string{"Path=C:\\bin", "SystemRoot=C:\\Windows", "Temp=C:\\t", "Tmp=C:\\t2", "GH_TOKEN=t"}) {
		t.Errorf("FilterGHEnv windows = %v", winFiltered)
	}
}

func TestParseGHHelpers(t *testing.T) {
	o, r, err := SplitRepoSlug("org/repo")
	if err != nil || o != "org" || r != "repo" {
		t.Errorf("SplitRepoSlug = (%q, %q, %v)", o, r, err)
	}
	if _, _, err := SplitRepoSlug("bad/slug/extra"); err == nil {
		t.Error("SplitRepoSlug should reject 3 segments")
	}
	esc, err := EscapeRefSegments("tbd/queue/a b/")
	if err != nil || esc != "tbd/queue/a%20b/" {
		t.Errorf("EscapeRefSegments = (%q, %v)", esc, err)
	}
	if _, err := EscapeRefSegments("a/../b"); err == nil {
		t.Error("EscapeRefSegments should reject ..")
	}
	if IsPullRequestMarker(nil) || IsPullRequestMarker([]byte(" null ")) || !IsPullRequestMarker([]byte(`{"url":"x"}`)) {
		t.Error("IsPullRequestMarker mismatch")
	}
	if !IsFailedJobConclusion("failure") || !IsFailedJobConclusion("cancelled") || IsFailedJobConclusion("success") {
		t.Error("IsFailedJobConclusion mismatch")
	}
	if got := CountSuccessRuns([]string{"success", "failure", "success"}); got != 2 {
		t.Errorf("CountSuccessRuns = %d", got)
	}
	id, ok := FindRepoRulesetID([]RulesetSummary{
		{ID: 1, Name: "r", SourceType: "Organization"},
		{ID: 2, Name: "r", SourceType: "Repository"},
	}, "r")
	if !ok || id != 2 {
		t.Errorf("FindRepoRulesetID = (%d, %v)", id, ok)
	}
}

func TestParseGitAndLogHelpers(t *testing.T) {
	parents, email, subj, body, err := ParseGitCommitMeta([]byte("p1 p2\x00a@b\x00subj\x00body"))
	if err != nil || !slices.Equal(parents, []string{"p1", "p2"}) || email != "a@b" || subj != "subj" || body != "body" {
		t.Errorf("ParseGitCommitMeta = (%v, %q, %q, %q, %v)", parents, email, subj, body, err)
	}
	if _, _, _, _, err := ParseGitCommitMeta([]byte("short")); err == nil {
		t.Error("ParseGitCommitMeta should reject short input")
	}
	ns := ParseGitNumstatZ([]byte("3\t1\ta.go\x00-\t-\timg.png\x00"))
	if len(ns) != 2 || ns[0].Added != 3 || ns[0].Deleted != 1 || !ns[1].Binary {
		t.Errorf("ParseGitNumstatZ = %+v", ns)
	}
	all, del := ParseGitChangedFilesZ([]byte("M\x00a.go\x00D\x00b.go\x00"))
	if !slices.Equal(all, []string{"a.go", "b.go"}) || !slices.Equal(del, []string{"b.go"}) {
		t.Errorf("ParseGitChangedFilesZ = (%v, %v)", all, del)
	}
	if got := FindRemoteOnlyBranch("origin/dev\norigin/main\n", "main"); got != "origin/main" {
		t.Errorf("FindRemoteOnlyBranch = %q", got)
	}
	if got := TailNonEmptyLines("a\n\nb\nc\n", 2); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("TailNonEmptyLines = %v", got)
	}
	if got := StripJobLogPrefix("\xef\xbb\xbf2026-01-01T00:00:00.1234567Z FAIL\tpkg\t0.4s"); got != "FAIL\tpkg\t0.4s\n" {
		t.Errorf("StripJobLogPrefix = %q", got)
	}
}

func TestStripTerminalControls(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[36;1mecho\x1b[0m":                        "echo",
		"\x1b]0;title\x07a":                            "a",
		"\x1b]8;;https://example.com\x1b\\link":        "link",
		"\x1b]0;unterminated\nTBD-STALE":               "\nTBD-STALE",
		"\x1b(Ba\x1bcb":                                "ab",
		"col\tumn\r\n\u009b日本語 ✗":                      "col\tumn\n日本語 ✗",
		"\x1b[38;5;1m--- FAIL\x1b[K: [not a sequence]": "--- FAIL: [not a sequence]",
	} {
		if got := StripTerminalControls(in); got != want {
			t.Errorf("StripTerminalControls(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGHFailureReason(t *testing.T) {
	for in, want := range map[string]string{
		"unknown flag: --allow-escape-sequences\n\nUsage:  gh api":                 GHUnknownFlag,
		"the response contains terminal escape sequences; pass --allow-escape-seq": "terminal escape sequences",
		"gh: Not Found (HTTP 404) token=xyz":                                       "HTTP 404",
		"raw secret stderr token=xyz":                                              "",
	} {
		if got := GHFailureReason(in, "", 1, "exit status 1"); got != want {
			t.Errorf("GHFailureReason(%q) = %q, want %q", in, got, want)
		}
	}
	for _, tc := range []struct {
		stderr, timedOut string
		exitCode         int
		want             string
	}{
		{"", "", -1, "ended"},
		{"raw secret stderr token=xyz", "", -1, "ended"},
		{"", "timed out", -1, "timed out"},
		{"", "timed out", 1, "timed out"},
		{"", "", 0, ""},
		{"gh: Not Found (HTTP 404)", "timed out", -1, "HTTP 404"},
		{"gh: Branch not protected (HTTP 404)", "timed out", -1, GHBranchNotProtected},
	} {
		if got := GHFailureReason(tc.stderr, tc.timedOut, tc.exitCode, "ended"); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

func TestDetectHelpers(t *testing.T) {
	if got := DetectTrunkFromSymbolicRef("origin/main\n", "master"); got != "main" {
		t.Errorf("DetectTrunkFromSymbolicRef = %q", got)
	}
	if got := DetectTrunkFromSymbolicRef("origin/", "main"); got != "main" {
		t.Errorf("DetectTrunkFromSymbolicRef fallback = %q", got)
	}

	wf := DetectWorkflowFindings([]WorkflowFile{
		{
			Rel: ".github/workflows/ci.yaml",
			Doc: map[string]any{
				"on":          map[string]any{"push": nil, "workflow_dispatch": nil},
				"concurrency": "${{ github.workflow }}-${{ github.ref }}",
			},
		},
		{
			Rel: ".github/workflows/other.yaml",
			Doc: map[string]any{
				"true": []any{"schedule"},
				"jobs": map[string]any{
					"j": map[string]any{"concurrency": map[string]any{"group": "${{ github.workflow }}"}},
				},
			},
		},
	})
	if len(wf) != 4 || wf[0].Detail != ".github/workflows/ci.yaml on=push dispatch=yes" || wf[1].ID != "concurrency-workflow-name" {
		t.Errorf("DetectWorkflowFindings = %+v", wf)
	}

	bf := DetectBranchFindings(
		"main",
		"main\nfeat\n",
		"abc\trefs/heads/main\ndef\trefs/heads/q\n",
		true,
		"refs/remotes/origin/stale\nrefs/remotes/upstream/dev\nrefs/remotes/upstream/HEAD\n",
		"worktree /tmp/wt\nbranch refs/heads/wt-b\n",
	)
	if len(bf) != 4 {
		t.Errorf("DetectBranchFindings = %+v", bf)
	}

	otherApp := int64(999)
	ghApp := int64(GitHubActionsAppID)
	cp := DetectClassicProtectionFindings(ClassicProtection{
		Contexts: []string{VerifyCheckContext, "legacy"},
		Checks: []ClassicProtectionCheck{
			{Context: VerifyCheckContext, AppID: &ghApp},
			{Context: "ext", AppID: &otherApp},
		},
		HasRequiredPRReviews:  true,
		HasRestrictions:       true,
		HasRequiredSignatures: true,
		HasLockBranch:         true,
	})
	if len(cp) != 6 {
		t.Errorf("DetectClassicProtectionFindings = %+v", cp)
	}

	br := DetectBranchRuleFindings([]BranchRule{
		{Type: "pull_request", RulesetID: 1},
		{Type: "required_status_checks", RulesetID: 2},
		{Type: "required_status_checks", RulesetID: 3, RequiredStatusChecks: []BranchRuleCheck{{Context: VerifyCheckContext, IntegrationID: &ghApp}}},
		{Type: "required_status_checks", RulesetID: 4, RequiredStatusChecks: []BranchRuleCheck{{Context: "lint"}}},
	})
	if len(br) != 3 {
		t.Errorf("DetectBranchRuleFindings = %+v", br)
	}
}

func TestDriftHelpers(t *testing.T) {
	lines := FormatDriftLines([]DriftItem{{Kind: "MISSING", Target: " a "}})
	if !slices.Equal(lines, []string{"TBD-DRIFT-MISSING a"}) {
		t.Errorf("FormatDriftLines = %v", lines)
	}
}

func TestEvalDriftWindowsExecBit(t *testing.T) {
	managed := []ManagedFileState{{
		Path:       ".tbd/bin/tbd",
		Exists:     true,
		Matches:    true,
		MustExec:   true,
		Executable: false,
	}}
	if res := EvalDrift(DriftInput{LockValid: true, GOOS: "windows", Managed: managed}); res.Problems != 0 {
		t.Errorf("windows EvalDrift problems = %d, items = %+v", res.Problems, res.Items)
	}
	res := EvalDrift(DriftInput{LockValid: true, GOOS: "linux", Managed: managed})
	if res.Problems != 1 || res.Items[0].Kind != "CHANGED" || res.Items[0].Target != ".tbd/bin/tbd" {
		t.Errorf("linux EvalDrift = %+v", res)
	}
}

func TestOnlyAWindowsCheckoutHasOtherLineEnds(t *testing.T) {
	for _, tc := range []struct{ goos, file, want string }{
		{"windows", "a\r\nb\r\n", "a\nb\n"},
		{"windows", "a\rb\n", "a\rb\n"},
		{"linux", "a\r\n", "a\r\n"},
		{"darwin", "a\r\n", "a\r\n"},
	} {
		if got := string(WithoutCheckoutCRLF(tc.goos, []byte(tc.file))); got != tc.want {
			t.Errorf("%s: %q became %q, want %q", tc.goos, tc.file, got, tc.want)
		}
	}
}

func TestEvalDriftNamesAnotherCheckout(t *testing.T) {
	for _, matches := range []bool{true, false} {
		fitted := ManagedFileState{Path: "w.yaml", Exists: true, Matches: matches, AllowFit: true, OtherCheckout: true}
		res := EvalDrift(DriftInput{LockValid: true, Managed: []ManagedFileState{fitted}})
		if res.Problems != 1 || !slices.Contains(FormatDriftLines(res.Items), "TBD-DRIFT-CHANGED w.yaml:actions/checkout") {
			t.Errorf("EvalDrift = %+v", res)
		}
	}
}

func TestGuardPathsWindows(t *testing.T) {
	if got := resolvePath("windows", "C:/work/dev", "../.."); got != "C:/" {
		t.Errorf("resolvePath past drive root = %q", got)
	}
	if got := resolvePath("windows", "C:/work/dev", "notes.md"); got != "C:/work/dev/notes.md" {
		t.Errorf("resolvePath relative = %q", got)
	}
	if got := resolvePath("windows", "C:/work/dev", "D:/other/a.txt"); got != "D:/other/a.txt" {
		t.Errorf("resolvePath cross-drive = %q", got)
	}
	if got := parentDir("C:/work"); got != "C:/" {
		t.Errorf("parentDir(C:/work) = %q", got)
	}
	if got := parentDir("C:/"); got != "" {
		t.Errorf("parentDir(C:/) = %q", got)
	}

	dotGit := map[string]bool{
		"C:/dev":                     true,
		"C:/dev/.claude/worktrees/w": true,
		"C:/outside/.github":         true,
	}
	if newGuardPaths("windows", dotGit).isGuardPath("C:/dev/.claude/worktrees/w/src/app.py") {
		t.Error("expected worktree file to be allowed")
	}
	if !newGuardPaths("windows", dotGit).isGuardPath("C:/dev/.claude/worktrees/w/.githooks/pre-push") {
		t.Error("expected worktree hook to be guarded")
	}
	if newGuardPaths("windows", dotGit).isGuardPath("C:/outside/.github/ci.yaml") {
		t.Error("expected standalone .github repo file to be allowed")
	}
	rootDotGit := map[string]bool{"C:/": true}
	if !newGuardPaths("windows", rootDotGit).isGuardPath("C:/.githooks/pre-push") {
		t.Error("expected drive-root repo hook to be guarded")
	}
	if newGuardPaths("windows", rootDotGit).isGuardPath("C:/app.go") {
		t.Error("expected drive-root repo file to be allowed")
	}
	if isNonDataPath("windows", "C:/work/dev/notes.md") {
		t.Error("expected Windows data path to be allowed")
	}
	if !isNonDataPath("windows", "C:/work/dev/.hidden.md") {
		t.Error("expected hidden Windows path to be treated as non-data")
	}

	seen := map[string]bool{}
	addAncestorDirs("windows", seen, "C:/work/dev/notes.md")
	for _, want := range []string{"C:/work/dev", "C:/work", "C:/"} {
		if !seen[want] {
			t.Errorf("addAncestorDirs missing %q in %v", want, seen)
		}
	}
	if len(seen) != 3 {
		t.Errorf("addAncestorDirs unexpected entries: %v", seen)
	}
}

func TestDecideGuardDriveLikeSegments(t *testing.T) {
	dotGit := map[string]bool{"/repo": true, "C:/repo": true, "D:/other/.github": true}
	for _, tc := range []struct {
		name, goos, tool, cwd, input string
		want                         GuardDecisionKind
	}{
		{"x: below the root, unix", "linux", "Edit", "", "/repo/.github/x:/../workflows/ci.yaml", DecisionAsk},
		{"x: below the root, windows", "windows", "Edit", "", "C:/repo/.tbd/x:/../bin/tbd", DecisionAsk},
		{"x: below the root, bash", "windows", "Bash", "C:/repo", "rm .tbd/x:/../bin/tbd", DecisionAsk},
		{"C: is a directory name on unix", "linux", "Bash", "/repo/.githooks", "rm C:/../pre-push", DecisionAsk},
		{"D: names no repository on unix", "linux", "Edit", "", "D:/other/.github/workflows/ci.yaml", DecisionAsk},
		{"C: is a drive on windows", "windows", "Bash", "C:/repo/.githooks", "rm C:/../pre-push", DecisionAllow},
		{"file outside the guardrails", "windows", "Edit", "", "C:/repo/src/x:/../main.go", DecisionAllow},
		{"notes of Claude Code", "windows", "Write", "", "C:/home/u/.claude/projects/C--repo/memory/MEMORY.md", DecisionAllow},
		{"settings of Claude Code", "windows", "Write", "", "C:/home/u/.claude/settings.json", DecisionAsk},
	} {
		in := GuardInput{GOOS: tc.goos, ToolName: tc.tool, CWD: tc.cwd, DotGitDirs: dotGit}
		if tc.tool == "Bash" {
			in.Command, in.Script = tc.input, ParseBashScript(tc.input)
		} else {
			in.FilePath = tc.input
		}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("%s: DecideGuard(%s) = %s, want %s", tc.name, tc.input, got, tc.want)
		}
	}
}

func TestDecideGuardBackslashPaths(t *testing.T) {
	dotGit := map[string]bool{"/repo": true, "C:/repo": true}
	for _, tc := range []struct {
		goos, cwd, command string
		want               GuardDecisionKind
	}{
		{"windows", "C:/repo", `rm '.githooks\pre-push'`, DecisionAsk},
		{"windows", "C:/repo", `rm ".githooks\pre-push"`, DecisionAsk},
		{"windows", "C:/repo", `rm .githooks\\pre-push`, DecisionAsk},
		{"windows", "C:/repo", `echo x > '.tbd\config.yaml'`, DecisionAsk},
		{"windows", "C:/repo", `cp a.txt '--target-directory=.tbd\bin'`, DecisionAsk},
		{"windows", "C:/repo", `cd '.github\workflows' && rm ci.yaml`, DecisionAsk},
		{"windows", "C:/repo", `cd '.github\workflows' && rm "$f"`, DecisionAsk},
		{"windows", "C:/repo", `git -C '.githooks\sub' rm ../pre-push`, DecisionAsk},
		{"windows", "C:/repo", `bash -c "rm '.githooks\pre-push'"`, DecisionAsk},
		{"windows", "C:/repo", `bash -c 'echo x > .tbd\\config.yaml'`, DecisionAsk},
		{"windows", "C:/repo", `bash -c "rm .tbd\\\\bin\\\\tbd"`, DecisionAsk},
		{"windows", "C:/other", `rm 'C:\repo\.githooks\pre-push'`, DecisionAsk},
		{"windows", "C:/repo/.githooks", `rm '..\src\main.go'`, DecisionAllow},
		{"windows", "C:/repo/.githooks", `cd 'C:\other' && rm pre-push`, DecisionAllow},
		{"windows", "C:/repo", `rm 'src\main.go'`, DecisionAllow},
		{"windows", "C:/repo", `bash -c "rm 'src\main.go'"`, DecisionAllow},
		{"linux", "/repo", `rm '.githooks\pre-push'`, DecisionAllow},
		{"linux", "/repo", `echo x > '.tbd\config.yaml'`, DecisionAllow},
		{"linux", "/repo", `bash -c "rm '.githooks\pre-push'"`, DecisionAllow},
		{"linux", "/repo/.githooks", `rm '..\src\main.go'`, DecisionAsk},
	} {
		in := GuardInput{GOOS: tc.goos, ToolName: "Bash", CWD: tc.cwd, Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: dotGit}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("%s, in %s: DecideGuard(%s) = %s, want %s", tc.goos, tc.cwd, tc.command, got, tc.want)
		}
	}

	in := GuardInput{GOOS: "windows", ToolName: "Bash", CWD: "C:/other", Script: ParseBashScript(`rm 'D:\repo\.githooks\pre-push'`)}
	if dirs := ResolveGuardLookups(in).Dirs; !slices.Contains(dirs, "D:/repo") {
		t.Errorf("ResolveGuardLookups dirs = %v, want D:/repo among them", dirs)
	}
}

func TestTrunkAuditBranchHelpers(t *testing.T) {
	if got := ParseReleaseMaxAgeDays("30"); got != 30 {
		t.Errorf("ParseReleaseMaxAgeDays = %d", got)
	}
	if got := ParseReleaseMaxAgeDays("-1"); got != 90 {
		t.Errorf("ParseReleaseMaxAgeDays default = %d", got)
	}
	if _, ok := QueueMedianFinding(600, true); ok {
		t.Error("QueueMedianFinding should ignore <= 600")
	}
	if msg, ok := QueueMedianFinding(660, true); !ok || !strings.Contains(msg, "11 分") {
		t.Errorf("QueueMedianFinding = (%q, %v)", msg, ok)
	}
	if got := FilterAuditBranchNames("HEAD\nmain\nfeat\n", "main"); !slices.Equal(got, []string{"feat"}) {
		t.Errorf("FilterAuditBranchNames = %v", got)
	}

	cfg := &Config{QueuePrefix: "tbd/q/", ReleasePrefix: "release/"}
	if _, ok := ClassifyAuditBranch(cfg, AuditBranchInput{Name: "tbd/q/1", NowUnix: 7200, CommitTS: 0}); !ok {
		t.Error("expected stale queue finding")
	}
	external := &Config{QueuePrefix: "tbd/q/", ExternalCheck: ExternalCheckConfig{AppID: 99, Name: "ci"}}
	if msg, _ := ClassifyAuditBranch(external, AuditBranchInput{Name: "tbd/q/1", NowUnix: 7200}); !strings.Contains(msg, "ci の結果") {
		t.Errorf("want the external check named: %q", msg)
	}
	if _, ok := ClassifyAuditBranch(cfg, AuditBranchInput{Name: "release/v1", NowUnix: 100 * 86400, HasMergeBase: true, MergeBaseTS: 0, ReleaseMaxAge: 90}); !ok {
		t.Error("expected stale release finding")
	}
	if _, ok := ClassifyAuditBranch(cfg, AuditBranchInput{Name: "stray", RelativeAge: "2 days"}); !ok {
		t.Error("expected stray branch finding")
	}
	if got := AuditFlagsAndQuarantine([]byte("bad"), true, []byte("bad"), true, 20000, 90); len(got) != 2 {
		t.Errorf("AuditFlagsAndQuarantine = %v", got)
	}
}

func TestTrunkAuditMetricsHelpers(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	weekAgo := now.Add(-7 * 24 * time.Hour)
	reds := []RedIssueRecord{
		{Number: 1, CreatedAt: now.Add(-20 * time.Minute).Format(time.RFC3339), ClosedAt: now.Add(-5 * time.Minute).Format(time.RFC3339)},
		{Number: 2, CreatedAt: now.Add(-10 * 24 * time.Hour).Format(time.RFC3339)},
	}
	if got := OpenRedFindings(reds[:1], now); len(got) != 1 {
		t.Errorf("OpenRedFindings = %v", got)
	}
	if cnt, mins := SummarizeRedIssues(reds, weekAgo); cnt != 1 || mins != 15 {
		t.Errorf("SummarizeRedIssues = (%d, %d)", cnt, mins)
	}
	durs := ParseQueueRunDurations([]RunTimestamps{
		{Conclusion: "success", CreatedAt: now.Add(-2 * time.Minute).Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)},
		{Conclusion: "failure", CreatedAt: now.Add(-2 * time.Minute).Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)},
	})
	if !slices.Equal(durs, []int64{120}) {
		t.Errorf("ParseQueueRunDurations = %v", durs)
	}

	tsOld := now.Add(-25 * time.Hour).Format(time.RFC3339)
	gotAt := InProgressLabeledAt([]IssueEventRecord{{Event: "labeled", LabelName: "in-progress", CreatedAt: tsOld}})
	if gotAt != tsOld || !IsStaleInProgress(gotAt, now) {
		t.Errorf("InProgressLabeledAt/IsStaleInProgress = %q", gotAt)
	}
	if msg := FormatStaleInProgress(7, []string{"alice"}); !strings.Contains(msg, "#7") || !strings.Contains(msg, "@alice") {
		t.Errorf("FormatStaleInProgress = %q", msg)
	}
	bodies := RecentClosedAuditBodies([]ClosedIssueBody{
		{ClosedAt: now.Add(-time.Hour).Format(time.RFC3339), Body: "keep"},
		{ClosedAt: now.Add(-10 * 24 * time.Hour).Format(time.RFC3339), Body: "drop"},
	}, weekAgo)
	if !slices.Equal(bodies, []string{"keep"}) {
		t.Errorf("RecentClosedAuditBodies = %v", bodies)
	}
	exc := FilterExceptionTrailerLines("abcdef1234567 abcdef1 msg\n1111111222222 1111111 msg2\n", []string{"abcdef1"})
	if len(exc) != 1 || !strings.Contains(exc[0], "1111111") {
		t.Errorf("FilterExceptionTrailerLines = %v", exc)
	}
	a, rv, ar := SummarizeAuditGitMetrics("Assisted-by: x\n", "Revert a\nRevert b: 自動 revert\n")
	if a != 1 || rv != 2 || ar != 1 {
		t.Errorf("SummarizeAuditGitMetrics = (%d, %d, %d)", a, rv, ar)
	}
}

func TestTrunkAuditSyncAndRevertBase(t *testing.T) {
	metrics := auditMetricsHeading + "\n- ok"
	if p := PlanAuditIssueSync(false, "", "", "2026-12-18", metrics, nil); p.Action != AuditSyncNone {
		t.Errorf("PlanAuditIssueSync none = %+v", p)
	}
	if p := PlanAuditIssueSync(true, "", "", "2026-12-18", metrics, nil); p.Action != AuditSyncClose || !p.AddComment {
		t.Errorf("PlanAuditIssueSync close = %+v", p)
	}
	created := PlanAuditIssueSync(false, "", "", "2026-12-18", metrics, []string{"- [ ] x"})
	if created.Action != AuditSyncCreate {
		t.Errorf("PlanAuditIssueSync create = %+v", created)
	}
	updated := PlanAuditIssueSync(true, "old title", created.Body, "2026-12-18", metrics, []string{"- [ ] x"})
	if updated.Action != AuditSyncUpdate || !updated.Patch || updated.AddComment {
		t.Errorf("PlanAuditIssueSync title sync = %+v", updated)
	}

	if _, _, ok := DecideRevertBase("", "abcdef1234", true, true, false); ok {
		t.Error("expected skip when redInGreen")
	}
	if base, _, ok := DecideRevertBase("1111111", "abcdef1234", true, false, true); !ok || base != "abcdef1234" {
		t.Errorf("DecideRevertBase = (%q, %v)", base, ok)
	}
	if _, _, ok := DecideRevertBase("1111111", "abcdef1234", true, false, false); ok {
		t.Error("expected skip when already red")
	}
	if _, _, ok := DecideRevertBase(ZeroSHA, "", false, false, false); ok {
		t.Error("expected skip when no green and zero before")
	}
	if base, _, ok := DecideRevertBase("1111111", "", false, false, false); !ok || base != "1111111" {
		t.Errorf("DecideRevertBase before = (%q, %v)", base, ok)
	}
}

func TestQueueHelpers(t *testing.T) {
	if ParsePollSeconds("0") != 0 || ParsePollSeconds("-2") != 5 || ParsePollSeconds("") != 5 {
		t.Error("ParsePollSeconds mismatch")
	}
	errs, markers := ExtractAwaitingSummary("✗ err\nTBD-NEEDS-APPROVAL b\nTBD-NEEDS-APPROVAL a\nTBD-NEEDS-APPROVAL a\n")
	if !slices.Equal(errs, []string{"✗ err"}) || !slices.Equal(markers, []string{"TBD-NEEDS-APPROVAL a", "TBD-NEEDS-APPROVAL b"}) {
		t.Errorf("ExtractAwaitingSummary = (%v, %v)", errs, markers)
	}
	if ClassifyApproveRun("completed", "failure") != ApproveRunRequeue ||
		ClassifyApproveRun("completed", "cancelled") != ApproveRunRequeue ||
		ClassifyApproveRun("completed", "success") != ApproveRunSucceeded ||
		ClassifyApproveRun("in_progress", "") != ApproveRunPending {
		t.Error("ClassifyApproveRun mismatch")
	}
	if !IsStaleRunAttempt("queued", 1, 1) || !IsStaleRunAttempt("completed", 2, 1) || IsStaleRunAttempt("completed", 1, 1) {
		t.Error("IsStaleRunAttempt mismatch")
	}
	if !strings.Contains(FormatApprovalNextHint("9"), "rerun 9") {
		t.Error("FormatApprovalNextHint mismatch")
	}
	plans := BuildApprovalPlans("bbbbbbb 2\naaaaaaa 1\n", "aaaaaaa reason1\n")
	if len(plans) != 2 || plans[0].SHA != "aaaaaaa" || plans[0].Why != "TBD-APPROVAL-REASON aaaaaaa reason1" {
		t.Errorf("BuildApprovalPlans = %+v", plans)
	}
	rev, def, ok := ParseCheckCommitsArgs([]string{"--defer", "a", "b"}, false)
	if !ok || !def || !slices.Equal(rev, []string{"a..b"}) {
		t.Errorf("ParseCheckCommitsArgs = (%v, %v, %v)", rev, def, ok)
	}
	if _, _, ok := ParseCheckCommitsArgs([]string{"--defer"}, false); ok {
		t.Error("ParseCheckCommitsArgs should reject empty revArgs")
	}
}

func TestPolicyExtractedHelpers(t *testing.T) {
	tf := FilterTestFiles([]string{"a_test.go", "b.go"}, []*regexp.Regexp{regexp.MustCompile(`_test\.go$`)})
	if !slices.Equal(tf, []string{"a_test.go"}) {
		t.Errorf("FilterTestFiles = %v", tf)
	}
	if !NeedsApprovalCheck(CommitRecord{SHA: "a"}) || NeedsApprovalCheck(CommitRecord{IsGenuineRevert: true}) || NeedsApprovalCheck(CommitRecord{ApprovedBy: "u"}) {
		t.Error("NeedsApprovalCheck mismatch")
	}
	if !IsAgentPrivileged("1", "", "1", "") || IsAgentPrivileged("", "", "1", "") || IsAgentPrivileged("1", "", "", "") {
		t.Error("IsAgentPrivileged mismatch")
	}
	cfg := &Config{Trunk: "main", Mode: "queue", QueuePrefix: "tbd/q/", ReleasePrefix: "release/"}
	decs := ClassifyPrePushRefs(cfg, []PrePushRef{
		{LocalSHA: "abc", RemoteRef: "refs/heads/tbd/q/1"},
		{LocalSHA: "abc", RemoteRef: "refs/heads/main"},
	}, false, false)
	if len(decs) != 2 || decs[0].Action != PrePushCheck || decs[1].Action != PrePushReject {
		t.Errorf("ClassifyPrePushRefs = %+v", decs)
	}
	if msg, ok := UnintegratedAgeWarning(7200, 0, 2); !ok || !strings.Contains(msg, "2 時間") {
		t.Errorf("UnintegratedAgeWarning = (%q, %v)", msg, ok)
	}
	if _, ok := UnintegratedAgeWarning(3599, 0, 2); ok {
		t.Error("UnintegratedAgeWarning should be false below threshold")
	}
	if ClassifyGuardRef("branch", "q/1", "q/", "r/") != GuardRefQueue ||
		ClassifyGuardRef("branch", "r/1", "q/", "r/") != GuardRefReleaseBranch ||
		ClassifyGuardRef("branch", "feat", "q/", "r/") != GuardRefStrayBranch ||
		ClassifyGuardRef("tag", "v1.0.0", "q/", "r/") != GuardRefReleaseTag ||
		ClassifyGuardRef("tag", "foo", "q/", "r/") != GuardRefIgnore {
		t.Error("ClassifyGuardRef mismatch")
	}
}

func TestApplyRunsOn(t *testing.T) {
	const template = "  build:\n    runs-on: ubuntu-latest\n  land:\n    runs-on: ubuntu-latest # light job\n"
	for _, tc := range []struct{ runsOn, light, build, land string }{
		{"", "", "ubuntu-latest", "ubuntu-latest"},
		{"ubuntu-latest", "", "ubuntu-latest", "ubuntu-latest"},
		{"[self-hosted, X64]", "", "[self-hosted, X64]", "[self-hosted, X64]"},
		{"[self-hosted, X64]", "ubuntu-slim", "[self-hosted, X64]", "ubuntu-slim"},
		{"", "ubuntu-slim", "ubuntu-latest", "ubuntu-slim"},
	} {
		want := "  build:\n    runs-on: " + tc.build + "\n  land:\n    runs-on: " + tc.land + "\n"
		if got := string(ApplyRunsOn([]byte(template), tc.runsOn, tc.light)); got != want {
			t.Errorf("ApplyRunsOn(%q, %q) = %q, want %q", tc.runsOn, tc.light, got, want)
		}
	}
}

func TestParsersRefuseHalfAnAnswer(t *testing.T) {
	for _, slug := range []string{"repo", "/repo", "owner/", ""} {
		if owner, repo, err := SplitRepoSlug(slug); err == nil {
			t.Errorf("%q is read as %q and %q", slug, owner, repo)
		}
	}
	for _, ref := range []string{"a//b", "a/./b", "a/../b", "/"} {
		if got, err := EscapeRefSegments(ref); err == nil {
			t.Errorf("%q is read as %q", ref, got)
		}
	}
	for _, record := range []string{"-\t1\tp", "1\t-\tp", "x\t1\tp", "1\tx\tp"} {
		if got := ParseGitNumstatZ([]byte(record)); len(got) != 1 || !got[0].Binary || got[0].Added != 0 {
			t.Errorf("%q: got %+v", record, got)
		}
	}
	if all, deleted := ParseGitChangedFilesZ([]byte("\x00a\x00D\x00\x00M\x00b\x00")); !slices.Equal(all, []string{"b"}) || len(deleted) != 0 {
		t.Errorf("got %q and %q", all, deleted)
	}
	if got := TailNonEmptyLines("a\n", 3); !slices.Equal(got, []string{"a"}) {
		t.Errorf("fewer lines than asked for: got %q", got)
	}
	if got := shortSHA("abc"); got != "abc" {
		t.Errorf("a short sha: got %q", got)
	}
}

func TestParseGitTreeZ(t *testing.T) {
	raw := "100755 blob aa\t.tbd/bin/tbd\x00160000 commit bb\tsub\x00120000 blob cc\ta b\tc\x00"
	want := []GitBlob{{Path: ".tbd/bin/tbd", Mode: "100755", Object: "aa"}, {Path: "a b\tc", Mode: "120000", Object: "cc"}}
	if got := ParseGitTreeZ([]byte(raw)); !slices.Equal(got, want) {
		t.Errorf("ParseGitTreeZ = %+v", got)
	}
	if got := ParseGitTreeZ(nil); got != nil {
		t.Errorf("ParseGitTreeZ of an empty tree = %+v", got)
	}
}

func TestParseGitBatch(t *testing.T) {
	blobs := []GitBlob{{Path: "a", Mode: "100644", Object: "aa"}, {Path: "empty", Mode: "100644", Object: "bb"}, {Path: "c", Mode: "100755", Object: "cc"}}
	raw := "aa blob 6\none\n2\n\nbb blob 0\n\ncc blob 1\nx\n"
	got, err := ParseGitBatch([]byte(raw), blobs)
	if err != nil || len(got) != 3 || string(got["a"].Data) != "one\n2\n" || len(got["empty"].Data) != 0 || string(got["c"].Data) != "x" || got["c"].Mode != "100755" {
		t.Errorf("ParseGitBatch = %q, %v", got, err)
	}
	for name, raw := range map[string]string{"cut off": raw[:len(raw)-2], "missing": "aa missing\n", "another object": "ff blob 1\nx\n", "nothing": "", "a bad size": "aa blob -1\nx\n"} {
		if _, err := ParseGitBatch([]byte(raw), blobs); err == nil {
			t.Errorf("accepted an answer that is %s", name)
		}
	}
}

func TestFunctionBodyEndsBeforeTheNextCommand(t *testing.T) {
	for _, src := range []string{"f() { a; } && b", "f() { a; } | b", "f() { a; } && b || c", "f() { a; }; b"} {
		for _, ev := range ParseBashScript(src).Events {
			if ev.Kind == EventDefine && len(ev.Body) != 1 {
				t.Errorf("%s: the body has %d commands, want 1", src, len(ev.Body))
			}
		}
	}
}
