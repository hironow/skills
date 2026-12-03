#!/usr/bin/env bash
# CI（tbd-queue / land）: tbd-verify を通ったコミットで trunk を早送りし、queue を片付けて事後ステージを起動する。
# env: GH_TOKEN GITHUB_REF_NAME LAND_SHA
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
: "${LAND_SHA:?}" "${GITHUB_REF_NAME:?}"
drop_queue() { git push --quiet origin --delete "refs/heads/$GITHUB_REF_NAME" 2>/dev/null || true; }
stale() { echo "TBD-STALE: 検証中に trunk が先に進んだ。land.sh が rebase して出し直す"; drop_queue; exit 1; }

git fetch --quiet origin "$TBD_TRUNK"
git merge-base --is-ancestor "origin/$TBD_TRUNK" "$LAND_SHA" || stale

# ruleset（required status checks: tbd-verify）が、検証済みのこの SHA だけを trunk に通す
if ! out=$(git push --quiet origin "$LAND_SHA:refs/heads/$TBD_TRUNK" 2>&1); then
  echo "$out"
  git fetch --quiet origin "$TBD_TRUNK"
  git merge-base --is-ancestor "origin/$TBD_TRUNK" "$LAND_SHA" || stale
  if grep -q 'Required status check' <<<"$out"; then
    # 同じコミットに tbd-verify の失敗が別の実行で残っている（承認の前の検証など）。その実行を re-run すれば通る
    echo "✗ trunk への反映が拒否された: このコミットの tbd-verify が別の実行で失敗のまま。失敗した実行を re-run する"
    # GitHub 側で re-run が始まらないまま止まることがある（障害時に観察）。その実行は取り消しも re-run もできない
    echo "  re-run できない、または re-run が始まらないまま止まっているときは、コミットを作り直して（git commit --amend --no-edit）"
    echo "  land.sh で出し直し、古い queue を消す（git push origin --delete refs/heads/$GITHUB_REF_NAME）。"
    echo "  sha が変わるので、人の承認が要る変更はもう一度承認をもらう。"
    echo "  Reviewed-by: / TBD-Large-Change: の付いたコミットは人が作り直す（エージェントは書き換えない）"
  else
    echo "✗ trunk への反映が拒否された。ガードレールのファイルを変える変更で push ruleset に止められた場合は、"
    echo "  管理者が確認して TBD_ADMIN_LAND=1 git push origin $LAND_SHA:$TBD_TRUNK で入れる"
  fi
  exit 1
fi
drop_queue
echo "✓ $(git log -1 --format='%h %s' "$LAND_SHA") を trunk に反映した"

# GITHUB_TOKEN の push はワークフローを起動しないので、事後ステージ（last-green の更新を含む）と
# trunk への push で動いていた既存のワークフロー（TBD_POSTLAND_WORKFLOWS）を明示的に起動する
gh workflow run tbd-trunk.yaml --ref "$TBD_TRUNK"
for wf in ${TBD_POSTLAND_WORKFLOWS:-}; do
  gh workflow run "$wf" --ref "$TBD_TRUNK" || warn "$wf を起動できなかった（workflow_dispatch があるか確認する）"
done
