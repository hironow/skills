package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var (
	errNothingToLand = errors.New("trunk に入れるコミットはない")
	errRebaseStopped = errors.New("rebase が途中で止まっている。原因（衝突か、署名の失敗）を直して git rebase --continue するか、git rebase --abort で戻してから再実行する")
	// errNotStackable means that the commits conflict with what they go on top of, or that nothing of one of them is left.
	errNotStackable = errors.New("先に待っている変更と衝突する")
)

// committer makes the commits. Without a name it is who owns the repository.
type committer struct {
	name, email string
	// signs makes git sign the commits also when its own settings do not say so.
	signs bool
}

// gitStack puts the commits after base on top of onto without touching the working tree, and returns the new head.
func (by committer) gitStack(root, base, head, onto string) (string, error) {
	if onto == base {
		return head, nil
	}
	shas, err := gitRevListReverse(root, []string{base + ".." + head})
	if err != nil {
		return "", err
	}
	for _, sha := range shas {
		if onto, err = by.gitCopyCommit(root, sha, onto); err != nil {
			return "", err
		}
	}
	return onto, nil
}

// gitCopyCommit makes a commit on top of onto with the change, the author and the message of sha.
func (by committer) gitCopyCommit(root, sha, onto string) (string, error) {
	merged, err := gitRun(defaultCmdTimeout, root, "merge-tree", "--write-tree", "--no-messages", "--merge-base="+sha+"^", onto, sha)
	tree := strings.TrimSpace(string(merged.stdout))
	// git 2.43 also exits with 1 when a commit is missing, but only a conflict prints the merged tree.
	if merged.exitCode == 1 && tree != "" {
		return "", errNotStackable
	}
	if err != nil {
		return "", gitFailure("merge-tree", merged, err)
	}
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
	if by.name != "" {
		env = append(env, "GIT_COMMITTER_NAME="+by.name, "GIT_COMMITTER_EMAIL="+by.email)
	} else if signs, _ := gitRun(defaultCmdTimeout, root, "config", "--type=bool", "commit.gpgSign"); by.signs || strings.TrimSpace(string(signs.stdout)) == "true" {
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

func (by committer) gitRebase(root string, args ...string) (cmdResult, error) {
	if by.signs {
		args = append([]string{"--gpg-sign"}, args...)
	}
	return gitRun(defaultCmdTimeout, root, append([]string{"rebase", "--quiet"}, args...)...)
}

// gitRebaseOn puts the commits of the working tree on base and returns their head.
func (by committer) gitRebaseOn(root, base string) (string, error) {
	if gitIsRebasing(root) {
		return "", errRebaseStopped
	}
	if res, err := by.gitRebase(root, base); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) && gitIsRebasing(root) {
			return "", fmt.Errorf("%w\n%w", errRebaseStopped, gitFailure("rebase", res, err))
		}
		return "", gitFailure("rebase", res, err)
	}
	shas, err := gitRevListReverse(root, []string{base + "..HEAD"})
	if err != nil {
		return "", err
	}
	if len(shas) == 0 {
		return "", errNothingToLand
	}
	return shas[len(shas)-1], nil
}

// gitIsRebasing reports whether a rebase waits for its owner. The index does not tell: git can stage a solution itself.
func gitIsRebasing(root string) bool {
	res, _ := gitRun(defaultCmdTimeout, root, "rev-parse", "--path-format=absolute", "--git-path", "rebase-merge", "--git-path", "rebase-apply/rebasing")
	for _, path := range core.ParseNonEmptyLines(string(res.stdout)) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// gitPatchID identifies the change that head makes to base. A rebase keeps it. The author's time tells apart two changes
// that replace the same text in two places.
func gitPatchID(root, base, head string) (string, error) {
	diff, err := gitRun(defaultCmdTimeout, root, "diff-tree", "-p", "-U0", "--full-index", "--no-ext-diff", "--no-textconv", "--no-renames", base, head)
	if err != nil {
		return "", gitFailure("diff-tree", diff, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	id, err := runExec(ctx, "", withoutGitEnv(os.Environ()), bytes.NewReader(diff.stdout), "git", "-C", root, "patch-id", "--verbatim")
	if err != nil {
		return "", gitFailure("patch-id", id, err)
	}
	written, err := gitRun(defaultCmdTimeout, root, "show", "-s", "--format=%at", head, "--")
	if err != nil {
		return "", gitFailure("show", written, err)
	}
	patch, _, _ := strings.Cut(string(id.stdout), " ")
	return patch + "@" + strings.TrimSpace(string(written.stdout)), nil
}
