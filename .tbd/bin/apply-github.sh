#!/usr/bin/env bash
# リポジトリ管理者が 1 回実行（冪等）: GitHub 側の強制を適用する。要: gh（repo の admin 権限）
#   - PR を無効化（念のため作成も collaborator のみに）
#   - ruleset: trunk 保護（queue モードは required status check「tbd-verify」）/ trunk・queue・release 以外のブランチ作成禁止
#              / release は管理者のみ / v* タグの作成・変更・削除は管理者のみ
#   - オルグのリポジトリ: push ruleset でガードレールのファイル変更を管理者に限る（Team 以上）。
#     検証と人の承認を通ったコミットを bot が反映できるよう、GitHub Actions を例外にする
#   - Dependabot のセキュリティ更新（PR を作る）を止める。アラートは残す
#   - ラベル
# usage: .tbd/bin/apply-github.sh [owner/repo]
set -euo pipefail
# shellcheck source=/dev/null
. "$(git rev-parse --show-toplevel)/.tbd/bin/lib.sh"
repo=${1:-$(repo_slug)}
manual=()

info=$(gh api "repos/$repo" --jq '"\(.default_branch) \(.owner.type) \(.private) \(.has_issues)"')
read -r default owner_type private has_issues <<<"$info"
[ "$default" = "$TBD_TRUNK" ] || die "default branch '$default' と TBD_TRUNK '$TBD_TRUNK' が違う"
echo "対象: $repo（$owner_type, private=$private, mode=$TBD_MODE）"

# 0) issue は TBD の土台（コミットの参照、承認、trunk-red、監査）
if [ "$has_issues" != true ]; then
  if gh api -X PATCH "repos/$repo" -F has_issues=true >/dev/null 2>&1; then echo "✓ issues enabled"
  else manual+=("Settings > General > Features で「Issues」を有効にする（TBD は issue を前提にする）"); fi
fi

# 1) PR を無効化
gh api -X PATCH "repos/$repo" -F has_pull_requests=false -f pull_request_creation_policy=collaborators_only >/dev/null 2>&1 ||
  gh api -X PATCH "repos/$repo" -F has_pull_requests=false >/dev/null 2>&1 || true
if [ "$(gh api "repos/$repo" --jq '.has_pull_requests')" = false ]; then
  echo "✓ pull requests disabled"
else
  manual+=("Settings > General > Features で「Pull requests」を無効にする")
fi

# 1b) Dependabot は PR を作る（version updates は .github/dependabot.y(a)ml、security updates は設定）
if gh api -X DELETE "repos/$repo/automated-security-fixes" >/dev/null 2>&1; then
  echo "✓ Dependabot security updates disabled（アラートは有効のまま）"
else
  manual+=("Settings > Code security で Dependabot security updates を無効にする（PR を作るため。アラートは残す）")
fi
for f in .github/dependabot.yml .github/dependabot.yaml; do
  [ ! -f "$TBD_ROOT/$f" ] || manual+=("$f を削除する（version updates は PR を作る。依存の更新は通常のコミットで land する）")
done

# 2) rulesets
upsert() {  # $1=name, stdin=JSON
  local body id
  body=$(cat)
  id=$(gh api "repos/$repo/rulesets" \
       --jq ".[] | select(.name == \"$1\" and .source_type == \"Repository\") | .id" 2>/dev/null) || return 1
  if [ -n "$id" ]; then
    gh api -X PUT "repos/$repo/rulesets/$id" --input - <<<"$body" >/dev/null || return 1
  else
    gh api -X POST "repos/$repo/rulesets" --input - <<<"$body" >/dev/null || return 1
  fi
  echo "✓ ruleset $1"
}
admin='[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]'
# GitHub Actions（App id 15368）: queue の検証と人の承認を通ったコミットを bot が trunk に反映する
admin_and_actions='[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}, {"actor_id": 15368, "actor_type": "Integration", "bypass_mode": "always"}]'
checks=''
[ "$TBD_MODE" != queue ] || checks=', {"type": "required_status_checks", "parameters": {"strict_required_status_checks_policy": false, "do_not_enforce_on_create": false, "required_status_checks": [{"context": "tbd-verify"}]}}'

if upsert tbd-trunk <<JSON
{"name": "tbd-trunk", "target": "branch", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
 "rules": [{"type": "deletion"}, {"type": "non_fast_forward"}, {"type": "required_linear_history"}$checks],
 "bypass_actors": []}
JSON
then
  upsert tbd-no-other-branches <<JSON
{"name": "tbd-no-other-branches", "target": "branch", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["~ALL"],
   "exclude": ["refs/heads/$TBD_TRUNK", "refs/heads/${TBD_QUEUE_PREFIX}*", "refs/heads/${TBD_RELEASE_PREFIX}*"]}},
 "rules": [{"type": "creation"}],
 "bypass_actors": []}
JSON
  upsert tbd-release-branches <<JSON
{"name": "tbd-release-branches", "target": "branch", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["refs/heads/${TBD_RELEASE_PREFIX}*"], "exclude": []}},
 "rules": [{"type": "creation"}, {"type": "update"}, {"type": "deletion"}, {"type": "non_fast_forward"}],
 "bypass_actors": $admin}
JSON
  upsert tbd-release-tags <<JSON
{"name": "tbd-release-tags", "target": "tag", "enforcement": "active",
 "conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": []}},
 "rules": [{"type": "creation"}, {"type": "update"}, {"type": "deletion"}, {"type": "non_fast_forward"}],
 "bypass_actors": $admin}
JSON
  if [ "$owner_type" = Organization ]; then
    upsert tbd-guardrail-files <<JSON ||
{"name": "tbd-guardrail-files", "target": "push", "enforcement": "active",
 "rules": [{"type": "file_path_restriction", "parameters": {"restricted_file_paths":
   [".github/workflows/**", ".githooks/**", ".tbd/bin/**", ".tbd/config", ".claude/**"]}}],
 "bypass_actors": $admin_and_actions}
JSON
      manual+=("push ruleset（ガードレールのファイル保護）を GitHub が受け付けなかった（Team 未満のオルグか、GitHub Actions を例外にできない）。無くても、ガードレールのファイルは人の承認の規則と Claude Code のガードで守られる。例外のない push ruleset は、承認済みの変更を bot が反映するのも止めるので作らない")
  else
    echo "（個人アカウントには push ruleset が無い。ガードレールのファイルは Reviewed-by の規則と Claude Code のガードで守る）"
  fi
else
  manual+=("ruleset を作れなかった（private リポジトリには所有者のプランが必要: 個人は Pro、オルグは Team 以上。個人の Pro はオルグのリポジトリには効かない）。.tbd/config を TBD_MODE=\"direct\" にして、事後の自動 revert と監査で運用する")
  [ "$TBD_MODE" = direct ] || manual+=("今の TBD_MODE=queue はサーバーで強制できない")
fi

# 3) ラベル
for l in "trunk-red B60205 trunk のビルドが赤" "tbd-violation D93F0B TBD ポリシー違反" "tbd-audit FBCA04 TBD 監査" \
         "flaky-test FBCA04 不安定なテスト（隔離か修正が必要）" "in-progress 0E8A16 着手中（数時間おきに trunk へ統合する）" \
         "agent-ready 1D76DB エージェントが着手してよい（書き込み権限のある人が付ける）"; do
  read -r name color desc <<<"$l"
  gh api -X POST "repos/$repo/labels" -f name="$name" -f color="$color" -f description="$desc" >/dev/null 2>&1 ||
    gh api -X PATCH "repos/$repo/labels/$name" -f color="$color" -f description="$desc" >/dev/null
done
echo "✓ labels"

# 4) 残った手作業と確認
if [ ${#manual[@]} -gt 0 ]; then
  echo "--- 手動で必要な作業 ---"; printf -- '- %s\n' "${manual[@]}"
fi
echo "--- 確認 ---"
if [ "$TBD_MODE" = queue ]; then
  echo "git push --no-verify origin HEAD:$TBD_TRUNK  → 未検証のコミットとして拒否されれば OK"
fi
echo "git push --no-verify origin HEAD:refs/heads/tbd-probe  → ブランチ作成として拒否されれば OK"
