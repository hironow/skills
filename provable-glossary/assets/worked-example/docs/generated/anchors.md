<!-- 生成物。`just generate` が `Glossary/*.lean` から作る。手で編集しない。 -->

# 実装との対応

各用語が実装のどこに当たるか。対応が切れると `just check` が落ちる。

## 注文

実装との対応を持つ用語はない。

## 映画館のチケット販売

実装との対応を持つ用語はない。

## TBD のコミット列

| 用語 | ID | ファイル | そこにあるべき文字列 |
|---|---|---|---|
| trunk | `trunk` | `trunk-based-development/assets/tbd/templates/tbd/config.yaml` | `trunk: main` |
| 変更 | `change` | `trunk-based-development/assets/tbd/cmd_land.go` | `func runLand(` |
| 変更番号 | `changeNumber` | `trunk-based-development/assets/tbd/core/line.go` | `func SubmissionName(` |
| 列 | `line` | `trunk-based-development/assets/tbd/core/line.go` | `type Line struct` |
| 検査の結果 | `checkResult` | `trunk-based-development/assets/tbd/core/queue.go` | `func EvalExternalCheck(` |
| 追い越し | `stale` | `trunk-based-development/assets/tbd/core/train.go` | `case c.Base != below.SHA:` |
| 承認できる人 | `approver` | `trunk-based-development/assets/tbd/core/policy.go` | `func CanApprovePermission(` |
| 承認 | `approval` | `trunk-based-development/assets/tbd/core/approval.go` | `func Approvals(` |
| 署名済みコミット必須 | `signedCommits` | `trunk-based-development/assets/tbd/core/config.go` | `RequireSignedCommits bool` |
| 待つ理由 | `waitReason` | `trunk-based-development/assets/tbd/core/queue.go` | `func ReasonToWait(` |
| 反映 | `landing` | `trunk-based-development/assets/tbd/cmd_queue_land.go` | `func runQueueLand(` |
| 取り下げ | `withdrawal` | `trunk-based-development/assets/tbd/core/train.go` | `func (l Line) Withdraw(` |
| merge train | `mergeTrain` | `trunk-based-development/assets/tbd/core/train.go` | `func (l Line) Train(` |
| 積み直し | `restack` | `trunk-based-development/assets/tbd/core/restack.go` | `func (l Line) Restack(` |
| 差し戻し | `returnToAuthor` | `trunk-based-development/assets/tbd/core/restack.go` | `func (l Line) Return(` |
| sticky approval | `stickyApproval` | `trunk-based-development/assets/tbd/core/sticky_approval.go` | `func WhyApprovalDoesNotStick(` |
| 赤 | `trunkRed` | `trunk-based-development/assets/tbd/cmd_red_gate.go` | `func runRedGateWithConfig(` |
| 凍結 | `freeze` | `trunk-based-development/assets/tbd/core/line_freeze.go` | `type Freeze struct {` |
| 特急 | `urgent` | `trunk-based-development/assets/tbd/cmd_land.go` | `urgent := fs.Bool(` |
| 指定 | `designation` | `trunk-based-development/assets/tbd/core/line_freeze.go` | `VerbDesignate` |

## TBD の版

| 用語 | ID | ファイル | そこにあるべき文字列 |
|---|---|---|---|
| リリース | `release` | `trunk-based-development/assets/tbd/core/lock.go` | `type Release struct {` |
| 外から取る物 | `external` | `trunk-based-development/assets/tbd/core/external.go` | `type External struct {` |
| lock | `lock` | `trunk-based-development/assets/tbd/core/lock.go` | `type Lock struct {` |
| 入口の script | `shim` | `trunk-based-development/assets/tbd/templates/shim/tbd` | `missing $lock` |
| 雛形 | `template` | `trunk-based-development/assets/tbd/templates.go` | `var managedTemplates` |
| リポジトリ自身の変更 | `ownChange` | `trunk-based-development/assets/tbd/core/upgrade_plan.go` | `case sameFile(ours, base):` |
| drift | `drift` | `trunk-based-development/assets/tbd/core/drift.go` | `func EvalDrift(` |
| 競合 | `conflict` | `trunk-based-development/assets/tbd/core/upgrade_plan.go` | `func UpgradeConflicts(` |
| 版上げ | `upgrade` | `trunk-based-development/assets/tbd/core/upgrade_plan.go` | `func PlanUpgrade(` |

