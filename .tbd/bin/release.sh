#!/usr/bin/env bash
# リリース担当（Merge Meister）用。TBD のリリース規律を手順として強制する。
#   tag    <vX.Y.Z> [commit]       緑のコミットにリリースタグ（既定: last-green）。基本はこれだけ＝trunk からリリース
#   cut    <name> [commit|tag]     release/<name> を緑のコミットから just-in-time で切る（必要な時だけ）
#   pick   <release/name> <sha>... trunk で緑になった修正だけを cherry-pick -x（trunk が先、が絶対）
#   retire <release/name>          先頭にタグがあることを確認して release ブランチを削除
set -euo pipefail
root=$(git rev-parse --show-toplevel); cd "$root"
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
git fetch --quiet --tags --force origin "+refs/heads/*:refs/remotes/origin/*"
trunk="origin/$TBD_TRUNK"

resolve()  { git rev-parse --verify --quiet "$1^{commit}" || die "コミットが見つからない: $1"; }
on_trunk() { git merge-base --is-ancestor "$1" "$trunk"; }
is_green() { [ "$(green_runs "$1")" -gt 0 ]; }
clean() { { git diff --quiet && git diff --cached --quiet; } || die "作業ツリーを clean にしてから実行する"; }

cmd=${1:-}; shift || true
case "$cmd" in
  tag)
    ver=${1:?usage: tag vX.Y.Z [commit]}; sha=$(resolve "${2:-last-green}")
    [[ $ver =~ ^v[0-9] ]] || die "タグは vX.Y.Z 形式"
    on_trunk "$sha" || [ -n "$(git branch -r --contains "$sha" --list "origin/${TBD_RELEASE_PREFIX}*")" ] ||
      die "${sha:0:7} は trunk にも release ブランチにもない"
    is_green "$sha" || die "${sha:0:7} の CI（tbd-queue / tbd-trunk）が緑ではない（last-green を選ぶ）"
    git tag -a "$ver" "$sha" -m "Release $ver"
    git push origin "refs/tags/$ver"
    echo "✓ $ver -> ${sha:0:7}" ;;

  cut)
    name=${1:?usage: cut <name> [commit|tag]}; sha=$(resolve "${2:-last-green}")
    on_trunk "$sha" || die "release ブランチは trunk 上のコミットから切る"
    is_green "$sha" || die "${sha:0:7} の CI（tbd-queue / tbd-trunk）が緑ではない"
    branch="$TBD_RELEASE_PREFIX$name"
    git rev-parse --verify --quiet "refs/remotes/origin/$branch" >/dev/null && die "$branch は既にある"
    TBD_RELEASE_MANAGER=1 git push origin "$sha:refs/heads/$branch"
    echo "✓ $branch を ${sha:0:7} から作成。開発は trunk で全速のまま続ける（コードフリーズしない）" ;;

  pick)
    branch=${1:?usage: pick <release/name> <sha>...}; shift
    [[ $branch == "$TBD_RELEASE_PREFIX"* ]] || die "$branch は release ブランチではない"
    [ $# -gt 0 ] || die "cherry-pick する trunk のコミットを指定する"
    resolve "refs/remotes/origin/$branch" >/dev/null
    shas=()
    for c in "$@"; do
      c=$(resolve "$c")
      on_trunk "$c" || die "${c:0:7} は trunk にない。修正は必ず trunk に先に入れる"
      git merge-base --is-ancestor "$c" last-green ||
        die "${c:0:7} を含む緑ビルドがまだない（last-green に含まれてから pick する）"
      shas+=("$c")
    done
    clean
    prev=$(git symbolic-ref --short HEAD)
    git switch --quiet --detach "origin/$branch"   # ローカルブランチは作らない
    if ! git cherry-pick -x "${shas[@]}"; then
      git cherry-pick --abort; git switch --quiet "$prev"
      die "cherry-pick が衝突。trunk 側の修正を release に合う形に小さく分けて trunk に入れ直す"
    fi
    TBD_RELEASE_MANAGER=1 git push origin "HEAD:refs/heads/$branch"
    git switch --quiet "$prev"
    echo "✓ ${#shas[@]} commits を $branch に cherry-pick" ;;

  retire)
    branch=${1:?usage: retire <release/name>}
    head=$(resolve "refs/remotes/origin/$branch")
    [ -n "$(git tag --points-at "$head" 'v*')" ] ||
      die "$branch の先頭 ${head:0:7} にリリースタグがない。先に tag を打つ（消すとコミットが失われる）"
    TBD_RELEASE_MANAGER=1 git push origin --delete "refs/heads/$branch"
    echo "✓ $branch を削除（release ブランチは trunk にマージしない）" ;;

  *) sed -n '2,7p' "$0"; exit 2 ;;
esac
