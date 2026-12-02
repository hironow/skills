#!/usr/bin/env bash
# CI（tbd-queue / tbd-verify）: queue に出されたコミットが trunk の早送りになっているか、規則を満たすかを検査する。
# ビルドはワークフローの次のステップ（build.sh verify）。
# 人の承認待ちだけで落ちたら GITHUB_OUTPUT に awaiting=true と approve（行ごとに「<sha> <issue...>」）を書く
# （reject ジョブが queue を残し、issue に承認の仕方を書く）
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
sha=$(git rev-parse HEAD)
trunk="origin/$TBD_TRUNK"

git merge-base --is-ancestor "$trunk" "$sha" ||
  { echo "TBD-STALE: trunk が先に進んでいる。land.sh が rebase して出し直す"; exit 1; }
[ "$(git rev-list --count "$trunk..$sha")" -gt 0 ] || { echo "trunk に対して新しいコミットがない"; exit 1; }

out() { [ -z "${GITHUB_OUTPUT:-}" ] || echo "$1" >> "$GITHUB_OUTPUT"; }
if ! policy=$(bash .tbd/bin/check-commits.sh "$trunk..$sha"); then
  echo "$policy"
  if grep -q '^TBD-AWAITING-APPROVAL' <<<"$policy"; then
    out awaiting=true
    out "approve<<TBD_EOF
$(sed -n 's/^TBD-NEEDS-APPROVAL //p' <<<"$policy")
TBD_EOF"
  fi
  exit 1
fi
echo "$policy"
bash .tbd/bin/red-gate.sh "$trunk..$sha"
