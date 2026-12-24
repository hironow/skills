import Glossary.Claim

/-!
# 用語集 C: TBD のコミット列

`trunk-based-development` スキルが変更を main に入れるまでの言葉。順番、承認、待つ理由、凍結を扱う。
-/

namespace Glossary.Tbd

inductive Term where
  | trunk | change | changeNumber | line | checkResult | stale | approval | hold | waitReason | landing
  | freeze | urgent | designation
  deriving DecidableEq, Repr

inductive Ctx where
  | queue | incident
  deriving DecidableEq, Repr

open Term

/-- スキルの CLI のファイルにある、文字列 `text`。 -/
def tbd (path text : String) : String := s!"trunk-based-development/assets/tbd/{path}#{text}"

def terms : List (Entry Term Ctx) := [
  { id := trunk, label := "trunk", context := .queue, role := some .resource,
    gloss := "変更を入れる先のブランチ (main)。同時に 1 つの変更しか進められない。",
    anchors := [tbd "templates/tbd/config.yaml" "trunk: main"] },
  { id := change, label := "変更", context := .queue,
    gloss := "tbd land で出す、ひと続きのコミット。先頭の SHA で表す。",
    defDeps := [trunk], anchors := [tbd "cmd_land.go" "func runLand("] },
  { id := changeNumber, label := "変更番号", context := .queue,
    gloss := "変更が最初に列へ入った順の番号。出し直して SHA が変わっても、番号は変わらない。",
    defDeps := [change] },
  { id := line, label := "列", context := .queue,
    gloss := "検査中か反映待ちの変更の並び。承認待ち、不合格、結果なしの変更は入らない。",
    defDeps := [change], assoc := [changeNumber], anchors := [tbd "templates/tbd/config.yaml" "queue_prefix: queue/"] },
  { id := checkResult, label := "検査の結果", context := .queue, role := some .externalConfirmation,
    gloss := "1 つの SHA を、その時の trunk に対して検査した合否。遅れて届くことがある。",
    defDeps := [change, trunk], anchors := [tbd "core/queue.go" "func EvalExternalCheck("] },
  { id := stale, label := "追い越し", context := .queue,
    gloss := "検査の後に trunk が進み、その結果では反映できなくなること。rebase して別の SHA で出し直す。",
    defDeps := [checkResult, trunk], anchors := [tbd "core/queue.go" "LandPushOvertaken"] },
  { id := approval, label := "承認", context := .queue,
    gloss := "権限を持つ人が、1 つの SHA を trunk に入れてよいと issue に書くこと。別の SHA には使えない。",
    defDeps := [change], anchors := [tbd "core/policy.go" "func IsApprovalCandidate("] },
  { id := hold, label := "列の押さえ", context := .queue, role := some .hold,
    gloss := "承認を取り直す変更のために、後の変更の反映を止めて待つこと。期限がある。",
    defDeps := [line, approval, stale] },
  { id := waitReason, label := "待つ理由", context := .queue,
    gloss := "tbd-verify が合格でも不合格でもなく終わる時に記録する、足りないもの。検査の結果か、承認。",
    defDeps := [checkResult, approval], anchors := [tbd "core/queue.go" "func IsAwaitingOnly("] },
  { id := landing, label := "反映", context := .queue, role := some .entitlement,
    gloss := "検査の結果と承認がそろった SHA へ、trunk を fast-forward すること。",
    defDeps := [checkResult, approval, trunk], anchors := [tbd "cmd_queue_land.go" "func runQueueLand("] },
  { id := freeze, label := "凍結", context := .incident, role := some .stop,
    gloss := "障害の間、指定した SHA のほかは反映しないこと。",
    defDeps := [landing], assoc := [designation] },
  { id := urgent, label := "特急", context := .incident, role := some .fallbackChannel,
    gloss := "障害を直すため、凍結中に列の順番によらず反映する変更。検査と承認は省かない。",
    defDeps := [freeze, line] },
  { id := designation, label := "指定", context := .incident,
    gloss := "権限を持つ人が、凍結中に反映してよい SHA を 1 つ名指しすること。その凍結が終われば効かなくなる。",
    defDeps := [freeze, urgent] }
]

theorem terms_wellFormed : WellFormed terms := check_sound _ (by decide)

def order (main invariant : String) : QuintRef := { file := "Spec/tbd_order.qnt", main, invariant }
def wait (main invariant : String) : QuintRef := { file := "Spec/tbd_wait.qnt", main, invariant }
def frozen (main invariant : String) : QuintRef := { file := "Spec/tbd_freeze.qnt", main, invariant }

def claims : List (Claim Term) := [
  -- 順番と承認
  { about := [change, line, landing],
    statement := "今の tbd land では、承認が要らない変更は、列に入った順に反映される",
    verdict := .counterexample, evidence := .violated (order "today" "firstInFirstOut") },
  { about := [change, stale],
    statement := "今の tbd land では、合格する変更は、何度追い越されても諦められない",
    verdict := .counterexample, evidence := .violated (order "today" "nobodyGivesUp") },
  { about := [changeNumber, line, landing],
    statement := "先に入った変更が列にいる間は後の変更を反映しないなら、承認が要らない変更は、列に入った順に反映される",
    verdict := .proved, evidence := .holds (order "holding" "firstInFirstOut") },
  { about := [approval, stale, line],
    statement := "列を押さえずに承認を待っても、追い越されて無駄になる承認は 3 件までである",
    verdict := .counterexample, evidence := .violated (order "ordered" "wasteIsBounded") },
  { about := [approval, hold, stale],
    statement := "承認を取り直す時に列を押さえ、期限切れで放すのを 2 回までにすれば、承認が要る変更が 2 件あっても、無駄になる承認はどちらも 3 件までである",
    verdict := .counterexample, evidence := .violated (order "holding_two" "atMostThreeWasted") },
  { about := [approval, hold, stale],
    statement := "承認を取り直す時に列を押さえ、期限切れで放すのを 2 回までにすれば、無駄になる承認は、3 件に、先に入った承認が要る変更の数を足した数までである",
    verdict := .proved, evidence := .holds (order "holding_two" "wasteIsBounded") },
  { about := [approval, hold, landing],
    statement := "列を押さえていれば、反映の順番を見なくても、無駄になる承認の上限は同じである",
    verdict := .counterexample, evidence := .violated (order "unordered_landing" "wasteIsBounded") },
  { about := [line, checkResult, approval, hold],
    statement := "後の変更の検査を先に始めても、反映の順番を守れば、無駄になる承認の上限は同じである",
    verdict := .proved, evidence := .holds (order "eager_checks" "wasteIsBounded") },
  { about := [approval, stale, hold],
    statement := "承認が要る変更が追い越され続ける時、何を緩めるか。列を押さえるか、同じ差分なら承認を引き継ぐか",
    verdict := .undecided, evidence := .question [order "ordered" "wasteIsBounded"] },
  -- 待つ理由
  { about := [waitReason, checkResult, approval],
    statement := "足りないものを両方とも記録しても、結果と承認が届けば、run は必ずやり直される",
    verdict := .counterexample, evidence := .violated (wait "both_reasons" "neverStuck") },
  { about := [waitReason, checkResult, approval],
    statement := "run が終わった時に読み直さなくても、結果と承認が届けば、run は必ずやり直される",
    verdict := .counterexample, evidence := .violated (wait "no_reread" "neverStuck") },
  { about := [waitReason, checkResult, approval],
    statement := "待つ理由を 1 つだけ記録し、run が終わった時にも読み直すなら、結果と承認が届いた run は待ったままにならない",
    verdict := .proved, evidence := .holds (wait "one_reason" "neverStuck") },
  -- 凍結と特急
  { about := [freeze, designation, landing],
    statement := "land の job が凍結を読んでから trunk を進めるなら、凍結中に入るのは指定した SHA だけである",
    verdict := .counterexample, evidence := .violated (frozen "read_then_push" "onlyDesignatedLands") },
  { about := [freeze, designation, urgent, stale],
    statement := "指定を SHA でなく変更に付けても、凍結中に入るのは指定した SHA だけである",
    verdict := .counterexample, evidence := .violated (frozen "bound_to_change" "onlyDesignatedLands") },
  { about := [freeze, designation, urgent],
    statement := "前の凍結での指定が次の凍結に残っても、凍結中に入るのは、その凍結で指定した SHA だけである",
    verdict := .counterexample, evidence := .violated (frozen "designation_outlives_freeze" "onlyDesignatedLands") },
  { about := [freeze, designation, urgent, landing],
    statement := "凍結の宣言が land の job の途中に入らず、指定が SHA とその時の凍結に付くなら、特急が 2 件あっても、凍結中に入るのは指定した SHA だけである",
    verdict := .proved, evidence := .holds (frozen "serialized" "onlyDesignatedLands") },
  { about := [freeze, landing],
    statement := "凍結の宣言と反映を、どの仕組みで 1 つずつにするか",
    verdict := .undecided, evidence := .question [frozen "read_then_push" "onlyDesignatedLands"] },
  { about := [freeze, urgent, designation],
    statement := "凍結の宣言、特急の指定、再開は誰ができるか。特急が 2 件ある時、どちらを先にするかを誰が決めるか",
    verdict := .undecided,
    evidence := .questionOutsideModel "権限と優先順位は運用で決めることで、モデルはどちらの順でも動く。" }
]

def book : Book Term Ctx := { title := "TBD のコミット列", terms, claims, stopScene := .modelled }

theorem book_check : book.check = true := by decide

end Glossary.Tbd
