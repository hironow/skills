package core

import (
	"slices"
	"strings"
	"testing"
)

func TestGHArchive(t *testing.T) {
	pins := ReleaseExternal()
	pins.GHVersion, pins.GHSHA256LinuxARM64 = "1.2.3", SHA256Hex([]byte("the archive"))
	arm, err := pins.GHArchive("linux", "arm64")
	if err != nil || arm.URL != "https://github.com/cli/cli/releases/download/v1.2.3/gh_1.2.3_linux_arm64.tar.gz" || arm.Program != "gh_1.2.3_linux_arm64/bin/gh" {
		t.Fatalf("GHArchive = %+v, %v", arm, err)
	}
	if err := arm.Check([]byte("the archive")); err != nil {
		t.Error(err)
	}
	if err := arm.Check([]byte("another")); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("an archive that the lock does not pin: %v", err)
	}
	if amd, err := pins.GHArchive("linux", "amd64"); err != nil || amd.SHA256 != pins.GHSHA256LinuxAMD64 || !strings.HasSuffix(amd.URL, "_linux_amd64.tar.gz") {
		t.Errorf("GHArchive = %+v, %v", amd, err)
	}
	for _, goos := range []string{"darwin", "windows"} {
		if _, err := pins.GHArchive(goos, "arm64"); err == nil || !strings.Contains(err.Error(), goos) {
			t.Errorf("the lock has no gh for %s: %v", goos, err)
		}
	}
}

func TestCheckoutMoves(t *testing.T) {
	pins := External{CheckoutSHA: strings.Repeat("b", 40), CheckoutVersion: "v2.0.0"}
	ahead, pinned := strings.Repeat("e", 40), pins.CheckoutSHA+" # v2.0.0"
	const use = "- uses: actions/checkout@"
	workflow := use + pinned + "\n" + use + ahead + " # v3.0.0\n#" + use + "v1\n" + use + "v4\n" + use + pins.CheckoutSHA + "\n"
	want := []string{ahead + " # v3.0.0 → " + pinned, "v4 → " + pinned}
	if got := CheckoutMoves([]byte(workflow), pins); !slices.Equal(got, want) {
		t.Errorf("CheckoutMoves = %q", got)
	}
}

func TestAlignCheckout(t *testing.T) {
	pins := External{CheckoutSHA: strings.Repeat("b", 40), CheckoutVersion: "v9.1.0"}
	old, pinned := strings.Repeat("a", 40), pins.CheckoutSHA
	for from, want := range map[string]string{
		"      - uses: actions/checkout@" + old + " # v7.0.1\n        with:\n": "      - uses: actions/checkout@" + pinned + " # v9.1.0\n        with:\n",
		"        uses: actions/checkout@v4\n":                                  "        uses: actions/checkout@" + pinned + "\n",
		"- uses: 'actions/checkout@" + old + "' # v7":                          "- uses: 'actions/checkout@" + pinned + "' # v9.1.0",
		"- {uses: actions/checkout@" + old + ", with: {ref: main}}":            "- {uses: actions/checkout@" + pinned + ", with: {ref: main}}",
		"- uses: actions/checkout@" + old + " # our mirror\n":                  "- uses: actions/checkout@" + pinned + " # our mirror\n",
		"- uses: actions/checkout-more@" + old + "\n":                          "- uses: actions/checkout-more@" + old + "\n",
		"- uses: me/actions/checkout@" + old + "\n":                            "- uses: me/actions/checkout@" + old + "\n",
		"# - uses: actions/checkout@" + old + "\n":                             "# - uses: actions/checkout@" + old + "\n",
	} {
		if got := string(AlignCheckout([]byte(from), pins)); got != want {
			t.Errorf("AlignCheckout(%q) = %q, want %q", from, got, want)
		}
	}
}
