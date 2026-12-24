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
	// UpgradeAlign keeps the repository's file, but for the actions/checkout that the lock pins.
	UpgradeAlign
	UpgradeConflict
)

func (a UpgradeAction) String() string {
	return [...]string{"keep", "write", "delete", "merge", "align", "conflict"}[a]
}

type UpgradeChange struct {
	Path   string
	Action UpgradeAction
	// Base is the old release's template, and Ours the repository's file; both use the actions/checkout that the lock pins.
	Base, Ours TreeFile
	// New is the new release's template; it is empty when that release has none.
	New TreeFile
	// Merged is what the caller's merge of both changes gave; it may hold conflict markers.
	Merged []byte
	// Reason says why a Conflict needs a person.
	Reason string
	// CheckoutMoves says which actions/checkout the repository's file used and uses now.
	CheckoutMoves []string
}

// PlanUpgrade compares every template of the old and the new release with the repository's own file. What only v1 installed
// counts as a template that the new release dropped. The new release's lock goes in with its templates. What the old template
// and the repository's file pin of actions/checkout is no difference between them: the lock decides it.
func PlanUpgrade(base, ours, theirs map[string]TreeFile, lock []byte, pins External) []UpgradeChange {
	found := ours
	base, ours, theirs = alignWorkflows(base, pins), alignWorkflows(ours, pins), maps.Clone(theirs)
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
		if action == UpgradeKeep && !bytes.Equal(ours[path].Data, found[path].Data) {
			action = UpgradeAlign
		}
		change := UpgradeChange{Path: path, Action: action, Base: base[path], Ours: ours[path], New: theirs[path], Reason: reason}
		if action == UpgradeWrite || action == UpgradeMerge || action == UpgradeAlign {
			change.CheckoutMoves = CheckoutMoves(found[path].Data, pins)
		}
		changes = append(changes, change)
	}
	return changes
}

// alignWorkflows returns the files with the pinned actions/checkout in the workflows.
func alignWorkflows(files map[string]TreeFile, pins External) map[string]TreeFile {
	files = maps.Clone(files)
	for path, f := range files {
		if strings.HasPrefix(path, WorkflowsDir) {
			files[path] = TreeFile{Data: AlignCheckout(f.Data, pins), Mode: f.Mode}
		}
	}
	return files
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

// FormatUpgradeChanges names every file that the plan touches, why a person has to look at it, and every actions/checkout
// that it replaces: the repository may have used a newer one.
func FormatUpgradeChanges(changes []UpgradeChange) []string {
	names := map[UpgradeAction]string{
		UpgradeWrite: "新しい版にした", UpgradeDelete: "消した", UpgradeMerge: "両方の変更を合わせた",
		UpgradeAlign: "actions/checkout を lock の版にした", UpgradeConflict: "競合",
	}
	var lines, moves []string
	for _, c := range changes {
		if name, touched := names[c.Action]; touched {
			lines = append(lines, strings.TrimRight("  "+name+": "+c.Path+" "+c.Reason, " "))
		}
		for _, move := range c.CheckoutMoves {
			moves = append(moves, "  actions/checkout: "+move)
		}
	}
	slices.Sort(moves)
	return append(lines, slices.Compact(moves)...)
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
