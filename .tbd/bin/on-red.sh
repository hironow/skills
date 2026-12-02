#!/usr/bin/env bash
# CI（tbd-trunk の build が、1 回の再実行のあとも赤）: trunk-red issue を作者にアサイン → 原因コミットを自動 revert。
#   queue モード: revert を queue/revert-* に出して検証させる（trunk は検証済みコミットしか受け付けないため）
#   direct モード: revert を trunk に直接 push し、再検証を起動する
# env: GH_TOKEN GITHUB_REPOSITORY GITHUB_REF_NAME RED_SHA RUN_URL [BEFORE] [AUTO_REVERT=true]
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
: "${RED_SHA:?}" "${RUN_URL:?}" "${GITHUB_REPOSITORY:?}" "${GITHUB_REF_NAME:?}"
git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
comment() { gh issue comment "$issue" --body "$1" >/dev/null; }

# --- 1. 通知（trunk-red issue。作者へアサイン）---------------------------------
gh label create trunk-red --color B60205 --description "trunk のビルドが赤" >/dev/null 2>&1 || true
login=$(gh api "repos/$GITHUB_REPOSITORY/commits/$RED_SHA" --jq '.author.login // empty' 2>/dev/null || true)
who=${login:+@$login}
note="<!-- tbd-red-sha: $RED_SHA -->
🔴 \`$GITHUB_REF_NAME\` が赤（1 回の再実行のあとも失敗）: \`${RED_SHA:0:7}\` $(git log -1 --format=%s "$RED_SHA")
作者: ${who:-$(git log -1 --format=%an "$RED_SHA")} ／ ビルド: $RUN_URL
修正か revert 以外は入れない（push も queue も止まる）。ローカル作業は \`last-green\` タグを基点にする。
目標は 10 分以内に緑へ戻すこと。直すより先に戻す。"

issue=$(gh issue list --label trunk-red --state open --json number --jq '.[0].number // empty')
if [ -z "$issue" ]; then
  title="🔴 $GITHUB_REF_NAME is red (${RED_SHA:0:7})"
  url=$(gh issue create --title "$title" --label trunk-red ${login:+--assignee "$login"} --body "$note" 2>/dev/null ||
        gh issue create --title "$title" --label trunk-red --body "$note")
  issue=${url##*/}
else
  comment "$note"
fi

# --- 2. 自動 revert の可否 -----------------------------------------------------
[ "$GITHUB_REF_NAME" = "$TBD_TRUNK" ] || { comment "ℹ️ release ブランチは自動 revert しない。release manager が修正（trunk で直して cherry-pick）か revert を入れる"; exit 0; }
[ "${AUTO_REVERT:-true}" = true ] || { comment "ℹ️ 自動 revert は無効（リポジトリ変数 TBD_AUTO_REVERT=false）。build cop が revert（Refs #$issue）を land する"; exit 0; }
red_subject=$(git log -1 --format=%s "$RED_SHA")
if [ "$(git log -1 --format=%ae "$RED_SHA")" = "41898282+github-actions[bot]@users.noreply.github.com" ] &&
   [[ $red_subject == Revert* ]]; then
  comment "⚠️ 自動 revert のあとも赤。build cop が手動対応すること"; exit 0
fi

git fetch --quiet --tags --force origin "$TBD_TRUNK"
git checkout --quiet -B "$TBD_TRUNK" "origin/$TBD_TRUNK"

# 犯人の範囲: 最後に緑だったコミット（last-green）より後ろだけを疑う
base=${BEFORE:-}
[[ ! $base =~ ^0*$ ]] || base=""
if green=$(git rev-parse -q --verify 'refs/tags/last-green^{commit}'); then
  if git merge-base --is-ancestor "$RED_SHA" "$green"; then
    comment "🟢 その後の緑ビルド（\`${green:0:7}\`）で修正済み。revert しない"; exit 0
  elif [ -z "$base" ] || git merge-base --is-ancestor "$base" "$green"; then
    base=$green
  else
    comment "ℹ️ この push の時点で trunk は既に赤だった（直前の緑は \`${green:0:7}\`）。原因側の revert に任せる"; exit 0
  fi
fi
[ -n "$base" ] || { comment "ℹ️ 緑の基準点（last-green）がまだ無いので自動 revert しない。build cop が対応する"; exit 0; }

already=$(git log --format=%B "$RED_SHA..HEAD")
pending=()
for c in $(git rev-list --no-merges "$base..$RED_SHA"); do   # 新しい順
  grep -q "This reverts commit $c" <<<"$already" || pending+=("$c")
done
[ ${#pending[@]} -gt 0 ] || { comment "ℹ️ 既に revert 済み"; exit 0; }

# --- 3. revert（1 コミットにまとめる）----------------------------------------
for c in "${pending[@]}"; do
  if ! git revert --no-commit "$c"; then
    git revert --abort >/dev/null 2>&1 || true
    git reset --hard --quiet HEAD
    comment "⚠️ 自動 revert が衝突した。build cop が手動で revert すること: \`git revert ${pending[*]}\`"
    exit 1
  fi
done
if git diff --cached --quiet; then comment "ℹ️ revert しても差分なし"; exit 0; fi
git commit --quiet \
  -m "Revert ${RED_SHA:0:7}: trunk が赤のため自動 revert" \
  -m "$(for c in "${pending[@]}"; do git log -1 --format='- %h %s' "$c"; done)" \
  -m "$(for c in "${pending[@]}"; do echo "This reverts commit $c."; done)" \
  -m "Refs #$issue"
rev=$(git rev-parse HEAD)

# --- 4. 反映（GITHUB_TOKEN の push はワークフローを起動しないので明示的に起動する）---------
if [ "$TBD_MODE" = queue ]; then
  ref="${TBD_QUEUE_PREFIX}revert-${rev:0:12}"
  git push --quiet origin "HEAD:refs/heads/$ref" || { comment "⚠️ revert を queue に出せなかった。build cop が手動対応すること"; exit 1; }
  gh workflow run tbd-queue.yaml --ref "$ref"
  comment "↩️ 自動 revert \`${rev:0:7}\`（${#pending[@]} commits）を queue に出した（\`$ref\`）。検証が通れば trunk に入る。作者はローカルで直して出し直す"
else
  pushed=0
  for _ in 1 2 3 4 5; do
    if git push --quiet origin "HEAD:$TBD_TRUNK"; then pushed=1; break; fi
    git pull --quiet --rebase origin "$TBD_TRUNK" || { git rebase --abort || true; break; }
  done
  [ "$pushed" = 1 ] || { comment "⚠️ 自動 revert の push に失敗。build cop が手動対応すること"; exit 1; }
  gh workflow run tbd-trunk.yaml --ref "$TBD_TRUNK"
  comment "↩️ 自動 revert: \`$(git rev-parse --short HEAD)\`（${#pending[@]} commits）。再検証を起動した。作者はローカルで直して再 push する"
fi
