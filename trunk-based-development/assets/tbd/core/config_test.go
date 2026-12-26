package core

import (
	"slices"
	"strings"
	"testing"
)

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }
func mustCompile(t *testing.T, raw RawConfig) *Config {
	t.Helper()
	cfg, err := CompileConfig(raw)
	if err != nil {
		t.Fatalf("CompileConfig failed: %v", err)
	}
	return cfg
}

func TestCompileConfigDefaults(t *testing.T) {
	cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1)})
	if cfg.Trunk != "main" || cfg.Mode != "queue" || cfg.QueuePrefix != "queue/" || cfg.ReleasePrefix != "release/" {
		t.Fatalf("unexpected base defaults: %+v", cfg)
	}
	if cfg.Build.Cmd != "make check" || cfg.Build.LocalCmd != "make check" || cfg.Build.Retries != 0 {
		t.Fatalf("unexpected build defaults: %+v", cfg.Build)
	}
	if !slices.Equal(cfg.Build.FlagModes, []string{"default"}) {
		t.Fatalf("unexpected flag_modes: %v", cfg.Build.FlagModes)
	}
	if cfg.Limits.MaxLines != 400 || cfg.Limits.MaxFiles != 20 || cfg.Limits.MaxUnintegratedHours != 24 || cfg.Limits.ReleaseFlagMaxDays != 14 {
		t.Fatalf("unexpected limits defaults: %+v", cfg.Limits)
	}
}

func TestCompileConfigExplicitEmptyOverrides(t *testing.T) {
	cfg := mustCompile(t, RawConfig{
		SchemaVersion: intPtr(1),
		Build: &RawBuildConfig{
			Cmd:       strPtr("just check"),
			LocalCmd:  strPtr(""),
			SkipPaths: []string{},
		},
	})
	if cfg.Build.LocalCmd != "" {
		t.Fatalf("expected explicit empty local_cmd, got %q", cfg.Build.LocalCmd)
	}
	if len(cfg.Build.SkipPaths) != 0 {
		t.Fatalf("expected explicit empty skip_paths, got %v", cfg.Build.SkipPaths)
	}
}

func TestCompileConfigExternalCheck(t *testing.T) {
	appID := int64(99)
	if got := mustCompile(t, RawConfig{SchemaVersion: intPtr(1)}).ExternalCheck; got.AppID != 0 {
		t.Errorf("without the setting: got %+v", got)
	}
	got := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), ExternalCheck: &RawExternalCheckConfig{AppID: &appID, Name: strPtr("ci")}}).ExternalCheck
	if want := (ExternalCheckConfig{AppID: 99, Name: "ci", WaitMinutes: 60}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestCompileConfigErrors(t *testing.T) {
	appID, actions := int64(99), int64(GitHubActionsAppID)
	cases := []struct {
		name string
		raw  RawConfig
		want string
	}{
		{"missing version", RawConfig{}, "schema_version is required"},
		{"bad version", RawConfig{SchemaVersion: intPtr(2)}, "unsupported schema_version"},
		{"bad mode", RawConfig{SchemaVersion: intPtr(1), Mode: strPtr("pr")}, "mode must be"},
		{"bad trunk dash", RawConfig{SchemaVersion: intPtr(1), Trunk: strPtr("-main")}, "invalid ref name"},
		{"no trunk", RawConfig{SchemaVersion: intPtr(1), Trunk: strPtr("")}, "invalid ref name"},
		{"a space in the trunk", RawConfig{SchemaVersion: intPtr(1), Trunk: strPtr("my main")}, "invalid ref name"},
		{"two dots in the trunk", RawConfig{SchemaVersion: intPtr(1), Trunk: strPtr("a..b")}, "invalid ref name"},
		{"bad queue prefix", RawConfig{SchemaVersion: intPtr(1), QueuePrefix: strPtr("queue")}, "must end with /"},
		{"bad retries", RawConfig{SchemaVersion: intPtr(1), Build: &RawBuildConfig{Retries: intPtr(2)}}, "build.retries"},
		{"empty flag modes", RawConfig{SchemaVersion: intPtr(1), Build: &RawBuildConfig{FlagModes: []string{}}}, "flag_modes must not be empty"},
		{"empty regex elem", RawConfig{SchemaVersion: intPtr(1), Build: &RawBuildConfig{SkipPaths: []string{""}}}, "must not be empty"},
		{"invalid regex", RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{SensitivePaths: []string{"(unclosed"}}}, "invalid regex"},
		{"empty issue pattern", RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{IssuePattern: strPtr("")}}, "issue_pattern must not be empty"},
		{"external check without an app", RawConfig{SchemaVersion: intPtr(1), ExternalCheck: &RawExternalCheckConfig{Name: strPtr("ci")}}, "external_check: app id must be"},
		{"external check of GitHub Actions", RawConfig{SchemaVersion: intPtr(1), ExternalCheck: &RawExternalCheckConfig{AppID: &actions, Name: strPtr("ci")}}, "is GitHub Actions"},
		{"external check without a name", RawConfig{SchemaVersion: intPtr(1), ExternalCheck: &RawExternalCheckConfig{AppID: &appID}}, "check name is required"},
		{"external check without time", RawConfig{SchemaVersion: intPtr(1), ExternalCheck: &RawExternalCheckConfig{AppID: &appID, Name: strPtr("ci"), WaitMinutes: intPtr(0)}}, "external_check.wait_minutes must be > 0"},
		{"bad release prefix", RawConfig{SchemaVersion: intPtr(1), ReleasePrefix: strPtr("/")}, "release_prefix must end with /"},
		{"empty workflow", RawConfig{SchemaVersion: intPtr(1), PostlandWorkflows: []string{""}}, "postland_workflows[0]"},
		{"non-positive max_files", RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{MaxFiles: intPtr(0)}}, "max_files must be > 0"},
		{"non-positive max_unintegrated_hours", RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{MaxUnintegratedHours: intPtr(0)}}, "max_unintegrated_hours must be > 0"},
		{"non-positive max_lines", RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{MaxLines: intPtr(0)}}, "max_lines must be > 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileConfig(tc.raw)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestUnionSensitivePatterns(t *testing.T) {
	a := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{SensitivePaths: []string{`^a/`, `^b/`}}})
	b := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Policy: &RawPolicyConfig{SensitivePaths: []string{`^b/`, `^c/`}}})
	u := UnionSensitivePatterns(a, nil, b)
	if len(u) != 3 {
		t.Fatalf("got %d patterns, want 3", len(u))
	}
}

func TestLockRoundTripAndErrors(t *testing.T) {
	hex := strings.Repeat("a1", 32)
	want := Lock{Release: Release{
		Version:            "0.1.0",
		ReleaseRepo:        "owner/repo",
		TagPrefix:          "tbd/v",
		SHA256LinuxAMD64:   hex,
		SHA256LinuxARM64:   hex,
		SHA256DarwinARM64:  hex,
		SHA256WindowsAMD64: hex,
	}, External: ReleaseExternal()}
	got, err := ParseLock(FormatLock(want))
	if err != nil {
		t.Fatalf("ParseLock failed: %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch: %+v vs %+v", got, want)
	}
	if d, ok := got.DigestFor("darwin", "arm64"); !ok || d != hex {
		t.Fatalf("DigestFor darwin/arm64 = (%q, %v)", d, ok)
	}
	if _, ok := got.DigestFor("freebsd", "amd64"); ok {
		t.Fatal("expected unsupported platform to return false")
	}

	bad := []string{
		strings.Replace(FormatLock(want), "gh_version=", "gh=", 1),
		strings.Replace(FormatLock(want), "actions_checkout_sha="+want.CheckoutSHA+"\n", "", 1),
		"version=0.1.0\n",
		"version=0.1.0\nversion=0.2.0\n",
		"unknown=1\n",
		"not-a-pair\n",
	}
	for _, input := range bad {
		if _, err := ParseLock(input); err == nil {
			t.Errorf("expected error for %q", input)
		}
	}
}

func TestFlagsAndQuarantine(t *testing.T) {
	flagsRaw := "# comment\nnew-checkout release 12 alice 2027-01-10\nops-toggle ops 13 bob 2026-12-01\n"
	flags, err := ParseFlags(flagsRaw)
	if err != nil || len(flags) != 2 {
		t.Fatalf("ParseFlags: %v, %+v", err, flags)
	}
	today, err := ParseDateDays("2026-12-18")
	if err != nil {
		t.Fatal(err)
	}
	issues := FlagAuditIssues(flags, today, 14)
	if len(issues) != 2 {
		t.Fatalf("expected 2 flag audit issues (exceeds + expired), got %v", issues)
	}

	qRaw := "# comment\ntests/a::test_one 57 alice 2026-12-19\ntests/b::test_two 58 bob 2026-12-25\n"
	qs, err := ParseQuarantine(qRaw)
	if err != nil || len(qs) != 2 {
		t.Fatalf("ParseQuarantine: %v, %+v", err, qs)
	}
	if ids := ExtractQuarantineIDs(qRaw); !slices.Equal(ids, []string{"tests/a::test_one", "tests/b::test_two"}) {
		t.Fatalf("ExtractQuarantineIDs: %v", ids)
	}
	qIssues := QuarantineAuditIssues(qs, today)
	if len(qIssues) != 1 {
		t.Fatalf("expected 1 quarantine audit issue, got %v", qIssues)
	}
}

func TestEvalBuildNeededAndPlan(t *testing.T) {
	cfg := mustCompile(t, RawConfig{
		SchemaVersion: intPtr(1),
		Mode:          strPtr("direct"),
		Build: &RawBuildConfig{
			Cmd:          strPtr("just check"),
			PostlandCmd:  strPtr("just e2e"),
			Retries:      intPtr(1),
			SkipPaths:    []string{`\.md$`},
			IncludePaths: []string{`^src/`},
		},
	})
	if res := EvalBuildNeeded(cfg, StageVerify, []string{"README.md"}); res.Needed {
		t.Fatal("expected README.md only to skip build")
	}
	if res := EvalBuildNeeded(cfg, StageVerify, []string{"other/file.txt"}); res.Needed {
		t.Fatal("expected non-included file to skip build")
	}
	if res := EvalBuildNeeded(cfg, StageVerify, []string{".tbd/config.yaml"}); !res.Needed {
		t.Fatal("expected .tbd/config.yaml to force build")
	}
	if res := EvalBuildNeeded(cfg, StageVerify, []string{".tbd/bin/tbd"}); !res.Needed {
		t.Fatal("expected .tbd/bin/tbd to force build")
	}
	if res := EvalBuildNeeded(cfg, StageVerify, []string{"src/main.go"}); !res.Needed {
		t.Fatal("expected src/main.go to require build")
	}
	plan, err := PlanBuild(cfg, StagePostland)
	if err != nil || plan.Cmd != "just check && just e2e" || plan.Retries != 1 {
		t.Fatalf("unexpected direct postland plan: %+v, %v", plan, err)
	}
	localPlan, err := PlanBuild(cfg, StageLocal)
	if err != nil || localPlan.Retries != 0 {
		t.Fatalf("expected local retries 0, got %+v, %v", localPlan, err)
	}
}

func TestCompileConfigTakesTheListsOfTheRepository(t *testing.T) {
	lists := func(c *Config) [][]string {
		return [][]string{c.Limits.SizeExclude, c.Policy.TestPaths, c.Policy.SkipPatterns, c.Policy.AgentLogins}
	}
	ours := mustCompile(t, RawConfig{
		SchemaVersion: intPtr(1), QueuePrefix: strPtr("q/"),
		Limits: &RawLimitsConfig{SizeExclude: []string{"a"}},
		Policy: &RawPolicyConfig{TestPaths: []string{"b"}, SkipPatterns: []string{"c"}, AgentLogins: []string{"d"}},
	})
	if got, want := lists(ours), [][]string{{"a"}, {"b"}, {"c"}, {"d"}}; !slices.EqualFunc(got, want, slices.Equal) || ours.QueuePrefix != "q/" {
		t.Errorf("got %q and %q", got, ours.QueuePrefix)
	}
	defaults := mustCompile(t, RawConfig{SchemaVersion: intPtr(1)})
	partly := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Limits: &RawLimitsConfig{}, Policy: &RawPolicyConfig{}})
	if got, want := lists(partly), lists(defaults); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("sections without lists: got %q, want the defaults %q", got, want)
	}
}

func TestLockRefusesUnsafeValues(t *testing.T) {
	hex := strings.Repeat("a1", 32)
	valid := Lock{Release: Release{Version: "0.1.0", ReleaseRepo: "o/r", TagPrefix: "tbd/v", SHA256LinuxAMD64: hex, SHA256LinuxARM64: hex, SHA256DarwinARM64: hex, SHA256WindowsAMD64: hex}, External: ReleaseExternal()}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"a..b", "a b", ""} {
		version, prefix := valid, valid
		version.Version, prefix.TagPrefix = value, value
		if version.Validate() == nil || prefix.Validate() == nil {
			t.Errorf("%q is accepted as the version or as the tag prefix", value)
		}
	}
	for name, spoil := range map[string]func(*Lock){
		"a gh version that is a path":      func(l *Lock) { l.GHVersion = "../2.0.0" },
		"a cut gh digest":                  func(l *Lock) { l.GHSHA256LinuxARM64 = hex[1:] },
		"a gh digest that is empty":        func(l *Lock) { l.GHSHA256LinuxAMD64 = "" },
		"a tag in place of a checkout SHA": func(l *Lock) { l.CheckoutSHA = "v7.0.1" },
		"a short checkout SHA":             func(l *Lock) { l.CheckoutSHA = "3d3c42e" },
		"a checkout version without a v":   func(l *Lock) { l.CheckoutVersion = "7.0.1" },
	} {
		lock := valid
		spoil(&lock)
		if lock.Validate() == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if _, err := ParseLock("=value\n"); err == nil || !strings.Contains(err.Error(), "expected key=value") {
		t.Errorf("a value without a key: got %v", err)
	}
}

func TestDatesOfFlagsAndQuarantine(t *testing.T) {
	for date, want := range map[string]int{"1970-01-01": 0, "1970-03-01": 59, "2000-02-29": 11016, "2026-12-23": 20810, "1969-12-31": -1} {
		if got, err := ParseDateDays(date); err != nil || got != want {
			t.Errorf("%s: got %d, %v, want %d", date, got, err, want)
		}
	}
	for _, date := range []string{"2026-02-29", "2100-02-29", "2026-13-01", "2026-00-01", "2026-01-00", "2026-04-31", "2026/01/01", "2026-1-1", "2026-+1-01", "soon"} {
		if got, err := ParseDateDays(date); err == nil {
			t.Errorf("%s is accepted as %d", date, got)
		}
	}
	const today = 20810 // 2026-12-23
	for _, tc := range []struct {
		kind, date string
		wantIssue  bool
	}{
		{"release", "2026-12-22", true},
		{"release", "2026-12-23", false},
		{"release", "2027-01-06", false},
		{"release", "2027-01-07", true},
		{"ops", "2027-12-31", false},
		{"ops", "soon", true},
	} {
		if got := FlagAuditIssues([]FlagEntry{{Name: "f", Type: tc.kind, RemoveBy: tc.date}}, today, 14); (len(got) == 1) != tc.wantIssue {
			t.Errorf("a %s flag until %s: got %q", tc.kind, tc.date, got)
		}
	}
	for date, wantIssue := range map[string]bool{"2026-12-22": true, "2026-12-23": false, "2026-12-26": false, "2026-12-27": true} {
		if got := QuarantineAuditIssues([]QuarantineEntry{{TestID: "t", Expires: date}}, today); (len(got) == 1) != wantIssue {
			t.Errorf("a quarantine until %s: got %q", date, got)
		}
	}
}
