package main

import (
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var upgradeSettings = core.InitSettings{Mode: "queue", RunsOn: "[self-hosted, Linux]", LightRunsOn: "ubuntu-slim"}

// The parts that a release writes as a program and the ones it takes from itself have to be the same, or an upgrade would
// find changes that nobody made.
func TestTemplatesOfRelease(t *testing.T) {
	own, err := ownTemplates(t.TempDir(), upgradeSettings)
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(actAsTBD, "1")
	written, err := templatesOfRelease(program, t.TempDir(), upgradeSettings)
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(own))
	if got := slices.Sorted(maps.Keys(written)); !slices.Equal(got, names) || !slices.Contains(names, core.ConfigPath) || slices.Contains(names, core.LockPath) {
		t.Fatalf("the program wrote %v, itself %v", got, names)
	}
	for _, name := range names {
		if string(written[name].Data) != string(own[name].Data) {
			t.Errorf("%s differs", name)
		}
	}
}
