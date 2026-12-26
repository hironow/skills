package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const CurrentSchemaVersion = 1

type RawConfig struct {
	SchemaVersion     *int                    `yaml:"schema_version"`
	Trunk             *string                 `yaml:"trunk"`
	Mode              *string                 `yaml:"mode"`
	QueuePrefix       *string                 `yaml:"queue_prefix"`
	ReleasePrefix     *string                 `yaml:"release_prefix"`
	Build             *RawBuildConfig         `yaml:"build"`
	ExternalCheck     *RawExternalCheckConfig `yaml:"external_check"`
	PostlandWorkflows []string                `yaml:"postland_workflows"`
	RepoFiles         []string                `yaml:"repo_files"`
	Limits            *RawLimitsConfig        `yaml:"limits"`
	Policy            *RawPolicyConfig        `yaml:"policy"`
}

type RawBuildConfig struct {
	Cmd          *string  `yaml:"cmd"`
	LocalCmd     *string  `yaml:"local_cmd"`
	LocalCheck   *string  `yaml:"local_check"`
	PostlandCmd  *string  `yaml:"postland_cmd"`
	Retries      *int     `yaml:"retries"`
	FlagModes    []string `yaml:"flag_modes"`
	SkipPaths    []string `yaml:"skip_paths"`
	IncludePaths []string `yaml:"include_paths"`
}

type RawExternalCheckConfig struct {
	AppID       *int64  `yaml:"app_id"`
	Name        *string `yaml:"name"`
	WaitMinutes *int    `yaml:"wait_minutes"`
}

type RawLimitsConfig struct {
	MaxLines             *int     `yaml:"max_lines"`
	MaxFiles             *int     `yaml:"max_files"`
	MaxUnintegratedHours *int     `yaml:"max_unintegrated_hours"`
	ReleaseFlagMaxDays   *int     `yaml:"release_flag_max_days"`
	SizeExclude          []string `yaml:"size_exclude"`
}

type RawPolicyConfig struct {
	IssuePattern   *string  `yaml:"issue_pattern"`
	TestPaths      []string `yaml:"test_paths"`
	SkipPatterns   []string `yaml:"skip_patterns"`
	SensitivePaths []string `yaml:"sensitive_paths"`
	AgentLogins    []string `yaml:"agent_logins"`

	RequireSignedCommits *bool `yaml:"require_signed_commits"`
}

type Config struct {
	SchemaVersion     int
	Trunk             string
	Mode              string
	QueuePrefix       string
	ReleasePrefix     string
	Build             BuildConfig
	ExternalCheck     ExternalCheckConfig
	PostlandWorkflows []string
	RepoFiles         []string
	Limits            LimitsConfig
	Policy            PolicyConfig

	SkipPathRes      []*regexp.Regexp
	IncludePathRes   []*regexp.Regexp
	SizeExcludeRes   []*regexp.Regexp
	IssuePatternRe   *regexp.Regexp
	TestPathRes      []*regexp.Regexp
	SkipPatternRes   []*regexp.Regexp
	SensitivePathRes []*regexp.Regexp
}

type BuildConfig struct {
	Cmd          string
	LocalCmd     string
	LocalCheck   string
	PostlandCmd  string
	Retries      int
	FlagModes    []string
	SkipPaths    []string
	IncludePaths []string
}

// ExternalCheckConfig names the check run of another GitHub App that has to pass. Without an AppID there is none.
type ExternalCheckConfig struct {
	AppID       int64
	Name        string
	WaitMinutes int
}

type LimitsConfig struct {
	MaxLines             int
	MaxFiles             int
	MaxUnintegratedHours int
	ReleaseFlagMaxDays   int
	SizeExclude          []string
}

type PolicyConfig struct {
	IssuePattern   string
	TestPaths      []string
	SkipPatterns   []string
	SensitivePaths []string
	AgentLogins    []string

	RequireSignedCommits bool
}

const (
	DefaultTrunk                = "main"
	DefaultMode                 = "queue"
	DefaultQueuePrefix          = "queue/"
	DefaultReleasePrefix        = "release/"
	DefaultBuildCmd             = "make check"
	DefaultMaxLines             = 400
	DefaultExternalWaitMinutes  = 60
	DefaultMaxFiles             = 20
	DefaultMaxUnintegratedHours = 24
	DefaultReleaseFlagMaxDays   = 14
	DefaultIssuePattern         = `(^|[^[:alnum:]_./-])#[0-9]+`
)

func DefaultSkipPaths() []string {
	return []string{`\.md$`}
}

func DefaultSizeExclude() []string {
	return []string{
		`(^|/)(package-lock\.json|pnpm-lock\.yaml|yarn\.lock|bun\.lockb?|poetry\.lock|uv\.lock|Cargo\.lock|go\.sum|Gemfile\.lock)$`,
		`\.(pb\.go|min\.js|min\.css)$`,
		`_pb2\.py$`,
	}
}

func DefaultTestPaths() []string {
	return []string{
		`(^|/)(tests?|__tests__|spec)/`,
		`(_test\.(go|py)|\.(test|spec)\.[cm]?[jt]sx?|Test\.(java|kt)|_spec\.rb)$`,
		`(^|/)test_[^/]*\.py$`,
	}
}

func DefaultSkipPatterns() []string {
	return []string{
		`\b(it|test|describe)\.(skip|only|todo)\(`,
		`\b(xit|xdescribe|fit|fdescribe)\(`,
		`@pytest\.mark\.(skip|xfail)`,
		`pytest\.skip\(`,
		`@unittest\.skip`,
		`\bt\.Skip(Now|f)?\(`,
		`@(Disabled|Ignore)\b`,
	}
}

func DefaultSensitivePaths() []string {
	return []string{
		`^\.github/`,
		`^\.githooks/`,
		`^\.claude/`,
		`^\.tbd/(bin/|config\.yaml$|tbd\.lock$|quarantine$)`,
	}
}

func CompileConfig(raw RawConfig) (*Config, error) {
	if raw.SchemaVersion == nil {
		return nil, errors.New("schema_version is required")
	}
	if *raw.SchemaVersion != CurrentSchemaVersion {
		return nil, fmt.Errorf("unsupported schema_version %d (want %d)", *raw.SchemaVersion, CurrentSchemaVersion)
	}

	cfg := defaultConfig(*raw.SchemaVersion, raw)
	if err := validateBaseConfig(cfg); err != nil {
		return nil, err
	}
	if err := applyBuildConfig(cfg, raw.Build); err != nil {
		return nil, err
	}
	if err := applyExternalCheckConfig(cfg, raw.ExternalCheck); err != nil {
		return nil, err
	}
	if err := applyLimitsConfig(cfg, raw.Limits); err != nil {
		return nil, err
	}
	if err := applyPolicyConfig(cfg, raw.Policy); err != nil {
		return nil, err
	}
	if err := compileConfigRegexes(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func defaultConfig(version int, raw RawConfig) *Config {
	return &Config{
		SchemaVersion: version,
		Trunk:         strOr(raw.Trunk, DefaultTrunk),
		Mode:          strOr(raw.Mode, DefaultMode),
		QueuePrefix:   strOr(raw.QueuePrefix, DefaultQueuePrefix),
		ReleasePrefix: strOr(raw.ReleasePrefix, DefaultReleasePrefix),
		Build: BuildConfig{
			Cmd:       DefaultBuildCmd,
			FlagModes: []string{"default"},
			SkipPaths: DefaultSkipPaths(),
		},
		PostlandWorkflows: cloneStrings(raw.PostlandWorkflows),
		RepoFiles:         cloneStrings(raw.RepoFiles),
		Limits: LimitsConfig{
			MaxLines:             DefaultMaxLines,
			MaxFiles:             DefaultMaxFiles,
			MaxUnintegratedHours: DefaultMaxUnintegratedHours,
			ReleaseFlagMaxDays:   DefaultReleaseFlagMaxDays,
			SizeExclude:          DefaultSizeExclude(),
		},
		Policy: PolicyConfig{
			IssuePattern:   DefaultIssuePattern,
			TestPaths:      DefaultTestPaths(),
			SkipPatterns:   DefaultSkipPatterns(),
			SensitivePaths: DefaultSensitivePaths(),
		},
	}
}

func validateBaseConfig(cfg *Config) error {
	if err := validateRefName("trunk", cfg.Trunk); err != nil {
		return err
	}
	if cfg.Mode != "queue" && cfg.Mode != "direct" {
		return fmt.Errorf("mode must be queue or direct, got %q", cfg.Mode)
	}
	if err := validatePrefix("queue_prefix", cfg.QueuePrefix); err != nil {
		return err
	}
	if err := validatePrefix("release_prefix", cfg.ReleasePrefix); err != nil {
		return err
	}
	if err := rejectEmptyStrings("postland_workflows", cfg.PostlandWorkflows); err != nil {
		return err
	}
	return rejectEmptyStrings("repo_files", cfg.RepoFiles)
}

func applyBuildConfig(cfg *Config, b *RawBuildConfig) error {
	localCmdSet := false
	if b != nil {
		cfg.Build.Cmd = strOr(b.Cmd, cfg.Build.Cmd)
		if b.LocalCmd != nil {
			cfg.Build.LocalCmd = *b.LocalCmd
			localCmdSet = true
		}
		cfg.Build.LocalCheck = strOr(b.LocalCheck, "")
		cfg.Build.PostlandCmd = strOr(b.PostlandCmd, "")
		if b.Retries != nil {
			cfg.Build.Retries = *b.Retries
		}
		if b.FlagModes != nil {
			cfg.Build.FlagModes = cloneStrings(b.FlagModes)
		}
		if b.SkipPaths != nil {
			cfg.Build.SkipPaths = cloneStrings(b.SkipPaths)
		}
		if b.IncludePaths != nil {
			cfg.Build.IncludePaths = cloneStrings(b.IncludePaths)
		}
	}
	if !localCmdSet {
		cfg.Build.LocalCmd = cfg.Build.Cmd
	}
	if cfg.Build.Retries != 0 && cfg.Build.Retries != 1 {
		return fmt.Errorf("build.retries must be 0 or 1, got %d", cfg.Build.Retries)
	}
	if len(cfg.Build.FlagModes) == 0 {
		return errors.New("build.flag_modes must not be empty")
	}
	return rejectEmptyStrings("build.flag_modes", cfg.Build.FlagModes)
}

func applyExternalCheckConfig(cfg *Config, e *RawExternalCheckConfig) error {
	if e == nil {
		return nil
	}
	cfg.ExternalCheck = ExternalCheckConfig{Name: strOr(e.Name, ""), WaitMinutes: DefaultExternalWaitMinutes}
	if e.AppID != nil {
		cfg.ExternalCheck.AppID = *e.AppID
	}
	if e.WaitMinutes != nil {
		cfg.ExternalCheck.WaitMinutes = *e.WaitMinutes
	}
	if err := ValidateExternalCheckArgs(cfg.ExternalCheck.AppID, cfg.ExternalCheck.Name, 0, 0); err != nil {
		return fmt.Errorf("external_check: %w", err)
	}
	return requirePositive("external_check.wait_minutes", cfg.ExternalCheck.WaitMinutes)
}

func applyLimitsConfig(cfg *Config, l *RawLimitsConfig) error {
	if l != nil {
		if l.MaxLines != nil {
			cfg.Limits.MaxLines = *l.MaxLines
		}
		if l.MaxFiles != nil {
			cfg.Limits.MaxFiles = *l.MaxFiles
		}
		if l.MaxUnintegratedHours != nil {
			cfg.Limits.MaxUnintegratedHours = *l.MaxUnintegratedHours
		}
		if l.ReleaseFlagMaxDays != nil {
			cfg.Limits.ReleaseFlagMaxDays = *l.ReleaseFlagMaxDays
		}
		if l.SizeExclude != nil {
			cfg.Limits.SizeExclude = cloneStrings(l.SizeExclude)
		}
	}
	if err := requirePositive("limits.max_lines", cfg.Limits.MaxLines); err != nil {
		return err
	}
	if err := requirePositive("limits.max_files", cfg.Limits.MaxFiles); err != nil {
		return err
	}
	if err := requirePositive("limits.max_unintegrated_hours", cfg.Limits.MaxUnintegratedHours); err != nil {
		return err
	}
	return requirePositive("limits.release_flag_max_days", cfg.Limits.ReleaseFlagMaxDays)
}

func applyPolicyConfig(cfg *Config, p *RawPolicyConfig) error {
	if p != nil {
		if p.IssuePattern != nil {
			cfg.Policy.IssuePattern = *p.IssuePattern
		}
		if p.TestPaths != nil {
			cfg.Policy.TestPaths = cloneStrings(p.TestPaths)
		}
		if p.SkipPatterns != nil {
			cfg.Policy.SkipPatterns = cloneStrings(p.SkipPatterns)
		}
		if p.SensitivePaths != nil {
			cfg.Policy.SensitivePaths = cloneStrings(p.SensitivePaths)
		}
		if p.AgentLogins != nil {
			cfg.Policy.AgentLogins = cloneStrings(p.AgentLogins)
		}
		if p.RequireSignedCommits != nil {
			cfg.Policy.RequireSignedCommits = *p.RequireSignedCommits
		}
	}
	if cfg.Policy.IssuePattern == "" {
		return errors.New("policy.issue_pattern must not be empty")
	}
	return rejectEmptyStrings("policy.agent_logins", cfg.Policy.AgentLogins)
}

func compileConfigRegexes(cfg *Config) error {
	var err error
	if cfg.SkipPathRes, err = compileRegexList("build.skip_paths", cfg.Build.SkipPaths); err != nil {
		return err
	}
	if cfg.IncludePathRes, err = compileRegexList("build.include_paths", cfg.Build.IncludePaths); err != nil {
		return err
	}
	if cfg.SizeExcludeRes, err = compileRegexList("limits.size_exclude", cfg.Limits.SizeExclude); err != nil {
		return err
	}
	if cfg.IssuePatternRe, err = regexp.Compile(cfg.Policy.IssuePattern); err != nil {
		return fmt.Errorf("policy.issue_pattern invalid regex: %w", err)
	}
	if cfg.TestPathRes, err = compileRegexList("policy.test_paths", cfg.Policy.TestPaths); err != nil {
		return err
	}
	if cfg.SkipPatternRes, err = compileRegexList("policy.skip_patterns", cfg.Policy.SkipPatterns); err != nil {
		return err
	}
	cfg.SensitivePathRes, err = compileRegexList("policy.sensitive_paths", cfg.Policy.SensitivePaths)
	return err
}

func MatchesAny(list []*regexp.Regexp, s string) bool {
	for _, re := range list {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func UnionSensitivePatterns(cfgs ...*Config) []*regexp.Regexp {
	seen := make(map[string]bool)
	var out []*regexp.Regexp
	for _, cfg := range cfgs {
		if cfg == nil {
			continue
		}
		for _, re := range cfg.SensitivePathRes {
			expr := re.String()
			if seen[expr] {
				continue
			}
			seen[expr] = true
			out = append(out, re)
		}
	}
	return out
}

func compileRegexList(field string, patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for i, p := range patterns {
		if p == "" {
			return nil, fmt.Errorf("%s[%d] must not be empty", field, i)
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("%s[%d] invalid regex %q: %w", field, i, p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func rejectEmptyStrings(field string, items []string) error {
	for i, s := range items {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s[%d] must not be empty", field, i)
		}
	}
	return nil
}

func validateRefName(field, v string) error {
	if v == "" || strings.HasPrefix(v, "-") || strings.ContainsAny(v, " \t\r\n") || strings.Contains(v, "..") {
		return fmt.Errorf("%s invalid ref name %q", field, v)
	}
	return nil
}

func validatePrefix(field, v string) error {
	if !strings.HasSuffix(v, "/") || len(v) < 2 {
		return fmt.Errorf("%s must end with / and be non-empty, got %q", field, v)
	}
	return validateRefName(field, strings.TrimSuffix(v, "/"))
}

func requirePositive(field string, v int) error {
	if v <= 0 {
		return fmt.Errorf("%s must be > 0, got %d", field, v)
	}
	return nil
}

func strOr(p *string, def string) string {
	if p != nil {
		return *p
	}
	return def
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return []string{}
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}
