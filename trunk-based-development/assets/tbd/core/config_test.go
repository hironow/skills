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
	want := Lock{
		Version:            "0.1.0",
		ReleaseRepo:        "owner/repo",
		TagPrefix:          "tbd/v",
		SHA256LinuxAMD64:   hex,
		SHA256LinuxARM64:   hex,
		SHA256DarwinARM64:  hex,
		SHA256WindowsAMD64: hex,
	}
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
