package core

import (
	"bytes"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// TreeFile is one file as git stores it; Mode is git's tree mode.
type TreeFile struct {
	Data []byte
	Mode string
}

type UpgradeAction int

const (
	UpgradeKeep UpgradeAction = iota
	UpgradeWrite
	UpgradeDelete
	UpgradeMerge
	UpgradeConflict
)

func (a UpgradeAction) String() string {
	return [...]string{"keep", "write", "delete", "merge", "conflict"}[a]
}

type UpgradeChange struct {
	Path   string
	Action UpgradeAction
	// New is the new release's template; it is empty when that release has none.
	New TreeFile
	// Merged is what the caller's merge of both changes gave; it may hold conflict markers.
	Merged []byte
	// Reason says why a Conflict needs a person.
	Reason string
}

// PlanUpgrade compares every template of the old and the new release with the repository's own file. What only v1 installed
// counts as a template that the new release dropped. The new release's lock goes in with its templates.
func PlanUpgrade(base, ours, theirs map[string]TreeFile, lock []byte) []UpgradeChange {
	base, theirs = maps.Clone(base), maps.Clone(theirs)
	base[LockPath], theirs[LockPath] = ours[LockPath], TreeFile{Data: lock}
	for _, path := range V1Files() {
		if left, ok := ours[path]; ok && !configNames(ours[ConfigPath].Data, path) {
			base[path] = left
		}
	}
	paths := maps.Clone(base)
	maps.Copy(paths, theirs)
	var changes []UpgradeChange
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		action, reason := decideUpgrade(fileAt(base, path), fileAt(ours, path), fileAt(theirs, path))
		changes = append(changes, UpgradeChange{Path: path, Action: action, New: theirs[path], Reason: reason})
	}
	return changes
}

// configNames says whether the config names path, as repo_files does for a script of the repository's own. Any mention
// counts: keeping a file that nobody needs is the smaller mistake.
func configNames(config []byte, path string) bool {
	return regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(path) + `($|[^\w.-])`).Match(config)
}

func fileAt(files map[string]TreeFile, path string) *TreeFile {
	if f, ok := files[path]; ok {
		return &f
	}
	return nil
}

func decideUpgrade(base, ours, theirs *TreeFile) (UpgradeAction, string) {
	switch {
	case sameFile(base, theirs), sameFile(ours, theirs):
		return UpgradeKeep, ""
	case ours != nil && !strings.HasPrefix(ours.Mode, "100"):
		return UpgradeConflict, "ふつうのファイルではない（mode " + ours.Mode + "）"
	case sameFile(ours, base) && theirs == nil:
		return UpgradeDelete, ""
	case sameFile(ours, base):
		return UpgradeWrite, ""
	case ours == nil:
		return UpgradeConflict, "このリポジトリでは消してあるが、新しい版で変わった"
	case theirs == nil:
		return UpgradeConflict, "新しい版ではなくなったが、このリポジトリで直してある"
	case base == nil:
		return UpgradeConflict, "新しい版が置く場所に、別のファイルがある"
	}
	return UpgradeMerge, ""
}

func sameFile(a, b *TreeFile) bool {
	if a == nil || b == nil {
		return a == b
	}
	return bytes.Equal(a.Data, b.Data)
}

// Executable says whether tbd needs the file at path to be executable: its shims and its git hooks.
func Executable(path string) bool {
	return strings.HasPrefix(path, ".tbd/bin/") || strings.HasPrefix(path, ".githooks/")
}

// FormatUpgradeChanges names every file that the plan touches, and why a person has to look at it.
func FormatUpgradeChanges(changes []UpgradeChange) []string {
	names := map[UpgradeAction]string{
		UpgradeWrite: "新しい版にした", UpgradeDelete: "消した", UpgradeMerge: "両方の変更を合わせた", UpgradeConflict: "競合",
	}
	var lines []string
	for _, c := range changes {
		if name, touched := names[c.Action]; touched {
			lines = append(lines, strings.TrimRight("  "+name+": "+c.Path+" "+c.Reason, " "))
		}
	}
	return lines
}

// UpgradeChangesToShow picks the workflows and the conflicts whose difference from the new template a person has to see.
func UpgradeChangesToShow(changes []UpgradeChange) []UpgradeChange {
	return slices.DeleteFunc(slices.Clone(changes), func(c UpgradeChange) bool {
		return c.New.Data == nil || c.Action != UpgradeConflict && !strings.HasPrefix(c.Path, WorkflowsDir)
	})
}

// UpgradeChanges says whether the plan touches any file.
func UpgradeChanges(changes []UpgradeChange) bool {
	return slices.ContainsFunc(changes, func(c UpgradeChange) bool { return c.Action != UpgradeKeep })
}

// UpgradeConflicts lists the paths that need a person.
func UpgradeConflicts(changes []UpgradeChange) []string {
	var paths []string
	for _, c := range changes {
		if c.Action == UpgradeConflict {
			paths = append(paths, c.Path)
		}
	}
	return paths
}

// UpgradeNeedsChmod lists the new executables that git on Windows records without the executable bit.
func UpgradeNeedsChmod(changes []UpgradeChange, ours map[string]TreeFile, goos string) []string {
	var paths []string
	for _, c := range changes {
		if _, tracked := ours[c.Path]; goos == "windows" && c.Action == UpgradeWrite && !tracked && Executable(c.Path) {
			paths = append(paths, c.Path)
		}
	}
	return paths
}

// InitSettings are the answers `tbd init` needs to write the templates this repository started from.
type InitSettings struct{ Mode, RunsOn, LightRunsOn string }

const (
	patModeLine   = `(?m)^mode:[ \t]*["']?(queue|direct)\b`
	patRunsOnLine = `(?m)^[ \t]+runs-on:[ \t]*(\S.*?)[ \t]*$`
)

// ReadInitSettings takes the runner of the light jobs from tbd-approve, whose only job is one, and the runner of the
// others from the first job of another workflow, which never is.
func ReadInitSettings(files map[string]TreeFile) (InitSettings, error) {
	mode := regexp.MustCompile(patModeLine).FindSubmatch(files[ConfigPath].Data)
	if mode == nil {
		return InitSettings{}, errors.New(ConfigPath + " に mode（queue か direct）がない")
	}
	runsOnLine := regexp.MustCompile(patRunsOnLine)
	approve := WorkflowsDir + "tbd-approve.yaml"
	runsOn := DefaultRunsOn
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if !strings.HasPrefix(path, WorkflowsDir+"tbd-") || path == approve {
			continue
		}
		if found := runsOnLine.FindSubmatch(files[path].Data); found != nil {
			runsOn = string(found[1])
			break
		}
	}
	light := runsOn
	if found := runsOnLine.FindSubmatch(files[approve].Data); found != nil {
		light = string(found[1])
	}
	return InitSettings{Mode: string(mode[1]), RunsOn: runsOn, LightRunsOn: light}, nil
}
