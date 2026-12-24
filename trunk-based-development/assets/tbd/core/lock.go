package core

import (
	"fmt"
	"regexp"
	"strings"
)

// Release says where a release of tbd is, and what its binary for each system must be.
type Release struct {
	Version            string
	ReleaseRepo        string
	TagPrefix          string
	SHA256LinuxAMD64   string
	SHA256LinuxARM64   string
	SHA256DarwinARM64  string
	SHA256WindowsAMD64 string
}

type Lock struct {
	Release
	External
}

const (
	patSHA256      = `^[0-9a-f]{64}$`
	patReleaseRepo = `^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`
	// patSafeLockVal allows no two dots in a row.
	patSafeLockVal = `^(\.?[A-Za-z0-9_/+-]+)+\.?$`
)

// lockField is one line of the lock: its key, where its value belongs, and the pattern that the value has to match.
type lockField struct {
	key     string
	value   *string
	pattern string
}

func (r *Release) fields() []lockField {
	return []lockField{
		{"version", &r.Version, patSafeLockVal},
		{"release_repo", &r.ReleaseRepo, patReleaseRepo},
		{"tag_prefix", &r.TagPrefix, patSafeLockVal},
		{"sha256_linux_amd64", &r.SHA256LinuxAMD64, patSHA256},
		{"sha256_linux_arm64", &r.SHA256LinuxARM64, patSHA256},
		{"sha256_darwin_arm64", &r.SHA256DarwinARM64, patSHA256},
		{"sha256_windows_amd64", &r.SHA256WindowsAMD64, patSHA256},
	}
}

func (l *Lock) fields() []lockField { return append(l.Release.fields(), l.External.fields()...) }

func ParseLock(data string) (Lock, error) {
	var lock Lock
	if err := parseLock(data, lock.fields(), true); err != nil {
		return Lock{}, err
	}
	return lock, nil
}

// ParseLockOfAnyRelease reads the lock of an older or a newer release, which may have keys that this tbd does not know. It
// takes only what says which tbd to run.
func ParseLockOfAnyRelease(data string) (Release, error) {
	var release Release
	if err := parseLock(data, release.fields(), false); err != nil {
		return Release{}, err
	}
	return release, nil
}

func parseLock(data string, fields []lockField, strict bool) error {
	seen := make(map[string]bool)
	for i, raw := range strings.Split(data, "\n") {
		lineNo := i + 1
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			if !strict {
				continue
			}
			return fmt.Errorf("tbd.lock:%d: expected key=value", lineNo)
		}
		if seen[key] {
			return fmt.Errorf("tbd.lock:%d: duplicate key %q", lineNo, key)
		}
		seen[key] = true
		if known := setLockField(fields, key, val); !known && strict {
			return fmt.Errorf("tbd.lock:%d: unknown key %q", lineNo, key)
		}
	}
	return checkLockFields(fields)
}

func (l Lock) Validate() error { return checkLockFields(l.fields()) }

func checkLockFields(fields []lockField) error {
	for _, f := range fields {
		if !regexp.MustCompile(f.pattern).MatchString(*f.value) {
			return fmt.Errorf("tbd.lock: invalid %s %q", f.key, *f.value)
		}
	}
	return nil
}

func setLockField(fields []lockField, key, val string) (known bool) {
	for _, f := range fields {
		if f.key == key {
			*f.value = val
			return true
		}
	}
	return false
}

func (r Release) DigestFor(goos, goarch string) (string, bool) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return r.SHA256LinuxAMD64, true
	case "linux/arm64":
		return r.SHA256LinuxARM64, true
	case "darwin/arm64":
		return r.SHA256DarwinARM64, true
	case "windows/amd64":
		return r.SHA256WindowsAMD64, true
	default:
		return "", false
	}
}

func FormatLock(lock Lock) string {
	var b strings.Builder
	b.WriteString("# Managed by tbd. Do not edit manually.\n")
	for _, f := range lock.fields() {
		b.WriteString(f.key + "=" + *f.value + "\n")
	}
	return b.String()
}
