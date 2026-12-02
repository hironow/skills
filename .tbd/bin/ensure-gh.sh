#!/usr/bin/env bash
# CI 用: gh（GitHub CLI）が無いランナー（m4k3-co の self-hosted プールなど）に入れる。
# 版は TBD_GH_VERSION（例: 2.83.1。空か latest なら最新のリリース）。tarball はそのリリースの checksums で確かめる。
# 入れられなくても失敗にはしない（警告だけ）。gh が無いと承認の確認・issue の起票・ワークフローの起動ができない。
set -euo pipefail

if command -v gh >/dev/null 2>&1; then gh --version | head -n1; exit 0; fi
warn() { echo "::warning::gh を入れられなかった: $*"; exit 0; }

auth=()
[ -z "${GH_TOKEN:-}" ] || auth=(-H "Authorization: Bearer $GH_TOKEN")
api() { curl -fsSL "${auth[@]}" "$@"; }
ver=${TBD_GH_VERSION:-latest}
if [ "$ver" = latest ]; then
  ver=$(api https://api.github.com/repos/cli/cli/releases/latest | sed -n 's/^ *"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p') ||
    warn "最新のリリースが分からない"
  [ -n "$ver" ] || warn "最新のリリースが分からない"
fi
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) warn "対応していない CPU（$(uname -m)）" ;;
esac

name="gh_${ver}_linux_${arch}"
dir="${RUNNER_TEMP:-/tmp}/tbd-gh-$ver"
base="https://github.com/cli/cli/releases/download/v$ver"
mkdir -p "$dir"
curl -fsSL -o "$dir/$name.tar.gz" "$base/$name.tar.gz" || warn "$base/$name.tar.gz を取得できない"
curl -fsSL -o "$dir/checksums.txt" "$base/gh_${ver}_checksums.txt" || warn "checksums を取得できない"
(cd "$dir" && grep " $name.tar.gz\$" checksums.txt | sha256sum -c --status) || warn "$name.tar.gz の sha256 が合わない"
tar -xzf "$dir/$name.tar.gz" -C "$dir"
echo "$dir/$name/bin" >> "${GITHUB_PATH:-/dev/null}"
"$dir/$name/bin/gh" --version | head -n1
