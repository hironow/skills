package core

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func ParseNonEmptyLines(raw string) []string {
	var out []string
	for line := range strings.SplitSeq(raw, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func ParseNULStrings(raw []byte) []string {
	var out []string
	for rec := range bytes.SplitSeq(raw, []byte{0}) {
		if len(rec) > 0 {
			out = append(out, string(rec))
		}
	}
	return out
}

func WithoutGitEnv(env []string, keepConfig bool) []string {
	kept := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			kept = append(kept, kv)
			continue
		}
		if keepConfig && strings.HasPrefix(kv, "GIT_CONFIG") {
			kept = append(kept, kv)
		}
	}
	return kept
}

func WithoutEnvVar(env []string, key string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, key+"=") })
}

func SetEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			out = append(out, prefix+val)
			replaced = true
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, prefix+val)
	}
	return out
}

func FormatGitHubOutput(pairs map[string]string) string {
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		v := pairs[k]
		if strings.ContainsAny(v, "\r\n") {
			const delim = "TBD_EOF_8f3a9c2e"
			b.WriteString(k + "<<" + delim + "\n" + v + "\n" + delim + "\n")
			continue
		}
		b.WriteString(k + "=" + v + "\n")
	}
	return b.String()
}

func FilterGHEnv(env []string, goos string) []string {
	allow := map[string]bool{
		"PATH":                true,
		"HOME":                true,
		"GH_TOKEN":            true,
		"GITHUB_TOKEN":        true,
		"GH_HOST":             true,
		"GH_CONFIG_DIR":       true,
		"GH_ENTERPRISE_TOKEN": true,
		"XDG_CONFIG_HOME":     true,
		"XDG_CACHE_HOME":      true,
		"XDG_STATE_HOME":      true,
		"TMPDIR":              true,
		"TEMP":                true,
		"TMP":                 true,
		"HTTP_PROXY":          true,
		"HTTPS_PROXY":         true,
		"NO_PROXY":            true,
		"http_proxy":          true,
		"https_proxy":         true,
		"no_proxy":            true,
		"SSL_CERT_FILE":       true,
		"SSL_CERT_DIR":        true,
		"SYSTEMROOT":          true,
		"USERPROFILE":         true,
		"APPDATA":             true,
		"LOCALAPPDATA":        true,
		"LANG":                true,
		"LC_ALL":              true,
		"TZ":                  true,
	}
	out := make([]string, 0, len(allow))
	fold := goos == "windows"
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if fold {
			key = strings.ToUpper(key)
		}
		if allow[key] {
			out = append(out, kv)
		}
	}
	return out
}

func SplitRepoSlug(slug string) (owner, repo string, err error) {
	owner, repo, ok := strings.Cut(slug, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", fmt.Errorf("invalid repo slug %q", slug)
	}
	return url.PathEscape(owner), url.PathEscape(repo), nil
}

func EscapeRefSegments(ref string) (string, error) {
	trimmed := strings.TrimSuffix(ref, "/")
	if trimmed == "" {
		return "", errors.New("empty ref")
	}
	parts := strings.Split(trimmed, "/")
	for i, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("invalid ref segment in %q", ref)
		}
		parts[i] = url.PathEscape(p)
	}
	out := strings.Join(parts, "/")
	if strings.HasSuffix(ref, "/") {
		out += "/"
	}
	return out, nil
}

func IsPullRequestMarker(raw []byte) bool {
	return len(raw) > 0 && string(bytes.TrimSpace(raw)) != "null"
}

func IsFailedJobConclusion(conclusion string) bool {
	return conclusion == "failure" || conclusion == "cancelled"
}

func CountSuccessRuns(conclusions []string) int {
	total := 0
	for _, c := range conclusions {
		if c == "success" {
			total++
		}
	}
	return total
}

type RulesetSummary struct {
	ID         int64
	Name       string
	SourceType string
}

func FindRepoRulesetID(list []RulesetSummary, name string) (int64, bool) {
	for _, r := range list {
		if r.Name == name && r.SourceType == "Repository" {
			return r.ID, true
		}
	}
	return 0, false
}

func ParseGitCommitMeta(raw []byte) (parents []string, authorEmail, subject, body string, err error) {
	parts := bytes.SplitN(raw, []byte{0}, 4)
	if len(parts) != 4 {
		return nil, "", "", "", errors.New("unexpected metadata format")
	}
	return strings.Fields(string(parts[0])), string(parts[1]), string(parts[2]), string(parts[3]), nil
}

func ParseGitNumstatZ(raw []byte) []NumstatEntry {
	var out []NumstatEntry
	for rec := range bytes.SplitSeq(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		fields := strings.SplitN(string(rec), "\t", 3)
		if len(fields) != 3 {
			continue
		}
		entry := NumstatEntry{Path: fields[2]}
		if fields[0] == "-" || fields[1] == "-" {
			entry.Binary = true
		} else {
			a, errA := strconv.Atoi(fields[0])
			d, errD := strconv.Atoi(fields[1])
			if errA != nil || errD != nil {
				entry.Binary = true
			} else {
				entry.Added = a
				entry.Deleted = d
			}
		}
		out = append(out, entry)
	}
	return out
}

func ParseGitChangedFilesZ(raw []byte) (all, deleted []string) {
	tokens := bytes.Split(raw, []byte{0})
	for i := 0; i+1 < len(tokens); i += 2 {
		status := string(tokens[i])
		p := string(tokens[i+1])
		if status == "" || p == "" {
			continue
		}
		all = append(all, p)
		if status == "D" {
			deleted = append(deleted, p)
		}
	}
	return all, deleted
}

func FindRemoteOnlyBranch(refsOut, name string) string {
	for line := range strings.SplitSeq(refsOut, "\n") {
		if _, after, ok := strings.Cut(line, "/"); ok && after == name {
			return line
		}
	}
	return ""
}

// ApplyRunsOn sets the runners of a workflow template, which marks the jobs that only judge and push as light jobs.
func ApplyRunsOn(data []byte, runsOn, lightRunsOn string) []byte {
	const line = "runs-on: " + DefaultRunsOn
	runsOn = cmp.Or(runsOn, DefaultRunsOn)
	return []byte(strings.NewReplacer(
		line+" # light job", "runs-on: "+cmp.Or(lightRunsOn, runsOn),
		line, "runs-on: "+runsOn,
	).Replace(string(data)))
}

func TailNonEmptyLines(s string, n int) []string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

const (
	patTerminalSequence = "\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b\n]*(?:\x07|\x1b\\\\)?|[ -/]*[0-~])"
	patHTTPStatus       = `\bHTTP [0-9]{3}\b`
)

func StripTerminalControls(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, regexp.MustCompile(patTerminalSequence).ReplaceAllString(s, ""))
}

const (
	GHUnknownFlag        = "unknown flag"
	GHBranchNotProtected = "Branch not protected"
)

// GHFailureReason picks a known reason out of gh's stderr; the rest of it may hold a secret and is never shown.
func GHFailureReason(stderr string) string {
	for _, known := range []string{GHUnknownFlag, GHBranchNotProtected, "terminal escape sequences"} {
		if strings.Contains(stderr, known) {
			return known
		}
	}
	return regexp.MustCompile(patHTTPStatus).FindString(stderr)
}
