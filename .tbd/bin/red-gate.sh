#!/usr/bin/env bash
# trunk が赤（open な trunk-red issue がある）間は、revert とその issue を参照する修正しか通さない。
# Usage: red-gate.sh <git rev-list args>   pre-push と CI（tbd-verify）が使う。gh が使えなければ警告だけ。
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"

command -v gh >/dev/null 2>&1 || { warn "gh が無いので trunk が赤かどうか確認できない"; exit 0; }
# REST だけを使う（GraphQL が使えないエージェントの環境でも動くように）
issues=$(GH_PROMPT_DISABLED=1 gh api "repos/$(repo_slug)/issues?labels=trunk-red&state=open" \
          --jq '.[] | select(.pull_request == null) | .number' 2>/dev/null) ||
  { warn "trunk の状態を取得できない（gh の認証を確認）"; exit 0; }
[ -n "$issues" ] || exit 0

for sha in $(git rev-list "$@"); do
  case "$(git log -1 --format=%s "$sha")" in Revert*) continue ;; esac
  msg=$(git log -1 --format=%B "$sha")
  for n in $issues; do
    if grep -Eq "#${n}([^0-9]|$)" <<<"$msg"; then continue 2; fi
  done
  die "trunk が赤（$(tr '\n' ' ' <<<"$issues" | sed 's/[0-9][0-9]*/#&/g')）。今入れられるのは revert か、その issue を Refs した修正だけ: $(git log -1 --format='%h %s' "$sha")"
done
echo "✓ trunk は赤だが、revert / 修正のみなので通す"
