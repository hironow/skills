# shellcheck shell=bash
# Shared helpers for .tbd/bin/* and .githooks/*. Source after `set -euo pipefail`.
TBD_ROOT=$(git rev-parse --show-toplevel)
# shellcheck source=/dev/null
. "$TBD_ROOT/.tbd/config"

die()  { echo "✗ TBD: $*" >&2; exit 1; }
warn() { echo "! TBD: $*" >&2; }
is_zero() { [[ $1 =~ ^0+$ ]]; }
# AI エージェントの中で動いているか（Claude Code は CLAUDECODE=1、.claude/settings.json が TBD_AGENT を設定する）
is_agent() { [ -n "${TBD_AGENT:-}" ] || [ "${CLAUDECODE:-}" = 1 ]; }
# has_trailer <key> <message>
has_trailer() { grep -Eq "^$1: *[^ ].*" <<<"$2"; }

# genuine_revert <sha>: 件名が Revert で、親の上で参照先を revert し直すと同じツリーになるか
genuine_revert() (
  sha=$1 ok=1
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE   # hook から呼ばれても一時 worktree を壊さない
  case "$(git log -1 --format=%s "$sha")" in Revert*) ;; *) exit 1 ;; esac
  targets=$(git log -1 --format=%B "$sha" | grep -Eo 'This reverts commit [0-9a-f]{7,40}' | awk '{print $4}') || exit 1
  [ -n "$targets" ] || exit 1
  tmp=$(mktemp -d)
  git worktree add --quiet --detach "$tmp" "$sha^" >/dev/null 2>&1 || { rm -rf "$tmp"; exit 1; }
  (
    cd "$tmp"
    for c in $targets; do git revert --no-commit "$c" >/dev/null 2>&1 || exit 1; done
    [ "$(git write-tree)" = "$(git rev-parse "$sha^{tree}")" ]
  ) && ok=0
  git worktree remove --force "$tmp" >/dev/null 2>&1 || rm -rf "$tmp"
  exit $ok
)

# repo_slug: owner/name。CI は GITHUB_REPOSITORY、手元は origin の URL から（GraphQL の使えない環境でも動くように gh repo view は最後）
repo_slug() {
  local url
  if [ -n "${GITHUB_REPOSITORY:-}" ]; then echo "$GITHUB_REPOSITORY"; return; fi
  url=$(git remote get-url origin 2>/dev/null || true)
  url=${url%.git}
  case "$url" in
    *github.com[:/]*/*) echo "${url#*github.com[:/]}" | awk -F/ '{print $(NF-1) "/" $NF}' ;;
    *) gh repo view --json nameWithOwner --jq .nameWithOwner ;;
  esac
}

# issues_of <sha>: コミットメッセージが参照する issue 番号
issues_of() { git log -1 --format=%B "$1" | grep -Eo '#[0-9]+' | tr -d '#' | sort -un; }

# approval_sha <コメント本文>: 本文が承認の書式（/tbd approve <sha>）で始まっていれば、その sha（7〜40 桁の 16 進）を出力する。
# 前の空白と空行、後ろに続く文は許す。承認の書式を決めるのはここだけ（approved と tbd-approve.yaml が使う）
approval_sha() {
  [[ $1 =~ ^[[:space:]]*/tbd[[:space:]]+approve[[:space:]]+([0-9a-f]{7,40})([^0-9A-Za-z_]|$) ]] || return 1
  echo "${BASH_REMATCH[1]}"
}

# approved <sha>: コミットが参照する issue に、admin / maintain 権限の人が「/tbd approve <sha>」とコメントしていれば、その人を出力する
# （CI 用。GITHUB_REPOSITORY と gh が要る。エージェントのアカウント TBD_AGENT_LOGINS と bot は数えない。sha は 7 桁以上の前方一致）
approved() {
  local sha n login body short perm
  sha=$(git rev-parse "$1")
  [ -n "${GITHUB_REPOSITORY:-}" ] || return 1
  command -v gh >/dev/null 2>&1 || return 1
  for n in $(issues_of "$sha"); do
    while read -r login body; do   # 人のコメントを 1 行ずつ。本文の空白と改行は jq が 1 つの空白にまとめている
      short=$(approval_sha "$body") || continue
      [ "${sha#"$short"}" != "$sha" ] || continue
      case " ${TBD_AGENT_LOGINS:-} " in *" $login "*) continue ;; esac
      perm=$(gh api "repos/$GITHUB_REPOSITORY/collaborators/$login/permission" --jq .permission 2>/dev/null || true)
      case "$perm" in admin|maintain) echo "$login"; return 0 ;; esac
    done < <(gh api "repos/$GITHUB_REPOSITORY/issues/$n/comments" --paginate \
               --jq '.[] | select(.user.type == "User") | "\(.user.login) \(.body | gsub("\\s+"; " "))"' 2>/dev/null || true)
  done
  return 1
}

# green_runs <sha>: そのコミットで成功した tbd-queue / tbd-trunk の実行数（gh が要る）
green_runs() {
  local n total=0 wf
  for wf in tbd-queue.yaml tbd-trunk.yaml; do
    n=$(gh run list --workflow "$wf" --commit "$1" --json conclusion \
        --jq '[.[] | select(.conclusion == "success")] | length' 2>/dev/null || echo 0)
    total=$(( total + ${n:-0} ))
  done
  echo "$total"
}
