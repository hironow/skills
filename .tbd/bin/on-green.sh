#!/usr/bin/env bash
# CI（tbd-trunk の build が緑）: last-green タグを前進させ、解消した trunk-red issue を閉じる。
# env: GH_TOKEN GREEN_SHA
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
: "${GREEN_SHA:?}"
git fetch --quiet --tags --force origin "$TBD_TRUNK"

# last-green は前にしか進めない（古いコミットのビルドが後から終わっても巻き戻さない）
if cur=$(git rev-parse -q --verify 'refs/tags/last-green^{commit}') &&
   git merge-base --is-ancestor "$GREEN_SHA" "$cur"; then
  echo "last-green (${cur:0:7}) は既に ${GREEN_SHA:0:7} 以降"
else
  git tag -f last-green "$GREEN_SHA"
  git push --quiet --force origin refs/tags/last-green
  echo "last-green -> ${GREEN_SHA:0:7}"
fi

# 記録された最後の赤コミットがこの緑コミットに含まれていれば issue を閉じる
for n in $(gh issue list --label trunk-red --state open --json number --jq '.[].number'); do
  red=$(gh issue view "$n" --json body,comments --jq '.body, .comments[].body' |
        grep -o 'tbd-red-sha: [0-9a-f]*' | tail -n 1 | cut -d' ' -f2)
  if [ -z "$red" ] || { git cat-file -e "$red^{commit}" 2>/dev/null && git merge-base --is-ancestor "$red" "$GREEN_SHA"; }; then
    gh issue close "$n" --comment "🟢 \`${GREEN_SHA:0:7}\` で緑に戻った" >/dev/null
    echo "closed #$n"
  fi
done
