package core

import (
	"fmt"
	"strconv"
	"strings"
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
		fields := strings.Fields(line)
		if len(fields) > 0 {
			ids = append(ids, fields[0])
		}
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

func ParseDateDays(s string) (int, error) {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return 0, fmt.Errorf("invalid date %q", s)
	}
	y, err := strconv.Atoi(s[0:4])
	if err != nil {
		return 0, err
	}
	m, err := strconv.Atoi(s[5:7])
	if err != nil {
		return 0, err
	}
	d, err := strconv.Atoi(s[8:10])
	if err != nil {
		return 0, err
	}
	if m < 1 || m > 12 || d < 1 || d > daysInMonth(y, m) {
		return 0, fmt.Errorf("invalid date %q", s)
	}
	return civilToDays(y, m, d), nil
}

func daysInMonth(y, m int) int {
	switch m {
	case 4, 6, 9, 11:
		return 30
	case 2:
		if (y%4 == 0 && y%100 != 0) || y%400 == 0 {
			return 29
		}
		return 28
	default:
		return 31
	}
}

func civilToDays(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 && y%400 != 0 {
		era--
	}
	yoe := y - era*400
	mp := m - 3
	if m <= 2 {
		mp = m + 9
	}
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}
