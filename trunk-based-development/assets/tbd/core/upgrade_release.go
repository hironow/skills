package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const patReleaseVersion = `^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`

func IsReleaseVersion(text string) bool {
	return regexp.MustCompile(patReleaseVersion).MatchString(text)
}

func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ReleaseBinaryName is the name of the release asset for an operating system and a processor.
func ReleaseBinaryName(goos, goarch string) string {
	name := "tbd-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// LockOfRelease makes the lock of a release from the checksums of its binaries, in the lines that sha256sum prints.
func LockOfRelease(version, repo, checksums string) (Lock, error) {
	digests := map[string]string{}
	for line := range strings.Lines(checksums) {
		digest, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		digests[strings.TrimLeft(name, " *")] = digest
	}
	lock := Lock{Release: Release{
		Version: version, ReleaseRepo: repo, TagPrefix: ReleaseTagPrefix,
		SHA256LinuxAMD64:   digests[ReleaseBinaryName("linux", "amd64")],
		SHA256LinuxARM64:   digests[ReleaseBinaryName("linux", "arm64")],
		SHA256DarwinARM64:  digests[ReleaseBinaryName("darwin", "arm64")],
		SHA256WindowsAMD64: digests[ReleaseBinaryName("windows", "amd64")],
	}, External: ReleaseExternal()}
	return lock, lock.Validate()
}

// UpgradeArgs says whether an upgrade was asked for in one of its two ways: by a version, or by a lock.
func UpgradeArgs(lockPath string, args []string) bool {
	if lockPath != "" {
		return len(args) == 0
	}
	return len(args) == 1 && IsReleaseVersion(args[0])
}

// LockInUse reads which release a repository runs, from the lock among its files.
func LockInUse(files map[string]TreeFile) (Release, error) {
	lock, ok := files[LockPath]
	if !ok {
		return Release{}, errors.New(LockPath + " がない。初めて入れるときと v1 から替えるときは、スキルの SKILL.md の手順による")
	}
	return ParseLockOfAnyRelease(string(lock.Data))
}

// InitArgs are the arguments with which a release writes the parts of a repository. Releases that know only one runner do
// not name the other option in their help.
func InitArgs(s InitSettings, help string) []string {
	args := []string{"init", "--mode", s.Mode, "--runs-on", s.RunsOn}
	if strings.Contains(help, "-light-runs-on") {
		args = append(args, "--light-runs-on", s.LightRunsOn)
	}
	return args
}

// CheckNextLock refuses the lock of another version than the one wanted, and one that would move the repository to another
// publisher or change what the version in use is.
func CheckNextLock(current, next Release, version string) error {
	if next.Version != version {
		return fmt.Errorf("lock の版が %s で、%s ではない", next.Version, version)
	}
	if next.ReleaseRepo != current.ReleaseRepo || next.TagPrefix != current.TagPrefix {
		return fmt.Errorf("新しい lock の出どころが %s %s で、今の %s %s と違う",
			next.ReleaseRepo, next.TagPrefix, current.ReleaseRepo, current.TagPrefix)
	}
	if next.Version == current.Version && next != current {
		return fmt.Errorf("版は同じ %s なのに、新しい lock の sha256 が今の lock と違う", version)
	}
	return nil
}

// CheckReleaseBinary compares the digest of the binary for a system with the one that the lock pins.
func CheckReleaseBinary(release Release, goos, goarch, digest string) error {
	want, ok := release.DigestFor(goos, goarch)
	if !ok {
		return fmt.Errorf("%s/%s 用の tbd はない", goos, goarch)
	}
	if digest != want {
		return fmt.Errorf("%s の sha256 が、版 %s の lock と違う", ReleaseBinaryName(goos, goarch), release.Version)
	}
	return nil
}

// UpgradeOutcome is what an upgrade did, and what it found.
type UpgradeOutcome struct {
	Mode      string
	Changed   bool
	Conflicts []string
	// NeedChmod lists the new executables that git on this system would record without the executable bit.
	NeedChmod []string
	Drift     bool
}

// Open says whether the upgrade left a problem that somebody has to solve.
func (o UpgradeOutcome) Open() bool { return len(o.Conflicts) > 0 || o.Drift }

// UpgradeStepsLeft lists every step that remains, including those that tbd cannot see.
func UpgradeStepsLeft(o UpgradeOutcome) []string {
	var steps []string
	add := func(when bool, step string) {
		if when {
			steps = append(steps, step)
		}
	}
	add(len(o.Conflicts) > 0, "競合を解く: "+strings.Join(o.Conflicts, ", "))
	add(len(o.Conflicts) > 0, "競合を解いたら確かめる: bash .tbd/bin/tbd drift（競合が残る間は判定できないので、まだ流していない）")
	add(o.Drift, "tbd drift が挙げた問題を直し、もう一度流す")
	add(len(o.NeedChmod) > 0, "実行権限を付ける: git add --chmod=+x "+strings.Join(o.NeedChmod, " "))
	add(o.Changed, "このリポジトリのテストを動かす")
	add(o.Changed, "lock と部品を、分けずに 1 つの commit にする")
	add(o.Changed, "独立レビューを受ける")
	add(o.Changed && o.Mode == "queue", "bash .tbd/bin/tbd land で出し、人の承認を待つ")
	add(o.Changed && o.Mode == "direct", "人が Reviewed-by を付けて、git push origin で trunk に入れる")
	add(true, "管理者: bash .tbd/bin/tbd apply-github（この版で要るかは、リリースの説明で確かめる）")
	add(true, "このリポジトリの clone ごと、PC ごと: bash .tbd/bin/tbd setup を流し、Claude Code を開き直す")
	add(true, "スキル本体: PC ごとに、入れたときと同じ方法で上げる（例: bunx skills update trunk-based-development --global）")
	return steps
}
