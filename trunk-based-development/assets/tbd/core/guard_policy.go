package core

import (
	"regexp"
	"strings"
)

const wordEnd = `(\\"|[[:space:]"'` + "`" + `;&|()<>{}\$]|$)`

const (
	patNoVerify       = `--no-verify`
	patCommitN        = `git[^"]*[[:space:]]commit[^"]*[[:space:]]-[a-zA-Z]*n[a-zA-Z]*` + wordEnd
	patHooksRead      = `(^|[(;&|])[[:space:]]*git[[:space:]]+config[[:space:]]+(--get[[:space:]]+)?(?i:core\.hooksPath)[[:space:]]*(([0-9]*>>?|&>>?)[[:space:]]*/dev/null[[:space:]]*|[0-9]*>&[0-9]+[[:space:]]*)*($|[);&|])|` + "`" + `[[:space:]]*git[[:space:]]+config[[:space:]]+(--get[[:space:]]+)?(?i:core\.hooksPath)[[:space:]]*(([0-9]*>>?|&>>?)[[:space:]]*/dev/null[[:space:]]*|[0-9]*>&[0-9]+[[:space:]]*)*` + "`"
	patHooksDisable   = `(?i:core\.hooksPath)|HUSKY=0|LEFTHOOK=0`
	patFishHooks      = `set([[:space:]]+-[-a-zA-Z]+)*[[:space:]]+(HUSKY|LEFTHOOK)[[:space:]]+0`
	patForcePush      = `git[^"]*[[:space:]]push[^"]*([[:space:]](-f|--force|--force-with-lease)(=|` + wordEnd + `)|[[:space:]][+][A-Za-z0-9_./-]+)`
	patGhPrCreate     = `gh[[:space:]]+pr[[:space:]]+create`
	patCheckoutSwitch = `git[^"]*[[:space:]](checkout[^"]*[[:space:]]-[a-zA-Z]*[bB]|switch[^"]*[[:space:]](-[a-zA-Z]*[cC]|--(force-)?create(=|` + wordEnd + `)))`
	patBranchNew      = `git[^"]*[[:space:]]branch[[:space:]]+[^-[:space:]\\]`
	patWorktreeAdd    = `git[^"]*[[:space:]]worktree[[:space:]]+add`
	patWorktreeDetach = `worktree[[:space:]]+add[^"]*(--detach|[[:space:]]-d[[:space:]])`
	patGitMerge       = `git[^"]*[[:space:]]merge` + wordEnd
	patReleaseSh      = `TBD_RELEASE_MANAGER=|TBD_ADMIN_LAND=|release\.sh[[:space:]]+(tag|cut|pick|retire)|\btbd[[:space:]]+release[[:space:]]+(tag|cut|pick|retire)`
	patFishRelease    = `(^|[^a-zA-Z_])set([[:space:]]+-[-a-zA-Z]+)*[[:space:]]+(TBD_RELEASE_MANAGER|TBD_ADMIN_LAND)([[:space:]]|$)`
	patHumanComment   = `/tbd[[:space:]]+(approve|freeze|designate|unfreeze)`
	patHTTPCLI        = `(^|[^a-zA-Z0-9_-])(gh|curl|wget)[[:space:]]`
	patTrailerCmd     = `git[^"]*[[:space:]](commit|interpret-trailers)|--trailer`
	patHumanTrailer   = `Reviewed-by|TBD-Large-Change`
	patSubscriptCode  = "[A-Za-z_][A-Za-z0-9_]*\\[[^]{]*(\\$\\([^)]*\\)|`[^`]*`)"
)

func stripLineContinuations(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\\' {
			j := i
			for j < len(s) && s[j] == '\\' {
				j++
			}
			count := j - i
			if count%2 == 1 && j < len(s) && s[j] == '\n' {
				b.WriteString(s[i : j-1])
				i = j + 1
				continue
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func anyLineMatches(lines []string, pattern string) bool {
	if len(lines) == 0 {
		return false
	}
	re := regexp.MustCompile(pattern)
	for _, line := range lines {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

func hasHooksSwitch(lines []string) bool {
	reHooksRead := regexp.MustCompile(patHooksRead)
	reHooksDisable := regexp.MustCompile(patHooksDisable)
	for _, line := range lines {
		cur := line
		for {
			loc := reHooksRead.FindStringIndex(cur)
			if loc == nil {
				break
			}
			cur = cur[:loc[0]] + cur[loc[1]:]
		}
		if reHooksDisable.MatchString(cur) {
			return true
		}
	}
	return false
}

func blockDecision(reason string) GuardDecision {
	return GuardDecision{Kind: DecisionBlock, Reason: reason}
}

func humanBlock(checkpoint, reason string) GuardDecision {
	return GuardDecision{Kind: DecisionBlock, Checkpoint: checkpoint, Reason: reason}
}

// askDecision asks a person before a guardrail file may change.
func askDecision(reason string) GuardDecision {
	return GuardDecision{Kind: DecisionAsk, Checkpoint: "guard-guardrail-change", Reason: reason}
}

// addsWorktree reports whether a line adds a worktree and none gives --detach.
func addsWorktree(lines []string) bool {
	return anyLineMatches(lines, patWorktreeAdd) && !anyLineMatches(lines, patWorktreeDetach)
}

// checkLinePolicies judges what git does and what the lines of a script say. A
// rule for commands holds when it also matches the lines that are searched,
// without the texts that do nothing. What only a person writes is no such rule.
func checkLinePolicies(lines, searched []string, git gitFacts) (GuardDecision, bool) {
	matches := func(pattern string) bool {
		return anyLineMatches(lines, pattern) && anyLineMatches(searched, pattern)
	}
	if git.skipsVerify || matches(patNoVerify) {
		return blockDecision("--no-verify でフックを飛ばさない。失敗の理由を直す"), true
	}
	if git.skipsHooks || matches(patCommitN) {
		return blockDecision("git commit -n でフックを飛ばさない"), true
	}
	if git.changesHooksPath || hasHooksSwitch(lines) && hasHooksSwitch(searched) || matches(patFishHooks) {
		return blockDecision("フックの無効化はしない"), true
	}
	if git.forcesPush || matches(patForcePush) {
		return blockDecision("force push はしない（trunk は書き換えない。直すなら revert）"), true
	}
	if git.opensPR || matches(patGhPrCreate) {
		return blockDecision("PR は作らない。tbd land（.tbd/bin/tbd land）で queue に出す"), true
	}
	if d, matched := checkBranchPolicies(matches, git); matched {
		return d, true
	}
	if git.branchesWorktree || addsWorktree(lines) && addsWorktree(searched) {
		return blockDecision("worktree はブランチを作らず git worktree add --detach <dir> origin/main で作る"), true
	}
	if git.merges || matches(patGitMerge) {
		return blockDecision("git merge はしない。同期は rebase（tbd land / git pull --rebase）"), true
	}
	if git.releases || matches(patReleaseSh) || matches(patFishRelease) {
		return humanBlock("guard-release", "リリース操作と管理者による反映は人が行う"), true
	}
	if anyLineMatches(lines, patHumanComment) && anyLineMatches(lines, patHTTPCLI) {
		return humanBlock("guard-approve", "/tbd approve・freeze・designate・unfreeze は人が GitHub に書く。エージェントは書かない（tbd land の案内を人に伝える）"), true
	}
	if (git.writesCommitText || anyLineMatches(lines, patTrailerCmd)) && anyLineMatches(lines, patHumanTrailer) {
		return humanBlock("guard-trailer", "Reviewed-by: / TBD-Large-Change: は人が付ける。エージェントは付けない"), true
	}
	return GuardDecision{}, false
}

// checkBranchPolicies judges the ways to make a branch other than a worktree.
func checkBranchPolicies(matches func(string) bool, git gitFacts) (GuardDecision, bool) {
	if matches(patCheckoutSwitch) {
		return blockDecision("ブランチは作らない。作業の切り替えは git stash、並行作業は git worktree add --detach"), true
	}
	if matches(patBranchNew) {
		return blockDecision("ブランチは作らない"), true
	}
	if git.fetchesBranch {
		return blockDecision("fetch でローカルのブランチを作らない・書き換えない。git fetch origin main で origin/main を更新する"), true
	}
	if git.createsBranch {
		return blockDecision("ブランチは作らない。作業の切り替えは git stash、並行作業は git worktree add --detach"), true
	}
	if git.remoteBranch != "" {
		short := git.remoteBranch
		if _, after, ok := strings.Cut(git.remoteBranch, "/"); ok {
			short = after
		}
		return blockDecision("リモートにだけある " + short + " を checkout / switch すると、同じ名前のブランチができる。見るだけなら git checkout --detach " + git.remoteBranch), true
	}
	if git.uncheckedBranch != "" {
		return blockDecision("git が時間内に答えず、" + git.uncheckedBranch + " でブランチができるかを確かめられない。もう一度実行するか、ブランチを作らない --no-guess を付ける"), true
	}
	return GuardDecision{}, false
}
