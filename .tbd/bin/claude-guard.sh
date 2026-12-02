#!/usr/bin/env bash
# Claude Code の PreToolUse フック（.claude/settings.json から呼ばれる）。
# TBD を迂回する操作を実行前に止め、ガードレールのファイルの変更は人の確認に回す。
#   exit 2 + stderr → ブロック（理由が Claude に返る） / stdout の JSON → 人に確認を求める
# 入力: stdin に tool_name / tool_input を含む JSON（jq に依存しない）
set -uo pipefail
input=$(cat)
tool=$(sed -n 's/.*"tool_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' <<<"$input" | head -n 1)
block() { echo "TBD ガード: $*" >&2; exit 2; }
ask() {
  printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"%s"}}\n' "TBD ガード: $*"
  exit 0
}
guard_paths='(\.githooks/|\.tbd/bin/|\.tbd/config|\.tbd/quarantine|\.github/workflows/|\.claude/)'

case "$tool" in
  Bash)
    cmd=$input   # JSON 全体に対して照合する（エスケープされていても以下のパターンは崩れない）
    has() { grep -Eq -- "$1" <<<"$cmd"; }
    has '--no-verify' && block "--no-verify でフックを飛ばさない。失敗の理由を直す"
    has 'git[^"]*[[:space:]]commit[^"]*[[:space:]]-[a-zA-Z]*n[a-zA-Z]*([[:space:]]|\\?"|$)' && block "git commit -n でフックを飛ばさない"
    has 'core\.hooksPath|HUSKY=0|LEFTHOOK=0' && block "フックの無効化はしない"
    has 'git[^"]*[[:space:]]push[^"]*([[:space:]](-f|--force|--force-with-lease)([[:space:]=]|\\?"|$)|[[:space:]]\+[A-Za-z0-9_./-]+)' &&
      block "force push はしない（trunk は書き換えない。直すなら revert）"
    has 'gh[[:space:]]+pr[[:space:]]+create' && block "PR は作らない。.tbd/bin/land.sh で queue に出す"
    has 'git[^"]*[[:space:]](checkout[[:space:]]+-[bB]|switch[[:space:]]+(-[cC]|--create|--force-create))([[:space:]]|$)' &&
      block "ブランチは作らない。作業の切り替えは git stash、並行作業は git worktree add --detach"
    has 'git[^"]*[[:space:]]branch[[:space:]]+[^-[:space:]"\\]' && block "ブランチは作らない"
    has 'git[^"]*[[:space:]]worktree[[:space:]]+add' && ! has 'worktree[[:space:]]+add[^"]*(--detach|[[:space:]]-d[[:space:]])' &&
      block "worktree はブランチを作らず git worktree add --detach <dir> origin/main で作る"
    has 'git[^"]*[[:space:]]merge([[:space:]]|\\"|$)' && block "git merge はしない。同期は rebase（land.sh / git pull --rebase）"
    has 'TBD_RELEASE_MANAGER=|TBD_ADMIN_LAND=|release\.sh[[:space:]]+(tag|cut|pick|retire)' && block "リリース操作と管理者による反映は人が行う"
    has '/tbd[[:space:]]+approve' && has '(^|[^a-zA-Z0-9_-])(gh|curl|wget)[[:space:]]' &&
      block "/tbd approve は人が GitHub で付ける承認。エージェントは書かない（land.sh の案内を人に伝える）"
    if has 'git[^"]*[[:space:]](commit|interpret-trailers)|--trailer'; then
      has 'Reviewed-by|TBD-Large-Change' && block "Reviewed-by: / TBD-Large-Change: は人が付ける。エージェントは付けない"
    fi
    if has "$guard_paths" && has '(sed[[:space:]]+-i|(^|[^a-zA-Z0-9_.-])(rm|mv|cp|tee|chmod|truncate)[[:space:]]|>[[:space:]]*[^[:space:]&])'; then
      ask "TBD のガードレール（hooks / .tbd / workflows / .claude）を変更しようとしている。人が確認する"
    fi
    ;;
  mcp__*)   # GitHub などの MCP ツールで承認コメントを書かない
    grep -Eq -- '/tbd[[:space:]]+approve' <<<"$input" &&
      block "/tbd approve は人が GitHub で付ける承認。エージェントは書かない"
    ;;
  Edit|Write|MultiEdit|NotebookEdit)
    path=$(sed -En 's/.*"(file_path|notebook_path)"[[:space:]]*:[[:space:]]*"([^"]*)".*/\2/p' <<<"$input" | head -n 1)
    grep -Eq -- "$guard_paths" <<<"$path" &&
      ask "TBD のガードレール（$path）を変更しようとしている。人が確認し、コミットには人が Reviewed-by: を付ける"
    ;;
esac
exit 0
