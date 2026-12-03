#!/usr/bin/env bash
# CI（tbd-audit、平日朝）: TBD からの逸脱を棚卸しして tbd-audit issue 1 件にまとめ、直近 7 日の推移を出す。
# 指標は傾向を見るためのもので、目標値にしない（DORA）。逸脱ゼロなら issue を閉じる。
# env: GH_TOKEN GITHUB_REPOSITORY [RELEASE_MAX_AGE_DAYS=90] [GITHUB_STEP_SUMMARY]
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
: "${GITHUB_REPOSITORY:?}"
git fetch --quiet --tags --force origin "+refs/heads/*:refs/remotes/origin/*"
trunk="origin/$TBD_TRUNK"
now=$(date +%s)
day=86400
today=$(date -u +%F)
week_ago=$(date -u -d '7 days ago' +%F)
report=()
add() { report+=("$1"); }
add_lines() { while IFS= read -r line || [ -n "$line" ]; do [ -z "$line" ] || add "$line"; done; }

# 1-2. ブランチ: 野良 / 残った queue / 古い release
for b in $(git for-each-ref --format='%(refname:lstrip=3)' refs/remotes/origin); do
  age=$(( (now - $(git log -1 --format=%ct "origin/$b")) / 60 ))   # 分
  case "$b" in
    HEAD|"$TBD_TRUNK") ;;
    "$TBD_QUEUE_PREFIX"*)
      [ "$age" -le 60 ] || add "- [ ] queue \`$b\` が ${age} 分残っている（人の承認待ちなら issue に /tbd approve <sha>、検証が始まらないまま止まっているなら作り直して出し直す、不要なら削除）" ;;
    "$TBD_RELEASE_PREFIX"*)
      days=$(( (now - $(git log -1 --format=%ct "$(git merge-base "origin/$b" "$trunk")")) / day ))
      [ "$days" -le "${RELEASE_MAX_AGE_DAYS:-90}" ] ||
        add "- [ ] release ブランチ \`$b\` が ${days} 日経過。本番で使っていなければ \`.tbd/bin/release.sh retire $b\`" ;;
    *) add "- [ ] 野良ブランチ \`$b\`（最終コミット $(git log -1 --format=%cr "origin/$b")）→ trunk に載せて削除" ;;
  esac
done

# 3. open な PR（PR 機能を無効化していれば 0 件 / API エラーは無視）
add_lines < <(gh pr list --state open --json number,title \
  --jq '.[] | "- [ ] open な PR #\(.number) \(.title) → trunk 直コミットに切り替えて閉じる"' 2>/dev/null || true)

# 4. feature flag（.tbd/flags: name type issue owner remove_by）
if [ -f .tbd/flags ]; then
  limit=$(date -u -d "+${TBD_RELEASE_FLAG_MAX_DAYS} days" +%F)
  add_lines < <(awk -v today="$today" -v limit="$limit" '!/^[[:space:]]*#/ && NF {
    if (NF < 5) { printf "- [ ] .tbd/flags の書式が違う行: %s\n", $0; next }
    if ($5 < today) printf "- [ ] feature flag `%s` の削除期限 %s 超過（#%s @%s）→ 片側に確定させてフラグとコードを消す\n", $1, $5, $3, $4
    else if ($2 == "release" && $5 > limit) printf "- [ ] release flag `%s` の期限 %s が長すぎる（最長 %s）→ 期限を詰めるか種類を見直す\n", $1, $5, limit
    else if ($2 !~ /^(release|ops|experiment|permission)$/) printf "- [ ] feature flag `%s` の種類 %s が不明\n", $1, $2
  }' .tbd/flags)
fi

# 5. 期限切れの隔離テスト（.tbd/quarantine: test-id issue owner expires）
[ ! -f .tbd/quarantine ] || add_lines < <(awk -v today="$today" '!/^[[:space:]]*#/ && NF >= 4 && $4 < today {
  printf "- [ ] 隔離テスト `%s` の期限 %s 超過（#%s @%s）→ 直すか、テストごと消す\n", $1, $4, $2, $3 }' .tbd/quarantine)

# 6. 24 時間 trunk に統合されていない in-progress issue
for n in $(gh issue list --label in-progress --state open --json number --jq '.[].number'); do
  labeled=$(gh api "repos/$GITHUB_REPOSITORY/issues/$n/events" --paginate \
    --jq '[.[] | select(.event == "labeled" and .label.name == "in-progress")] | last | .created_at // empty' | tail -n 1)
  [ -n "$labeled" ] && [ $(( now - $(date -d "$labeled" +%s) )) -gt "$day" ] || continue
  if [ -z "$(git log "$trunk" --since='24 hours ago' -E --grep="#${n}([^0-9]|$)" --format=%h)" ]; then
    who=$(gh issue view "$n" --json assignees --jq '[.assignees[].login | "@" + .] | join(" ")')
    add "- [ ] #$n（in-progress）に 24 時間 trunk へのコミットがない ${who} → 未完成でも flag の裏で今日統合する"
  fi
done

# 7. 10 分以上赤のままの trunk / 開いている flaky-test
add_lines < <(gh issue list --label trunk-red --state open --json number,createdAt \
  --jq ".[] | select((now - (.createdAt | fromdateiso8601)) > 600) | \"- [ ] trunk が赤のまま \(((now - (.createdAt | fromdateiso8601)) / 60 | floor)) 分（#\(.number)）→ 直すより先に revert\"")
add_lines < <(gh issue list --label flaky-test --state open --json number \
  --jq '.[] | "- [ ] 不安定なテストの報告が未対応（#\(.number)）→ 直すか期限付きで隔離する"' 2>/dev/null || true)

# 8. 人が見るべきコミット（直近 7 日の例外トレーラー）
add_lines < <(git log "$trunk" --since='7 days ago' -E --grep='^TBD-(Large|Test)-Change:' \
  --format='- [ ] 例外トレーラー付き %h %s（%an）→ 妥当だったか人が確認')

# 9. ビルド時間（queue の所要時間の中央値。10 分超は遅い）
median=$(gh run list --workflow tbd-queue.yaml --created ">=$week_ago" --limit 200 --json conclusion,createdAt,updatedAt \
  --jq '[.[] | select(.conclusion == "success") | ((.updatedAt | fromdateiso8601) - (.createdAt | fromdateiso8601))] | sort
        | if length > 0 then .[length / 2 | floor] else empty end' 2>/dev/null || true)
[ -z "$median" ] || [ "${median%.*}" -le 600 ] ||
  add "- [ ] queue の所要時間の中央値が $(( ${median%.*} / 60 )) 分（目安 10 分以内）→ 速い段と遅い段（TBD_POSTLAND_CMD）に分けるか、影響範囲テストを入れる"

# --- 推移（直近 7 日）---------------------------------------------------------
landed=$(git rev-list --count --no-merges --since='7 days ago' "$trunk")
assisted=$(git log "$trunk" --since='7 days ago' --no-merges --format=%B | grep -c '^Assisted-by:' || true)
reverts=$(git log "$trunk" --since='7 days ago' --format=%s | grep -c '^Revert' || true)
auto_reverts=$(git log "$trunk" --since='7 days ago' --format=%s | grep -c '自動 revert' || true)
red=$(gh issue list --label trunk-red --state all --search "created:>=$week_ago" --limit 200 --json createdAt,closedAt \
  --jq '"\(length) 回 / 合計 \([.[] | select(.closedAt) | ((.closedAt | fromdateiso8601) - (.createdAt | fromdateiso8601))] | add // 0 | . / 60 | floor) 分"' \
  2>/dev/null || echo "取得できず")
median_text="データなし"
[ -z "$median" ] || median_text="$(( ${median%.*} / 60 )) 分"
metrics=$(cat <<EOF
### 直近 7 日の推移（傾向を見るためのもので、目標にはしない）
- trunk に入ったコミット: ${landed}（うちエージェント関与 ${assisted}）
- revert: ${reverts}（うち自動 ${auto_reverts}）
- trunk が赤: ${red}
- queue の所要時間の中央値: ${median_text}
EOF
)
[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "$metrics" >> "$GITHUB_STEP_SUMMARY"
echo "$metrics"

# --- issue に反映 ------------------------------------------------------------
gh label create tbd-audit --color FBCA04 --description "TBD 監査" >/dev/null 2>&1 || true
existing=$(gh issue list --label tbd-audit --state open --json number --jq '.[0].number // empty')
if [ ${#report[@]} -eq 0 ]; then
  [ -z "$existing" ] || gh issue close "$existing" --comment "✓ 逸脱なし（$today）" >/dev/null
  echo "✓ TBD audit: no findings"; exit 0
fi
body=$(printf '%s\n' "## TBD 監査 $today" "" "${report[@]}" "" "$metrics")
if [ -n "$existing" ]; then
  gh issue edit "$existing" --body "$body" >/dev/null
  gh issue comment "$existing" --body "更新: ${#report[@]} 件" >/dev/null
else
  gh issue create --title "TBD 監査: 逸脱 ${#report[@]} 件" --label tbd-audit --body "$body" >/dev/null
fi
printf '%s\n' "${report[@]}"
