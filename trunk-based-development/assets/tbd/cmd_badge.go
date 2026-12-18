package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runBadge(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: tbd badge [owner/repo]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd badge: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd badge: %v\n", err)
		return core.ExitConfigError
	}
	var slug string
	if len(args) == 0 {
		if s, err := resolveRepoSlug(root); err == nil {
			slug = s
		}
	} else {
		slug = args[0]
	}
	md, err := writeBadge(root, cfg.Mode, slug)
	if err != nil {
		fmt.Fprintf(stderr, "tbd badge: %v\n", err)
		return core.ExitConfigError
	}
	fmt.Fprintln(stdout, md)
	return core.ExitOK
}

func writeBadge(root, mode, slug string) (string, error) {
	svg, err := core.RenderBadgeSVG(mode)
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, ".tbd", "badge.svg")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, []byte(svg), 0o644); err != nil { //nolint:gosec // G306: badge SVG is committed
		return "", err
	}
	if slug == "" {
		slug = "OWNER/REPO"
	}
	return core.BadgeMarkdown(mode, slug), nil
}
