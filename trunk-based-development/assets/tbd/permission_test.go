package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminsAndMaintainersMayApprove(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	permission := filepath.Join(t.TempDir(), "permission")
	comment := fmt.Sprintf(`[{"user":{"login":"someone","type":"User"},"body":%q}]`, strings.Join([]string{"/tbd", "approve", sha[:12]}, " "))
	t.Setenv("PATH", buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if strings.HasSuffix(os.Args[len(os.Args)-1], "/permission") {
		data, _ := os.ReadFile(%q)
		fmt.Print(string(data))
		return
	}
	fmt.Print(%q)
}
`, permission, comment))+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, tc := range []struct {
		permission, role string
		want             bool
	}{
		{"admin", "admin", true},
		{"write", "maintain", true},
		{"write", "write", false},
		{"read", "triage", false},
	} {
		writeFile(t, permission, fmt.Sprintf(`{"permission":%q,"role_name":%q}`, tc.permission, tc.role), 0o600)
		who, err := newGHClient().isApproved("owner/repo", sha, []int{1}, "", nil)
		if err != nil || (who != "") != tc.want {
			t.Errorf("%s: approved by %q (%v), want %v", tc.role, who, err, tc.want)
		}
	}
}
