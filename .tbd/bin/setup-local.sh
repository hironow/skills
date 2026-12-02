#!/usr/bin/env bash
# 各開発者（と AI エージェント）が clone 直後に 1 回実行する。
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
cd "$TBD_ROOT"
chmod +x .githooks/* .tbd/bin/*.sh
git config core.hooksPath .githooks
git config pull.rebase true          # 同期は常に rebase（マージコミットを作らない）
git config rebase.autoStash true
git config fetch.prune true
git config push.default simple
git config branch.autoSetupRebase always
git config alias.sync "pull --rebase"
[ "$TBD_MODE" != queue ] || git config alias.land '!bash .tbd/bin/land.sh'
# last-green は bot が付け替えるタグ。既定の fetch は「would clobber existing tag」で止まるので、上書きを受け入れる
git config --get-all remote.origin.fetch | grep -qxF '+refs/tags/last-green:refs/tags/last-green' ||
  git config --add remote.origin.fetch '+refs/tags/last-green:refs/tags/last-green'

current=$(git symbolic-ref --short -q HEAD || echo "(detached)")
case "$current" in
  "$TBD_TRUNK"|"(detached)") ;;
  *) warn "現在 '$current' にいる。git switch $TBD_TRUNK（並行作業は git worktree add --detach <dir> origin/$TBD_TRUNK）" ;;
esac
others=$(git for-each-ref --format='%(refname:short)' refs/heads | grep -vx "$TBD_TRUNK" || true)
[ -z "$others" ] || printf '! ローカルに trunk 以外のブランチがある（trunk に載せて削除する）:\n%s\n' "$others"
echo "✓ TBD local setup done (mode=$TBD_MODE, hooksPath=.githooks)"
[ "$TBD_MODE" != queue ] || echo "  trunk に入れるときは git land（= .tbd/bin/land.sh）"
