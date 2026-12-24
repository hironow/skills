package core

import (
	"fmt"
	"regexp"
	"strings"
)

type Lock struct {
	Version            string
	ReleaseRepo        string
	TagPrefix          string
	SHA256LinuxAMD64   string
	SHA256LinuxARM64   string
	SHA256DarwinARM64  string
	SHA256WindowsAMD64 string
}

const (
	patSHA256      = `^[0-9a-f]{64}$`
	patReleaseRepo = `^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`
	patSafeLockVal = `^[A-Za-z0-9._/+-]+$`
)

func ParseLock(data string) (Lock, error) { return parseLock(data, true) }

// ParseLockOfAnyRelease reads the lock of an older or a newer release, which may have keys that this tbd does not know. It
// takes only what says which tbd to run.
func ParseLockOfAnyRelease(data string) (Lock, error) { return parseLock(data, false) }

func parseLock(data string, strict bool) (Lock, error) {
	var lock Lock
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
			return Lock{}, fmt.Errorf("tbd.lock:%d: expected key=value", lineNo)
		}
		if seen[key] {
			return Lock{}, fmt.Errorf("tbd.lock:%d: duplicate key %q", lineNo, key)
		}
		seen[key] = true
		switch key {
		case "version":
			lock.Version = val
		case "release_repo":
			lock.ReleaseRepo = val
		case "tag_prefix":
			lock.TagPrefix = val
		case "sha256_linux_amd64":
			lock.SHA256LinuxAMD64 = val
		case "sha256_linux_arm64":
			lock.SHA256LinuxARM64 = val
		case "sha256_darwin_arm64":
			lock.SHA256DarwinARM64 = val
		case "sha256_windows_amd64":
			lock.SHA256WindowsAMD64 = val
		default:
			if strict {
				return Lock{}, fmt.Errorf("tbd.lock:%d: unknown key %q", lineNo, key)
			}
		}
	}
	if err := lock.Validate(); err != nil {
		return Lock{}, err
	}
	return lock, nil
}

func (l Lock) Validate() error {
	reSafeLockVal := regexp.MustCompile(patSafeLockVal)
	reReleaseRepo := regexp.MustCompile(patReleaseRepo)
	reSHA256 := regexp.MustCompile(patSHA256)
	if !reSafeLockVal.MatchString(l.Version) || strings.Contains(l.Version, "..") {
		return fmt.Errorf("tbd.lock: invalid version %q", l.Version)
	}
	if !reReleaseRepo.MatchString(l.ReleaseRepo) {
		return fmt.Errorf("tbd.lock: invalid release_repo %q", l.ReleaseRepo)
	}
	if !reSafeLockVal.MatchString(l.TagPrefix) || strings.Contains(l.TagPrefix, "..") {
		return fmt.Errorf("tbd.lock: invalid tag_prefix %q", l.TagPrefix)
	}
	digests := []struct {
		key string
		val string
	}{
		{"sha256_linux_amd64", l.SHA256LinuxAMD64},
		{"sha256_linux_arm64", l.SHA256LinuxARM64},
		{"sha256_darwin_arm64", l.SHA256DarwinARM64},
		{"sha256_windows_amd64", l.SHA256WindowsAMD64},
	}
	for _, d := range digests {
		if !reSHA256.MatchString(d.val) {
			return fmt.Errorf("tbd.lock: %s must be 64 lowercase hex chars", d.key)
		}
	}
	return nil
}

func (l Lock) DigestFor(goos, goarch string) (string, bool) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return l.SHA256LinuxAMD64, true
	case "linux/arm64":
		return l.SHA256LinuxARM64, true
	case "darwin/arm64":
		return l.SHA256DarwinARM64, true
	case "windows/amd64":
		return l.SHA256WindowsAMD64, true
	default:
		return "", false
	}
}

func FormatLock(l Lock) string {
	var b strings.Builder
	b.WriteString("# Managed by tbd. Do not edit manually.\n")
	b.WriteString("version=" + l.Version + "\n")
	b.WriteString("release_repo=" + l.ReleaseRepo + "\n")
	b.WriteString("tag_prefix=" + l.TagPrefix + "\n")
	b.WriteString("sha256_linux_amd64=" + l.SHA256LinuxAMD64 + "\n")
	b.WriteString("sha256_linux_arm64=" + l.SHA256LinuxARM64 + "\n")
	b.WriteString("sha256_darwin_arm64=" + l.SHA256DarwinARM64 + "\n")
	b.WriteString("sha256_windows_amd64=" + l.SHA256WindowsAMD64 + "\n")
	return b.String()
}
