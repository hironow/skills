#!/usr/bin/env bash
# ビルドの入口。Usage: build.sh local|verify|postland
#   local    : pre-push 用（TBD_LOCAL_BUILD_CMD）
#   verify   : queue の検証（TBD_BUILD_CMD）
#   postland : trunk に入った後（queue モードは TBD_POSTLAND_CMD、direct モードは TBD_BUILD_CMD + TBD_POSTLAND_CMD）
# verify / postland の失敗はそのまま赤。.tbd/config が TBD_BUILD_RETRIES=1 のときだけ、同じコミットで 1 回だけ再実行し、
# 再実行で通れば flaky として報告する。
set -euo pipefail
# git が hook に渡す「このリポジトリを指す変数」を消す（githooks(5)）。残すと、ビルドが別の場所で実行する git が
# このリポジトリに作用する（worktree からの push では GIT_DIR が渡る）。呼び出し側の git 設定（GIT_CONFIG*）は残す
# shellcheck disable=SC2046
unset $(git rev-parse --local-env-vars | grep -v '^GIT_CONFIG')
TBD_BUILD_RETRIES=0   # 再実行を有効にできるのは .tbd/config だけ（環境変数では変えられない）
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
case "$TBD_BUILD_RETRIES" in 0|1) ;; *) die "TBD_BUILD_RETRIES は 0 か 1（今は '$TBD_BUILD_RETRIES'）" ;; esac

stage=${1:?usage: build.sh local|verify|postland}
case "$stage" in
  local)    cmd=$TBD_LOCAL_BUILD_CMD; retry=0 ;;
  verify)   cmd=$TBD_BUILD_CMD; retry=$TBD_BUILD_RETRIES ;;
  postland) cmd=$TBD_POSTLAND_CMD; retry=$TBD_BUILD_RETRIES
            [ "$TBD_MODE" != direct ] || cmd="$TBD_BUILD_CMD${TBD_POSTLAND_CMD:+ && $TBD_POSTLAND_CMD}" ;;
  *) die "unknown stage: $stage" ;;
esac
out() { [ -z "${GITHUB_OUTPUT:-}" ] || echo "$1" >> "$GITHUB_OUTPUT"; }
if [ -z "$cmd" ]; then echo "（$stage: 実行するビルドはない）"; out flaky=false; exit 0; fi

# ビルドに関係しない変更はビルドを省く（local / verify だけ）:
# TBD_SKIP_BUILD_PATHS に当てはまるファイル（文書など）を除き、TBD_BUILD_PATHS（空なら全部）に当てはまるものが無いとき
if [ "$stage" != postland ] && { [ -n "${TBD_SKIP_BUILD_PATHS:-}" ] || [ -n "${TBD_BUILD_PATHS:-}" ]; }; then
  changed=$(git -C "$TBD_ROOT" diff --name-only "${TBD_BUILD_BASE:-origin/$TBD_TRUNK}...HEAD" 2>/dev/null || true)
  relevant=$changed
  [ -z "${TBD_SKIP_BUILD_PATHS:-}" ] || relevant=$(grep -Ev -- "$TBD_SKIP_BUILD_PATHS" <<<"$relevant" || true)
  [ -z "${TBD_BUILD_PATHS:-}" ] || relevant=$(grep -E -- "$TBD_BUILD_PATHS" <<<"$relevant" || true)
  if [ -n "$changed" ] && [ -z "$relevant" ]; then
    echo "（$stage: 変更した $(wc -l <<<"$changed") ファイルはビルドに関係しないのでビルドを省く）"
    out flaky=false; exit 0
  fi
fi

# 手元にツールチェーンを用意できない環境（クラウドのエージェントなど）: TBD_LOCAL_BUILD_CHECK が失敗したら
# 手元のビルドは省いて queue の検証に任せる（tbd-verify が同じコミットを必ずビルドする）
if [ "$stage" = local ] && [ -n "${TBD_LOCAL_BUILD_CHECK:-}" ] &&
   ! (cd "$TBD_ROOT" && bash -c "$TBD_LOCAL_BUILD_CHECK") >/dev/null 2>&1; then
  warn "この環境ではビルドできない（TBD_LOCAL_BUILD_CHECK が失敗）。手元のビルドを省き、queue の検証に任せる"
  out flaky=false; exit 0
fi

# 隔離中の flaky テスト（テストランナー側でブロッキング対象から外す）
TBD_QUARANTINE_IDS=$(awk '!/^[[:space:]]*#/ && NF { printf "%s ", $1 }' "$TBD_ROOT/.tbd/quarantine" 2>/dev/null || true)
export TBD_QUARANTINE_IDS

run_all() {
  local mode
  for mode in $TBD_FLAG_MODES; do
    echo "▶ [$stage] TBD_FLAGS=$mode: $cmd"
    (cd "$TBD_ROOT" && TBD_FLAGS=$mode bash -c "$cmd") || return 1
  done
}

start=$(date +%s)
if run_all; then
  flaky=false
elif [ "$retry" = 1 ]; then
  echo "! 失敗。不安定なテストか切り分けるため、同じコミットで 1 回だけ再実行する"
  run_all || { out flaky=false; exit 1; }
  flaky=true
  echo "! 再実行で通った: 不安定なテストがある（flaky-test issue に報告し、.tbd/quarantine で隔離するか直す）"
else
  exit 1
fi
out "flaky=$flaky"
out "seconds=$(( $(date +%s) - start ))"
