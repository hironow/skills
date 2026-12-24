package core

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
