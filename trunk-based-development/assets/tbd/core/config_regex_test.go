package core

import (
	"regexp"
	"testing"
)

func TestDefaultPolicyRegexesAreRE2(t *testing.T) {
	patterns := []struct {
		name string
		expr string
	}{
		{"skip_build_paths", `^((mutation-sweep|core-shell-gate|evals|tools|\.tbd|\.githooks|\.github)/.*\.md|trunk-based-development/(SKILL|assets/.*)\.md)$`},
		{"build_paths", `^(mutation-sweep/assets/|mutation-sweep/evals/|core-shell-gate/assets/|core-shell-gate/evals/|trunk-based-development/|provable-glossary/|glossary/|tools/skill-export/|tools/tbd-gen/|tools/tbd-upgrade/|\.tbd/|\.githooks/|evals/|justfile$|\.semgrepignore$|\.github/)`},
		{"size_exclude_locks", `(^|/)(package-lock\.json|pnpm-lock\.yaml|yarn\.lock|bun\.lockb?|poetry\.lock|uv\.lock|Cargo\.lock|go\.sum|Gemfile\.lock)$`},
		{"size_exclude_gen", `\.(pb\.go|min\.js|min\.css)$`},
		{"size_exclude_pb2", `_pb2\.py$`},
		{"issue_pattern", `(^|[^[:alnum:]_./-])#[0-9]+`},
		{"test_paths_dir", `(^|/)(tests?|__tests__|spec)/`},
		{"test_paths_suffix", `(_test\.(go|py)|\.(test|spec)\.[cm]?[jt]sx?|Test\.(java|kt)|_spec\.rb)$`},
		{"test_paths_py", `(^|/)test_[^/]*\.py$`},
		{"skip_js", `\b(it|test|describe)\.(skip|only|todo)\(`},
		{"skip_js_x", `\b(xit|xdescribe|fit|fdescribe)\(`},
		{"skip_pytest_mark", `@pytest\.mark\.(skip|xfail)`},
		{"skip_pytest", `pytest\.skip\(`},
		{"skip_unittest", `@unittest\.skip`},
		{"skip_go", `\bt\.Skip(Now|f)?\(`},
		{"skip_jvm", `@(Disabled|Ignore)\b`},
		{"sensitive_tbd", `^\.tbd/(bin/|config\.yaml$|tbd\.lock$|quarantine$)`},
	}
	for _, tc := range patterns {
		if _, err := regexp.Compile(tc.expr); err != nil {
			t.Errorf("%s failed RE2 compile: %v", tc.name, err)
		}
	}
}
