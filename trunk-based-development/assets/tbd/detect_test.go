package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

func TestDetectClassicProtectionAnswers(t *testing.T) {
	t.Parallel()
	unavailable := []string{"gh-unavailable classic-required-check", "gh-unavailable classic-blocks-fast-forward"}
	for _, tc := range []struct {
		name, stderr string
		want         []string
	}{
		{"the trunk has no classic protection", "gh: Branch not protected (HTTP 404)", nil},
		{"no permission to read it", "gh: Not Found (HTTP 404)", unavailable},
		{"GitHub is down", "gh: Server Error (HTTP 502)", unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gh := newGHClient()
			gh.bin = filepath.Join(buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if strings.HasSuffix(os.Args[len(os.Args)-1], "/protection") {
		fmt.Fprintln(os.Stderr, %q)
		os.Exit(1)
	}
	fmt.Print("[]")
}
`, tc.stderr)), "gh")
			var got []string
			detectGitHub(gh, "owner/repo", "main", true, func(id, detail string) { got = append(got, id+" "+detail) })
			if !slices.Equal(got, tc.want) {
				t.Errorf("findings = %q, want %q", got, tc.want)
			}
		})
	}
}
