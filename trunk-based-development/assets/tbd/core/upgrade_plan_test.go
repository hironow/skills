package core

import (
	"slices"
	"strings"
	"testing"
)

func TestDecide(t *testing.T) {
	file := func(text string) *TreeFile { return &TreeFile{Data: []byte(text), Mode: "100644"} }
	tests := []struct {
		name               string
		base, ours, theirs *TreeFile
		want               UpgradeAction
	}{
		{"the template did not change and the target did not either", file("a"), file("a"), file("a"), UpgradeKeep},
		{"the template did not change, so the target's own version stays", file("a"), file("mine"), file("a"), UpgradeKeep},
		{"the template did not change and the target removed it", file("a"), nil, file("a"), UpgradeKeep},
		{"the target already has the new version", file("a"), file("b"), file("b"), UpgradeKeep},
		{"another file that already equals the new template", nil, file("b"), file("b"), UpgradeKeep},
		{"removed from both", file("a"), nil, nil, UpgradeKeep},
		{"the target still has the old template", file("a"), file("a"), file("b"), UpgradeWrite},
		{"a new template", nil, nil, file("b"), UpgradeWrite},
		{"the new version dropped the template", file("a"), file("a"), nil, UpgradeDelete},
		{"both changed", file("a"), file("mine"), file("b"), UpgradeMerge},
		{"the target removed what the new version changed", file("a"), nil, file("b"), UpgradeConflict},
		{"the new version dropped what the target changed", file("a"), file("mine"), nil, UpgradeConflict},
		{"another file is where a new template goes", nil, file("mine"), file("b"), UpgradeConflict},
		{"a symbolic link", file("a"), &TreeFile{Data: []byte("a"), Mode: "120000"}, file("b"), UpgradeConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := decideUpgrade(tt.base, tt.ours, tt.theirs)
			if got != tt.want {
				t.Errorf("decideUpgrade = %v, want %v", got, tt.want)
			}
			if (reason != "") != (got == UpgradeConflict) {
				t.Errorf("reason %q with action %v", reason, got)
			}
		})
	}
}

func TestPlanCoversEveryTemplateOnce(t *testing.T) {
	files := func(pairs ...string) map[string]TreeFile {
		m := map[string]TreeFile{}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i]] = TreeFile{Data: []byte(pairs[i+1]), Mode: "100644"}
		}
		return m
	}
	changes := PlanUpgrade(
		files("dropped", "x", "kept", "x", "merged", "x"),
		files("dropped", "x", "kept", "x", "merged", "mine", "unrelated", "x", LockPath, "old lock"),
		files("added", "new", "kept", "x", "merged", "new"), []byte("new lock"), ReleaseExternal(),
	)
	var got []string
	for _, c := range changes {
		got = append(got, c.Path+":"+c.Action.String())
	}
	want := []string{LockPath + ":write", "added:write", "dropped:delete", "kept:keep", "merged:merge"}
	if !slices.Equal(got, want) {
		t.Errorf("Plan = %v, want %v", got, want)
	}
	if string(changes[0].New.Data) != "new lock" || string(changes[1].New.Data) != "new" {
		t.Errorf("the changes carry %q and %q", changes[0].New.Data, changes[1].New.Data)
	}
}

func TestPlanRemovesWhatV1Left(t *testing.T) {
	file := func(text string) TreeFile { return TreeFile{Data: []byte(text), Mode: "100644"} }
	config := file("mode: queue # see .tbd/config.yaml\nrepo_files: ['.tbd/bin/guard.sh', .tbd/bin/lib.sh]\npaths:\n  - .tbd/bin/audit.sh # mine\ncmd: ./.tbd/bin/build.sh\n")
	templates := map[string]TreeFile{ConfigPath: file("mode: queue\n")}
	ours := map[string]TreeFile{
		ConfigPath: config, ".tbd/config": file("v1"), ".tbd/bin/land.sh": file("v1"),
		".tbd/bin/guard.sh": file("registered"), ".tbd/bin/lib.sh": file("registered"), ".tbd/bin/audit.sh": file("registered"),
		".tbd/bin/build.sh": file("used"),
		".tbd/bin/mine.sh":  file("mine"),
		LockPath:            file("lock"),
	}
	var got []string
	for _, c := range PlanUpgrade(templates, ours, templates, []byte("lock"), ReleaseExternal()) {
		got = append(got, c.Path+":"+c.Action.String())
	}
	want := []string{".tbd/bin/land.sh:delete", ".tbd/config:delete", ".tbd/config.yaml:keep", LockPath + ":keep"}
	if !slices.Equal(got, want) {
		t.Errorf("Plan = %v, want %v", got, want)
	}
}

func TestPlanAlignsTheCheckout(t *testing.T) {
	pins := External{CheckoutSHA: strings.Repeat("b", 40), CheckoutVersion: "v2.0.0"}
	use := func(sha, rest string) TreeFile {
		return TreeFile{Data: []byte("- uses: actions/checkout@" + strings.Repeat(sha, 40) + "\n" + rest), Mode: "100644"}
	}
	const dir = WorkflowsDir + "tbd-"
	base := map[string]TreeFile{dir + "same": use("a", ""), dir + "new": use("a", "x"), dir + "mine": use("a", "x"), dir + "both": use("a", "x"), "text": use("a", "")}
	theirs := map[string]TreeFile{dir + "same": use("b", ""), dir + "new": use("b", "y"), dir + "mine": use("b", "x"), dir + "both": use("b", "y"), "text": use("a", "")}
	ours := map[string]TreeFile{dir + "same": use("c", ""), dir + "new": use("a", "x"), dir + "mine": use("a", "mine"), dir + "both": use("c", "mine"), "text": use("c", ""), LockPath: {}}
	for _, c := range PlanUpgrade(base, ours, theirs, nil, pins) {
		want := map[string]UpgradeAction{dir + "same": UpgradeAlign, dir + "new": UpgradeWrite, dir + "mine": UpgradeAlign, dir + "both": UpgradeMerge}[c.Path]
		if c.Action != want {
			t.Errorf("%s: %v, want %v", c.Path, c.Action, want)
		}
		if moves := c.Action == UpgradeAlign || c.Action == UpgradeWrite || c.Action == UpgradeMerge; moves != (len(c.CheckoutMoves) == 1) {
			t.Errorf("%s: %v, moves %q", c.Path, c.Action, c.CheckoutMoves)
		}
		if strings.HasPrefix(c.Path, dir) && (UsesOtherCheckout(c.Ours.Data, pins) || UsesOtherCheckout(c.Base.Data, pins)) {
			t.Errorf("%s: %s and %s", c.Path, c.Ours.Data, c.Base.Data)
		}
	}
	if !UsesOtherCheckout(ours[dir+"same"].Data, pins) {
		t.Error("PlanUpgrade changed the files that it got")
	}
}

func TestWhatAPlanLeaves(t *testing.T) {
	tracked := map[string]TreeFile{".githooks/old": {}}
	changes := []UpgradeChange{
		{Path: ".githooks/old", Action: UpgradeWrite},
		{Path: ".githooks/new", Action: UpgradeWrite},
		{Path: ".githooks/kept", Action: UpgradeKeep},
		{Path: ".tbd/flags", Action: UpgradeWrite},
		{Path: ".tbd/bin/clash", Action: UpgradeConflict},
	}
	if got := UpgradeConflicts(changes); !slices.Equal(got, []string{".tbd/bin/clash"}) {
		t.Errorf("Conflicts = %v", got)
	}
	if got := UpgradeNeedsChmod(changes, tracked, "windows"); !slices.Equal(got, []string{".githooks/new"}) {
		t.Errorf("NeedChmod on Windows = %v", got)
	}
	if got := UpgradeNeedsChmod(changes, tracked, "linux"); got != nil {
		t.Errorf("NeedChmod on Linux = %v", got)
	}
	if !UpgradeChanges(changes) || UpgradeChanges([]UpgradeChange{{Action: UpgradeKeep}}) {
		t.Error("Changes must tell a plan that keeps everything from one that does not")
	}
}

func TestExecutable(t *testing.T) {
	for path, want := range map[string]bool{
		".tbd/bin/tbd":                     true,
		".githooks/pre-push":               true,
		".tbd/config.yaml":                 false,
		".github/workflows/tbd-queue.yaml": false,
	} {
		if got := Executable(path); got != want {
			t.Errorf("Executable(%q) = %v", path, got)
		}
	}
}

func TestSettings(t *testing.T) {
	workflow := func(text string) TreeFile { return TreeFile{Data: []byte(text)} }
	files := map[string]TreeFile{
		".tbd/config.yaml":                   workflow("version: 2\nmode: direct # no rulesets\n"),
		".github/workflows/check.yaml":       workflow("jobs:\n  a:\n    runs-on: windows\n"),
		".github/workflows/tbd-approve.yaml": workflow("jobs:\n  a:\n    runs-on: ubuntu-slim\n"),
		".github/workflows/tbd-audit.yaml":   workflow("jobs:\n  a:\n    runs-on: [self-hosted, Linux]\n"),
		".github/workflows/tbd-queue.yaml":   workflow("jobs:\n  a:\n    runs-on: other\n"),
	}
	got, err := ReadInitSettings(files)
	if err != nil || got != (InitSettings{Mode: "direct", RunsOn: "[self-hosted, Linux]", LightRunsOn: "ubuntu-slim"}) {
		t.Errorf("ReadInitSettings = %+v, %v", got, err)
	}
	files[".tbd/config.yaml"] = workflow("version: 2\nmode: queue\n")
	delete(files, ".github/workflows/tbd-audit.yaml")
	delete(files, ".github/workflows/tbd-queue.yaml")
	delete(files, ".github/workflows/tbd-approve.yaml")
	got, err = ReadInitSettings(files)
	if err != nil || got != (InitSettings{Mode: "queue", RunsOn: "ubuntu-latest", LightRunsOn: "ubuntu-latest"}) {
		t.Errorf("ReadInitSettings without tbd workflows = %+v, %v", got, err)
	}
	files[".tbd/config.yaml"] = workflow("version: 2\n")
	if _, err := ReadInitSettings(files); err == nil {
		t.Error("a config without a mode must be refused")
	}
}

func TestWhatAPersonSeesOfAnUpgrade(t *testing.T) {
	text := TreeFile{Data: []byte("x")}
	changes := []UpgradeChange{
		{Path: ".github/workflows/tbd-audit.yaml", Action: UpgradeKeep, New: text},
		{Path: ".github/workflows/tbd-gone.yaml", Action: UpgradeDelete},
		{Path: ".tbd/bin/tbd", Action: UpgradeWrite, New: text},
		{Path: ".tbd/flags", Action: UpgradeConflict, New: text, Reason: "why"},
		{Path: ".github/workflows/tbd-guard.yaml", Action: UpgradeAlign, New: text, CheckoutMoves: []string{"v3 → v2", "v1 → v2"}},
		{Path: ".github/workflows/tbd-queue.yaml", Action: UpgradeMerge, New: text, CheckoutMoves: []string{"v1 → v2"}},
	}
	lines := []string{
		"  消した: .github/workflows/tbd-gone.yaml", "  新しい版にした: .tbd/bin/tbd", "  競合: .tbd/flags why",
		"  actions/checkout を lock の版にした: .github/workflows/tbd-guard.yaml", "  両方の変更を合わせた: .github/workflows/tbd-queue.yaml",
		"  actions/checkout: v1 → v2", "  actions/checkout: v3 → v2",
	}
	if got := FormatUpgradeChanges(changes); !slices.Equal(got, lines) {
		t.Errorf("FormatUpgradeChanges = %q", got)
	}
	shown := UpgradeChangesToShow(changes)
	if len(shown) != 4 || shown[0].Path != ".github/workflows/tbd-audit.yaml" || shown[1].Path != ".tbd/flags" {
		t.Errorf("UpgradeChangesToShow = %v", shown)
	}
}
