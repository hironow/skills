package core

import (
	"fmt"
	"strings"
	"time"
)

const MaxQuarantineDays = 3

type FlagEntry struct {
	Name     string
	Type     string
	Issue    string
	Owner    string
	RemoveBy string
	Line     int
}

type QuarantineEntry struct {
	TestID  string
	Issue   string
	Owner   string
	Expires string
	Line    int
}

func ParseFlags(data string) ([]FlagEntry, error) {
	var out []FlagEntry
	seen := make(map[string]bool)
	for i, raw := range strings.Split(data, "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 5 {
			return nil, fmt.Errorf("flags:%d: expected 5 columns (name type issue owner remove_by), got %d", lineNo, len(fields))
		}
		kind := fields[1]
		switch kind {
		case "release", "ops", "experiment", "permission":
		default:
			return nil, fmt.Errorf("flags:%d: unknown type %q", lineNo, kind)
		}
		if _, err := ParseDateDays(fields[4]); err != nil {
			return nil, fmt.Errorf("flags:%d: invalid remove_by %q", lineNo, fields[4])
		}
		if seen[fields[0]] {
			return nil, fmt.Errorf("flags:%d: duplicate flag %q", lineNo, fields[0])
		}
		seen[fields[0]] = true
		out = append(out, FlagEntry{
			Name:     fields[0],
			Type:     kind,
			Issue:    fields[2],
			Owner:    fields[3],
			RemoveBy: fields[4],
			Line:     lineNo,
		})
	}
	return out, nil
}

func ParseQuarantine(data string) ([]QuarantineEntry, error) {
	var out []QuarantineEntry
	seen := make(map[string]bool)
	for i, raw := range strings.Split(data, "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return nil, fmt.Errorf("quarantine:%d: expected 4 columns (test-id issue owner expires), got %d", lineNo, len(fields))
		}
		if _, err := ParseDateDays(fields[3]); err != nil {
			return nil, fmt.Errorf("quarantine:%d: invalid expires %q", lineNo, fields[3])
		}
		if seen[fields[0]] {
			return nil, fmt.Errorf("quarantine:%d: duplicate test-id %q", lineNo, fields[0])
		}
		seen[fields[0]] = true
		out = append(out, QuarantineEntry{
			TestID:  fields[0],
			Issue:   fields[1],
			Owner:   fields[2],
			Expires: fields[3],
			Line:    lineNo,
		})
	}
	return out, nil
}

func ExtractQuarantineIDs(data string) []string {
	var ids []string
	for raw := range strings.SplitSeq(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ids = append(ids, strings.Fields(line)[0])
	}
	return ids
}

func FlagAuditIssues(entries []FlagEntry, todayDays, maxReleaseDays int) []string {
	var issues []string
	for _, e := range entries {
		due, err := ParseDateDays(e.RemoveBy)
		if err != nil {
			issues = append(issues, fmt.Sprintf("flag %s has invalid date %s", e.Name, e.RemoveBy))
			continue
		}
		if due < todayDays {
			issues = append(issues, fmt.Sprintf("flag %s (%s, owner %s) expired on %s", e.Name, e.Type, e.Owner, e.RemoveBy))
		} else if e.Type == "release" && due-todayDays > maxReleaseDays {
			issues = append(issues, fmt.Sprintf("release flag %s remove_by %s exceeds %d days", e.Name, e.RemoveBy, maxReleaseDays))
		}
	}
	return issues
}

func QuarantineAuditIssues(entries []QuarantineEntry, todayDays int) []string {
	var issues []string
	for _, e := range entries {
		exp, err := ParseDateDays(e.Expires)
		if err != nil {
			issues = append(issues, fmt.Sprintf("quarantine %s has invalid date %s", e.TestID, e.Expires))
			continue
		}
		if exp < todayDays {
			issues = append(issues, fmt.Sprintf("quarantine %s (owner %s) expired on %s", e.TestID, e.Owner, e.Expires))
		} else if exp-todayDays > MaxQuarantineDays {
			issues = append(issues, fmt.Sprintf("quarantine %s expires %s exceeds %d days", e.TestID, e.Expires, MaxQuarantineDays))
		}
	}
	return issues
}

// ParseDateDays returns how many days after 1970-01-01 a date such as 2026-12-31 is.
func ParseDateDays(s string) (int, error) {
	day, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return 0, err
	}
	return int(day.Unix() / (24 * 60 * 60)), nil
}
