package core

import (
	"bytes"
	"fmt"
	"regexp"
)

// External says which gh and which actions/checkout a repository uses. A release of tbd does not contain them.
type External struct {
	GHVersion          string
	GHSHA256LinuxAMD64 string
	GHSHA256LinuxARM64 string
	CheckoutVersion    string
	CheckoutSHA        string
}

// ReleaseExternal is what the lock of this release pins. A newer gh or actions/checkout is written here, and nowhere else.
func ReleaseExternal() External {
	return External{
		GHVersion:          "2.106.0",
		GHSHA256LinuxAMD64: "a476449fa9625413c54a3734eded62e9e480e49f421ff08e7f3b3879c059a033",
		GHSHA256LinuxARM64: "5e8a0c51e1a8345f36bd0b8bb88604b6a5388df16f3ab3e3b9b6d794fa223a67",
		CheckoutVersion:    "v7.0.1",
		CheckoutSHA:        "3d3c42e5aac5ba805825da76410c181273ba90b1",
	}
}

const (
	patGHVersion       = `^[0-9]+\.[0-9]+\.[0-9]+$`
	patCheckoutVersion = `^v[0-9]+\.[0-9]+\.[0-9]+$`
	patCommitSHA       = `^[0-9a-f]{40}$`
	// patCheckout splits a step that is not commented out: up to the @, the ref, the quote after it, the version in a comment.
	patCheckout = `(?m)^([^#\n]*\buses:[ \t]*["']?actions/checkout@)([^\s"'#,}]+)(["']?)([ \t]+# v[0-9][0-9.]*)?`
)

func (e *External) fields() []lockField {
	return []lockField{
		{"gh_version", &e.GHVersion, patGHVersion},
		{"gh_sha256_linux_amd64", &e.GHSHA256LinuxAMD64, patSHA256},
		{"gh_sha256_linux_arm64", &e.GHSHA256LinuxARM64, patSHA256},
		{"actions_checkout_version", &e.CheckoutVersion, patCheckoutVersion},
		{"actions_checkout_sha", &e.CheckoutSHA, patCommitSHA},
	}
}

// GHArchive is the download of gh for one system.
type GHArchive struct {
	URL, SHA256 string
	// Program is where gh is in the archive.
	Program string
}

func (e External) GHArchive(goos, goarch string) (GHArchive, error) {
	digest, ok := map[string]string{"linux/amd64": e.GHSHA256LinuxAMD64, "linux/arm64": e.GHSHA256LinuxARM64}[goos+"/"+goarch]
	if !ok {
		return GHArchive{}, fmt.Errorf("gh がない。%s/%s の gh は tbd.lock にないので、先に入れておく", goos, goarch)
	}
	name := "gh_" + e.GHVersion + "_" + goos + "_" + goarch
	return GHArchive{
		URL:    "https://github.com/cli/cli/releases/download/v" + e.GHVersion + "/" + name + ".tar.gz",
		SHA256: digest, Program: name + "/bin/gh",
	}, nil
}

// Check refuses a download that is not the one that the lock pins.
func (a GHArchive) Check(download []byte) error {
	if SHA256Hex(download) != a.SHA256 {
		return fmt.Errorf("sha256 が tbd.lock と違う: %s", a.URL)
	}
	return nil
}

// AlignCheckout makes every step of a workflow that uses actions/checkout use the pinned one. The templates name none.
func AlignCheckout(workflow []byte, pins External) []byte {
	pattern := regexp.MustCompile(patCheckout)
	return pattern.ReplaceAllFunc(workflow, func(step []byte) []byte {
		parts := pattern.FindSubmatch(step)
		aligned := string(parts[1]) + pins.CheckoutSHA + string(parts[3])
		if parts[4] != nil {
			aligned += " # " + pins.CheckoutVersion
		}
		return []byte(aligned)
	})
}

// UsesOtherCheckout says whether a step uses another actions/checkout than the pinned one.
func UsesOtherCheckout(workflow []byte, pins External) bool {
	return !bytes.Equal(AlignCheckout(workflow, pins), workflow)
}

// CheckoutMoves says, for every step that uses another actions/checkout, which one it uses and which one is pinned.
func CheckoutMoves(workflow []byte, pins External) []string {
	var moves []string
	for _, step := range regexp.MustCompile(patCheckout).FindAllSubmatch(workflow, -1) {
		if UsesOtherCheckout(step[0], pins) {
			moves = append(moves, string(step[2])+string(step[4])+" → "+pins.CheckoutSHA+" # "+pins.CheckoutVersion)
		}
	}
	return moves
}

// RenderWorkflow makes the workflow of a repository out of its template.
func RenderWorkflow(template []byte, runsOn, lightRunsOn string, pins External) []byte {
	return AlignCheckout(ApplyRunsOn(template, runsOn, lightRunsOn), pins)
}
