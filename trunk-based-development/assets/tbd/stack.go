package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
)

// errNotStackable means that the commits conflict with what they go on top of, or that nothing of one of them is left.
var errNotStackable = errors.New("先に待っている変更と衝突する")

// gitStack puts the commits after base on top of onto without touching the working tree, and returns the new head.
func gitStack(root, base, head, onto string) (string, error) {
	if onto == base {
		return head, nil
	}
	shas, err := gitRevListReverse(root, []string{base + ".." + head})
	if err != nil {
		return "", err
	}
	for _, sha := range shas {
		if onto, err = gitCopyCommit(root, sha, onto); err != nil {
			return "", err
		}
	}
	return onto, nil
}

// gitCopyCommit makes a commit on top of onto with the change, the author and the message of sha.
func gitCopyCommit(root, sha, onto string) (string, error) {
	merged, err := gitRun(defaultCmdTimeout, root, "merge-tree", "--write-tree", "--no-messages", "--merge-base="+sha+"^", onto, sha)
	if merged.exitCode == 1 {
		return "", errNotStackable
	}
	if err != nil {
		return "", gitFailure("merge-tree", merged, err)
	}
	tree := strings.TrimSpace(string(merged.stdout))
	before, err := gitRevParse(root, onto+"^{tree}")
	if err != nil {
		return "", err
	}
	if before == tree {
		return "", errNotStackable
	}
	written, err := gitRun(defaultCmdTimeout, root, "show", "-s", "--no-show-signature", "--date=raw", "--format=%an%x00%ae%x00%ad%x00%B", sha, "--")
	if err != nil {
		return "", gitFailure("show "+sha, written, err)
	}
	parts := strings.SplitN(string(written.stdout), "\x00", 4)
	if len(parts) != 4 {
		return "", errors.New("git show " + sha + " printed something else than its author and message")
	}
	env := append(withoutGitEnv(os.Environ()), "GIT_AUTHOR_NAME="+parts[0], "GIT_AUTHOR_EMAIL="+parts[1], "GIT_AUTHOR_DATE=@"+parts[2])
	args := []string{"-C", root, "commit-tree", tree, "-p", onto}
	if signs, _ := gitRun(defaultCmdTimeout, root, "config", "--type=bool", "commit.gpgSign"); strings.TrimSpace(string(signs.stdout)) == "true" {
		args = append(args, "-S")
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	made, err := runExec(ctx, "", env, bytes.NewReader([]byte(strings.TrimSuffix(parts[3], "\n"))), "git", args...)
	if err != nil {
		return "", gitFailure("commit-tree", made, err)
	}
	return strings.TrimSpace(string(made.stdout)), nil
}
