package core

import (
	"slices"
	"strings"
	"testing"
)

func someRelease(version string) Release {
	return Release{
		Version: version, ReleaseRepo: "o/r", TagPrefix: "tbd/v",
		SHA256LinuxAMD64: SHA256Hex([]byte("la " + version)), SHA256LinuxARM64: SHA256Hex([]byte("lr " + version)),
		SHA256DarwinARM64: SHA256Hex([]byte("da " + version)), SHA256WindowsAMD64: SHA256Hex([]byte("wa " + version)),
	}
}

func TestParseLockOfAnyRelease(t *testing.T) {
	release := someRelease("2.0.0")
	newer := FormatLock(Lock{Release: release, External: ReleaseExternal()}) + "later=9.9.9\nno value\n"
	if got, err := ParseLockOfAnyRelease(newer); err != nil || got != release {
		t.Errorf("a lock with what this tbd does not know = %+v, %v", got, err)
	}
	if _, err := ParseLock(FormatLock(Lock{Release: release, External: ReleaseExternal()}) + "later=9.9.9\n"); err == nil {
		t.Error("ParseLock must refuse a key it does not know")
	}
	for name, text := range map[string]string{
		"a missing digest": strings.Replace(FormatLock(Lock{Release: release}), "sha256_linux_arm64=", "other=", 1),
		"a version twice":  FormatLock(Lock{Release: release}) + "version=3.0.0\n",
		"a bad repository": strings.Replace(FormatLock(Lock{Release: release}), "o/r", "o/r/x", 1),
	} {
		if _, err := ParseLockOfAnyRelease(text); err == nil {
			t.Errorf("accepted a lock with %s", name)
		}
	}
}

func TestLockOfRelease(t *testing.T) {
	want := someRelease("2.0.0")
	checksums := want.SHA256LinuxAMD64 + "  tbd-linux-amd64\n" + want.SHA256LinuxARM64 + " *tbd-linux-arm64\r\n" +
		want.SHA256DarwinARM64 + "  tbd-darwin-arm64\n" + want.SHA256WindowsAMD64 + "  tbd-windows-amd64.exe\n"
	if got, err := LockOfRelease("2.0.0", "o/r", checksums); err != nil || got != (Lock{Release: want, External: ReleaseExternal()}) {
		t.Errorf("LockOfRelease = %+v, %v", got, err)
	}
	for name, text := range map[string]string{
		"no checksum for one system": strings.Replace(checksums, "tbd-darwin-arm64", "tbd-darwin-amd64", 1),
		"a cut checksum":             checksums[1:],
	} {
		if _, err := LockOfRelease("2.0.0", "o/r", text); err == nil {
			t.Errorf("made a lock from %s", name)
		}
	}
}

func TestCheckNextLock(t *testing.T) {
	current := someRelease("1.0.0")
	if err := CheckNextLock(current, someRelease("2.0.0"), "2.0.0"); err != nil {
		t.Error(err)
	}
	if err := CheckNextLock(current, current, "1.0.0"); err != nil {
		t.Errorf("the lock in use: %v", err)
	}
	otherRepo, otherPrefix, sameVersion := someRelease("2.0.0"), someRelease("2.0.0"), someRelease("1.0.0")
	otherRepo.ReleaseRepo = "o/fork"
	otherPrefix.TagPrefix = "v"
	sameVersion.SHA256DarwinARM64 = SHA256Hex([]byte("other"))
	for name, next := range map[string]Release{"repository": otherRepo, "tag prefix": otherPrefix, "digest for the same version": sameVersion} {
		if err := CheckNextLock(current, next, next.Version); err == nil {
			t.Errorf("a lock with another %s was accepted", name)
		}
	}
	if err := CheckNextLock(current, someRelease("3.0.0"), "2.0.0"); err == nil {
		t.Error("the lock of another version was accepted")
	}
}

func TestCheckReleaseBinary(t *testing.T) {
	release := someRelease("1.0.0")
	for _, tt := range []struct{ goos, goarch, data, name string }{
		{"linux", "amd64", "la 1.0.0", "tbd-linux-amd64"},
		{"linux", "arm64", "lr 1.0.0", "tbd-linux-arm64"},
		{"darwin", "arm64", "da 1.0.0", "tbd-darwin-arm64"},
		{"windows", "amd64", "wa 1.0.0", "tbd-windows-amd64.exe"},
	} {
		if got := ReleaseBinaryName(tt.goos, tt.goarch); got != tt.name {
			t.Errorf("ReleaseBinaryName(%s, %s) = %s", tt.goos, tt.goarch, got)
		}
		if err := CheckReleaseBinary(release, tt.goos, tt.goarch, SHA256Hex([]byte(tt.data))); err != nil {
			t.Error(err)
		}
		if err := CheckReleaseBinary(release, tt.goos, tt.goarch, SHA256Hex([]byte("other"))); err == nil {
			t.Errorf("a changed %s was accepted", tt.name)
		}
	}
	if err := CheckReleaseBinary(release, "plan9", "386", ""); err == nil {
		t.Error("a system tbd has no binary for was accepted")
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for text, want := range map[string]bool{
		"0.1.0": true, "0.1.0-rc.3": true, "10.20.30": true,
		"": false, "v0.1.0": false, "0.1": false, "-R": false, "0.1.0/..": false, "0.1.0\n": false,
	} {
		if got := IsReleaseVersion(text); got != want {
			t.Errorf("IsReleaseVersion(%q) = %v", text, got)
		}
	}
}

func TestUpgradeStepsLeft(t *testing.T) {
	has := func(steps []string, text string) bool {
		return slices.ContainsFunc(steps, func(s string) bool { return strings.Contains(s, text) })
	}
	queue := UpgradeOutcome{Mode: "queue", Changed: true, Conflicts: []string{"a.yaml"}, NeedChmod: []string{".githooks/new"}}
	full := UpgradeStepsLeft(queue)
	for _, text := range []string{"a.yaml", "tbd drift", "git add --chmod=+x .githooks/new", "1 つの commit", "独立レビュー", "tbd land", "apply-github", "tbd setup", "skills update"} {
		if !has(full, text) {
			t.Errorf("the queue steps do not name %q:\n%s", text, strings.Join(full, "\n"))
		}
	}
	direct := UpgradeStepsLeft(UpgradeOutcome{Mode: "direct", Changed: true, Drift: true})
	if has(direct, "tbd land") || !has(direct, "git push origin") || !has(direct, "tbd drift") {
		t.Errorf("direct mode lands by a push:\n%s", strings.Join(direct, "\n"))
	}
	if has(direct, "競合") || has(direct, "chmod") {
		t.Errorf("steps for what did not happen:\n%s", strings.Join(direct, "\n"))
	}
	if same := UpgradeStepsLeft(UpgradeOutcome{Mode: "queue"}); has(same, "commit") || !has(same, "apply-github") || !has(same, "tbd setup") {
		t.Errorf("nothing changed, so there is nothing to commit:\n%s", strings.Join(same, "\n"))
	}
	if same := UpgradeStepsLeft(UpgradeOutcome{Mode: "direct"}); has(same, "git push origin") {
		t.Errorf("nothing changed, so there is nothing to push:\n%s", strings.Join(same, "\n"))
	}
	if !queue.Open() || !(UpgradeOutcome{Drift: true}).Open() || (UpgradeOutcome{Changed: true}).Open() {
		t.Error("only a conflict and drift need somebody")
	}
}

func TestLockInUse(t *testing.T) {
	release := someRelease("1.0.0")
	if got, err := LockInUse(map[string]TreeFile{LockPath: {Data: []byte(FormatLock(Lock{Release: release}) + "later=1\n")}}); err != nil || got != release {
		t.Errorf("LockInUse = %+v, %v", got, err)
	}
	if _, err := LockInUse(map[string]TreeFile{}); err == nil || !strings.Contains(err.Error(), "SKILL.md") {
		t.Errorf("a repository without a lock: %v", err)
	}
}

func TestInitArgs(t *testing.T) {
	settings := InitSettings{Mode: "queue", RunsOn: "[self-hosted, Linux]", LightRunsOn: "ubuntu-slim"}
	one := []string{"init", "--mode", "queue", "--runs-on", "[self-hosted, Linux]"}
	if got := InitArgs(settings, "Usage of init:\n  -mode string\n  -runs-on string\n"); !slices.Equal(got, one) {
		t.Errorf("a release with one runner: %q", got)
	}
	if got := InitArgs(settings, "  -light-runs-on string\n  -runs-on string\n"); !slices.Equal(got, append(one, "--light-runs-on", "ubuntu-slim")) {
		t.Errorf("a release with a runner for light jobs: %q", got)
	}
}

func TestUpgradeArgs(t *testing.T) {
	for _, tt := range []struct {
		lock string
		args []string
		want bool
	}{
		{"", []string{"1.0.0"}, true},
		{"tbd.lock", nil, true},
		{"", nil, false},
		{"", []string{"v1.0.0"}, false},
		{"", []string{"1.0.0", "2.0.0"}, false},
		{"tbd.lock", []string{"1.0.0"}, false},
	} {
		if got := UpgradeArgs(tt.lock, tt.args); got != tt.want {
			t.Errorf("UpgradeArgs(%q, %q) = %v", tt.lock, tt.args, got)
		}
	}
}
