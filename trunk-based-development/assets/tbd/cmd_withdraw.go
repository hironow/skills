package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runWithdraw(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: tbd withdraw <number>")
		return core.ExitConfigError
	}
	number, err := strconv.Atoi(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "tbd withdraw: %v\nusage: tbd withdraw <number>\n", err)
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd withdraw: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd withdraw: %v\n", err)
		return core.ExitConfigError
	}
	found := false
	if err := updateLine(root, cfg.QueuePrefix, func(l core.Line) core.Line {
		l, found = l.Withdraw(number)
		return l
	}); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: 変更 %d を取り下げられなかった: %v\n", number, err)
		return core.ExitConfigError
	}
	if !found {
		fmt.Fprintf(stderr, "✗ TBD: 変更 %d は queue に無い（trunk に入ったか、不合格か、取り下げ済みか、出し直して番号が変わった）\n", number)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "✓ 変更 %d を取り下げた。trunk には入らない\n", number)
	// The push of a line starts no job, and the changes on top of this one must not wait for the next one.
	slug, err := resolveRepoSlug(root)
	if err == nil {
		err = settler{root: root, slug: slug, cfg: cfg, gh: newGHClient(), stdout: stdout, stderr: stderr}.settle()
	}
	if err != nil {
		fmt.Fprintf(stderr, "! TBD: 列を片付けられなかった。次に動く job が片付ける: %v\n", err)
	}
	return core.ExitOK
}
