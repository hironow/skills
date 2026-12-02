#!/usr/bin/env bash
# TBD commit policy. Usage: check-commits.sh <git rev-list args>   e.g. origin/main..HEAD
# pre-push と CI（tbd-queue の tbd-verify / tbd-trunk の policy）が同じ規則で使う。違反があれば exit 1。
# 人の承認が要る違反（大きすぎる / 人のレビューが要るパス）は、Reviewed-by: か、コミットが参照する issue への
# 「/tbd approve <sha>」コメント（admin / maintain の人）で通る。
#   TBD_APPROVAL=defer（queue に出す pre-push）: 承認待ちは警告だけにして queue に出す
#   承認待ちだけが残ったら「TBD-AWAITING-APPROVAL」と、承認が要るコミットを「TBD-NEEDS-APPROVAL <sha> <issue...>」で出す
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
[ $# -gt 0 ] || { echo "usage: check-commits.sh <rev-list args>" >&2; exit 2; }

commits=$(git rev-list --reverse "$@")   # 不正な範囲はここで失敗させる
fail=0 hard=0 waiting=()
for sha in $commits; do
  short=$(git rev-parse --short "$sha")
  subject=$(git log -1 --format=%s "$sha")
  msg=$(git log -1 --format=%B "$sha")
  email=$(git log -1 --format=%ae "$sha")
  bad() { echo "✗ $short $*: $subject"; fail=1; hard=1; }
  # 人の承認が要る違反: 承認済みなら通す / defer なら警告 / それ以外は承認待ちとして落とす
  needs_human() {
    local who
    if who=$(approved "$sha"); then echo "✓ $short $* — @$who が GitHub で承認済み: $subject"; return; fi
    if [ "${TBD_APPROVAL:-}" = defer ]; then
      echo "⏳ $short $* — queue で人の承認を待つ（issue に /tbd approve $short）: $subject"; return
    fi
    echo "✗ $short $*。人が確認して Reviewed-by: を付けるか、queue モードなら issue に /tbd approve $short とコメントする: $subject"
    fail=1; waiting+=("$sha $(issues_of "$sha" | tr '\n' ' ')")
  }

  # 1) マージコミット禁止（同期は git pull --rebase）
  [ "$(git rev-list --parents -n1 "$sha" | wc -w)" -le 2 ] || bad "マージコミットは禁止。rebase で履歴を直線にする"

  # 2) fixup!/squash! を trunk に載せない
  case "$subject" in fixup!*|squash!*|amend!*) bad "fixup/squash コミットは push 前に畳む" ;; esac

  # 本物の revert（親の上で revert し直すと同じツリーになる）は 3〜6 を免除する
  if genuine_revert "$sha"; then continue; fi

  # 3) issue 参照必須（bot は免除）
  case "$email" in *'github-actions[bot]'*) ;; *)
    grep -Eq "$TBD_ISSUE_PATTERN" <<<"$msg" || bad "issue 参照がない（Refs #123 / Closes #123）" ;;
  esac

  # 4) 小さなコミット（行数と触るファイル数。削除だけのファイルと生成物は数えない）
  read -r lines files < <(git show --numstat --format= "$sha" |
    EX="$TBD_SIZE_EXCLUDE" awk '$1 == "-" || $3 ~ ENVIRON["EX"] { next }
      $1 > 0 { lines += $1 + $2; files++ } END { print lines + 0, files + 0 }')
  if [ "$lines" -gt "$TBD_MAX_LINES" ] || [ "$files" -gt "$TBD_MAX_FILES" ]; then
    if has_trailer TBD-Large-Change "$msg" && { ! has_trailer Assisted-by "$msg" || has_trailer Reviewed-by "$msg"; }; then
      echo "! $short ${lines}行 / ${files}ファイル — TBD-Large-Change で例外扱い（監査に載る）: $subject"
    else
      needs_human "${lines}行 / ${files}ファイル（上限 ${TBD_MAX_LINES}行 / ${TBD_MAX_FILES}ファイル）。まず分割か flag / branch by abstraction で刻む。刻めない理由があれば人が例外として承認する"
    fi
  fi

  # 5) テストの骨抜き（テストファイルの削除 / skip・only・xfail の追加）
  tests=$(git show --name-only --format= "$sha" | grep -E "$TBD_TEST_PATHS" || true)
  if [ -n "$tests" ] && ! has_trailer TBD-Test-Change "$msg"; then
    deleted=$(git show --diff-filter=D --name-only --format= "$sha" | grep -E "$TBD_TEST_PATHS" || true)
    # shellcheck disable=SC2086
    skips=$(git show --format= --unified=0 "$sha" -- $tests | grep -E '^\+' | grep -vE '^\+\+\+ ' |
            grep -E "$TBD_SKIP_PATTERNS" || true)
    [ -z "$deleted" ] || bad "テストファイルを削除している（$(tr '\n' ' ' <<<"$deleted")）。理由を TBD-Test-Change: に書く"
    [ -z "$skips" ] || bad "テストに skip/only/xfail を足している。理由を TBD-Test-Change: に書く"
  fi

  # 6) 人のレビューが要るパス
  touched=$(git show --name-only --format= "$sha" | grep -E "$TBD_SENSITIVE_PATHS" || true)
  if [ -n "$touched" ] && ! has_trailer Reviewed-by "$msg"; then
    needs_human "人のレビューが要るパスを変えている（$(tr '\n' ' ' <<<"$touched" | cut -c1-120)）"
  fi
done

if [ "$fail" -eq 0 ]; then echo "✓ TBD commit policy OK"; exit 0; fi
if [ "$hard" -eq 0 ]; then
  echo "TBD-AWAITING-APPROVAL: 人の承認待ち（それ以外の規則は満たしている）"
  printf 'TBD-NEEDS-APPROVAL %s\n' "${waiting[@]}" | sort -u
fi
exit 1
