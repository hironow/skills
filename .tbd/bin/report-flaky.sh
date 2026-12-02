#!/usr/bin/env bash
# CI: 再実行で通ったビルド（不安定なテストあり）を flaky-test issue に記録する。
# env: GH_TOKEN SHA RUN_URL STAGE
set -euo pipefail
: "${SHA:?}" "${RUN_URL:?}" "${STAGE:?}"
gh label create flaky-test --color FBCA04 --description "不安定なテスト（隔離か修正が必要）" >/dev/null 2>&1 || true
line="- \`${SHA:0:7}\`（$STAGE）: 1 回目が失敗し、再実行で通った。$RUN_URL"
issue=$(gh issue list --label flaky-test --state open --json number --jq '.[0].number // empty')
if [ -n "$issue" ]; then
  gh issue comment "$issue" --body "$line" >/dev/null
else
  gh issue create --title "不安定なテストがある（flaky）" --label flaky-test --body "$line

1 回目の失敗ログからテストを特定し、直すか \`.tbd/quarantine\` に issue・担当・期限（最長 3 日）付きで隔離する（隔離の追加には Reviewed-by: が要る）。" >/dev/null
fi
echo "flaky を記録した"
