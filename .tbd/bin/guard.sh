#!/usr/bin/env bash
# CI（tbd-guard）: trunk 以外への push を取り締まる。
#   野良ブランチ → 削除 + 違反 issue
#   release/*    → trunk から切られたか / 追加コミットが trunk からの cherry-pick -x か
#   v* タグ      → trunk か release 上の緑コミットか（違反なら削除）
# env: GH_TOKEN GITHUB_REPOSITORY REF_TYPE REF_NAME AFTER [BEFORE] [PUSHER] [STRAY_ACTION=delete]
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
: "${GITHUB_REPOSITORY:?}" "${REF_TYPE:?}" "${REF_NAME:?}" "${AFTER:?}"
git fetch --quiet --tags --force origin "+refs/heads/*:refs/remotes/origin/*"
trunk="origin/$TBD_TRUNK"

violation() {  # $1=title $2=body → issue を作って失敗終了
  gh label create tbd-violation --color D93F0B --description "TBD ポリシー違反" >/dev/null 2>&1 || true
  gh issue create --title "$1" --label tbd-violation ${PUSHER:+--assignee "$PUSHER"} --body "$2" >/dev/null 2>&1 ||
    gh issue create --title "$1" --label tbd-violation --body "$2" >/dev/null
  echo "✗ $1"; exit 1
}

case "$REF_TYPE:$REF_NAME" in
  "branch:$TBD_QUEUE_PREFIX"*) echo "queue は tbd-queue が扱う"; exit 0 ;;

  "branch:$TBD_RELEASE_PREFIX"*)
    if [[ ${BEFORE:-0} =~ ^0+$ ]]; then
      git merge-base --is-ancestor "$AFTER" "$trunk" ||
        violation "release ブランチ $REF_NAME が trunk 外から作られた" \
          "release ブランチは trunk 上の緑コミット（またはリリースタグ）から \`.tbd/bin/release.sh cut\` で切る。"
      echo "✓ $REF_NAME は trunk から切られている"; exit 0
    fi
    bad=()
    for c in $(git rev-list "$BEFORE..$AFTER"); do
      src=$(git log -1 --format=%B "$c" | sed -n 's/^(cherry picked from commit \([0-9a-f]*\))$/\1/p' | tail -n 1)
      if [ -z "$src" ] || ! git merge-base --is-ancestor "$src" "$trunk" 2>/dev/null; then bad+=("$c"); fi
    done
    [ ${#bad[@]} -eq 0 ] ||
      violation "release ブランチ $REF_NAME に trunk を経由しないコミット" \
        "修正は必ず trunk に先に入れ、緑を確認してから \`.tbd/bin/release.sh pick\`（cherry-pick -x）で持ってくる。
違反コミット: ${bad[*]}"
    echo "✓ $REF_NAME の追加コミットはすべて trunk からの cherry-pick" ;;

  "branch:"*)
    if [ "${STRAY_ACTION:-delete}" = delete ]; then
      git push --quiet origin --delete "refs/heads/$REF_NAME"; act="削除した"
    else
      act="残している（TBD_STRAY_BRANCH_ACTION=report）"
    fi
    violation "trunk 以外のブランチへの push: $REF_NAME" \
      "このリポジトリは Trunk-Based Development（trunk 直コミット）。ブランチ \`$REF_NAME\` はサーバーから${act}。
コミット \`${AFTER:0:7}\` は手元に残っているので trunk に載せ直す:
\`\`\`
git switch $TBD_TRUNK && git pull --rebase && git cherry-pick HEAD..$REF_NAME && git push && git branch -D $REF_NAME
\`\`\`
未完成なら feature flag の裏で（既定 OFF で）push する。" ;;

  "tag:v"*)
    sha=$(git rev-parse "refs/tags/$REF_NAME^{commit}")
    on=""
    for b in "$trunk" $(git for-each-ref --format='%(refname:short)' "refs/remotes/origin/$TBD_RELEASE_PREFIX"); do
      if git merge-base --is-ancestor "$sha" "$b"; then on=$b; break; fi
    done
    green=$(green_runs "$sha")
    if [ -z "$on" ] || [ "${green:-0}" -eq 0 ]; then
      # タグの ruleset（作成・削除は管理者のみ）がある場合は削除できないので報告だけになる
      if git push --quiet origin --delete "refs/tags/$REF_NAME" 2>/dev/null; then act="削除した"; else act="削除できなかった（ruleset）。管理者が確認して消す"; fi
      violation "不正なリリースタグ $REF_NAME（${act}）" \
        "リリースタグは trunk（または release ブランチ）上で tbd-trunk が緑のコミットにだけ打つ（\`.tbd/bin/release.sh tag\`）。
対象: \`${sha:0:7}\` / 所属: ${on:-なし} / 緑ビルド: ${green:-0}"
    fi
    echo "✓ $REF_NAME → ${sha:0:7}（$on, green）" ;;

  *) echo "対象外: $REF_TYPE $REF_NAME" ;;
esac
