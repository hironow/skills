#!/usr/bin/env bash
# queue モードで trunk に入れる唯一の入口。
#   trunk に rebase → queue/<sha> に push（pre-push が検査とローカルビルド）→ CI（tbd-queue）の判定を待つ
#   → 通れば bot が trunk を早送りする。trunk に追い越されたら rebase して出し直す（最大 3 回）。
# Usage: .tbd/bin/land.sh [--no-wait]   exit 3 = 人の承認待ち（queue に残っている）
#                                       exit 4 = 検証が結果を出さなかった（queue に残っている。人が実行をやり直す）
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
[ "$TBD_MODE" = queue ] || die "direct モードなので git push origin $TBD_TRUNK を使う"
{ git diff --quiet && git diff --cached --quiet; } || die "未コミットの変更がある。commit か stash してから実行する"
wait=1; [ "${1:-}" != --no-wait ] || wait=0

for attempt in 1 2 3; do
  git fetch --quiet origin "$TBD_TRUNK"
  git rebase --quiet "origin/$TBD_TRUNK" ||
    die "rebase が衝突した。先に入った変更の意図を理解して解き（git rebase --continue）、合わさった差分をレビューし直してから再実行する"
  if [ "$(git rev-list --count "origin/$TBD_TRUNK..HEAD")" -eq 0 ]; then echo "✓ trunk に入れるコミットはない"; exit 0; fi

  sha=$(git rev-parse HEAD)
  ref="$TBD_QUEUE_PREFIX${sha:0:12}"
  git push --quiet origin "HEAD:refs/heads/$ref"          # pre-push: 検査 + ローカルビルド
  if [ "$wait" = 0 ]; then echo "queue に出した: $ref（結果: gh run list --workflow tbd-queue.yaml --commit $sha）"; exit 0; fi

  echo "▶ CI の判定を待つ: $ref"
  id=""
  for _ in $(seq 1 60); do
    id=$(gh run list --workflow tbd-queue.yaml --commit "$sha" --json databaseId --jq '.[0].databaseId // empty' 2>/dev/null || true)
    [ -z "$id" ] || break
    sleep 5
  done
  [ -n "$id" ] || die "tbd-queue の実行が 5 分たっても見つからない。$ref は queue に出してあるので、出し直さない。GitHub Actions が遅れているだけなら、land.sh をもう一度実行すると待ち直す（状態: gh run list --workflow tbd-queue.yaml --commit $sha）"

  if gh run watch "$id" --exit-status >/dev/null 2>&1; then
    git fetch --quiet origin "$TBD_TRUNK"
    if git merge-base --is-ancestor "$sha" "origin/$TBD_TRUNK"; then
      git rebase --quiet "origin/$TBD_TRUNK"
      echo "✓ trunk に入った: $(git log -1 --format='%h %s' "$sha")"
      exit 0
    fi
  fi
  log=$(gh run view "$id" --log-failed 2>/dev/null || true)
  if grep -q 'TBD-AWAITING-APPROVAL' <<<"$log"; then
    grep '✗' <<<"$log" | sed 's/^.*\t//' >&2 || true
    echo "⏳ 人の承認待ち。$ref は queue に残してある。admin / maintain の人が、コミットが参照する issue に"
    echo "   /tbd approve <sha> とコメントすると、CI が検証をやり直して trunk に入る（結果: gh run list --workflow tbd-queue.yaml）"
    echo "   承認の前に trunk が進んだら、land.sh で出し直したコミットにもう一度承認がいる"
    exit 3
  fi
  if grep -q 'TBD-STALE' <<<"$log"; then
    echo "… trunk が先に進んだので rebase して出し直す（$attempt/3）"
    continue
  fi
  # 検証が結果を出す前に止まった（ランナーの喪失など）: reject は queue を残す。不合格ではなく、直すものも無い
  if git ls-remote --exit-code origin "refs/heads/$ref" >/dev/null 2>&1; then
    warn "検証が結果を出す前に止まった（ランナーが落ちた、など）。不合格ではない。$ref は queue に残してある"
    warn "人に知らせる。人が原因を確かめてから gh run rerun $id --failed で検証をやり直す（出し直さない）"
    exit 4
  fi
  tail -n 40 <<<"$log" >&2
  # 反映の後の処理（事後ステージの起動など）だけが落ちたのなら、変更は trunk に入っている
  if git fetch -q origin "$TBD_TRUNK" && git merge-base --is-ancestor "$sha" FETCH_HEAD; then
    warn "trunk には入った（$(git rev-parse --short "$sha")）。ただし queue の後処理が失敗した（上記）。人に知らせる"
    exit 0
  fi
  die "queue で不合格（上記）。ローカルで直し、ビルドが通ってから再実行する"
done
die "3 回続けて trunk に追い越された。少し待ってから再実行する"
