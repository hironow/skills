import Glossary.Claim

/-!
# 用語集 C: TBD のコミット列

`trunk-based-development` スキルが変更を main に入れるまでの言葉。順番、承認、待つ理由、凍結、取り下げ、赤を扱う。
-/

namespace Glossary.Tbd

inductive Term where
  | trunk | change | changeNumber | line | checkResult | stale | approval | waitReason | landing
  | freeze | urgent | designation | approver | withdrawal | trunkRed | mergeTrain | stickyApproval
  | restack | returnToAuthor | signedCommits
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
    gloss := "変更が最初に列へ入った順の番号。積み直して SHA が変わっても、番号は変わらない。出した人が中身を直して出し直すと、新しい番号になる。",
    defDeps := [change], anchors := [tbd "core/line.go" "func SubmissionName("] },
  { id := line, label := "列", context := .queue,
    gloss := "順番待ち、検査中、反映待ちの変更の並び。承認待ちと結果なしの変更は、残っていても、ほかの変更を待たせない。",
    defDeps := [change], assoc := [changeNumber], anchors := [tbd "core/line.go" "type Line struct"] },
  { id := checkResult, label := "検査の結果", context := .queue, role := some .externalConfirmation,
    gloss := "1 つの SHA を、その時の trunk に対して検査した合否。遅れて届くことがある。",
    defDeps := [change, trunk], anchors := [tbd "core/queue.go" "func EvalExternalCheck("] },
  { id := stale, label := "追い越し", context := .queue,
    gloss := "検査の後に trunk が進み、その結果では反映できなくなること。",
    defDeps := [checkResult, trunk], assoc := [restack], anchors := [tbd "core/train.go" "case c.Base != below.SHA:"] },
  { id := approver, label := "承認できる人", context := .queue,
    gloss := "GitHub の役割 (role_name) が admin か maintain の人。承認のほか、凍結と指定もできる。GitHub App を通したコメントは、本人のアカウントでも、その人が書いたと数えない。",
    anchors := [tbd "core/policy.go" "func CanApprovePermission("] },
  { id := approval, label := "承認", context := .queue,
    gloss := "承認できる人が、trunk に入れてよい SHA を 40 桁で issue に書くこと。書いた時から 24 時間使える。先頭だけの SHA と、書き直したコメントは使えない。",
    defDeps := [change, approver], anchors := [tbd "core/approval.go" "func Approvals("] },
  { id := signedCommits, label := "署名済みコミット必須", context := .queue,
    gloss := "人が作ったコミットは、署名が無ければ trunk に入れない設定。job は人の署名を付けられないので、変更を積み直さずに差し戻す。見るのは署名の有無だけで、誰の署名かは見ない。言葉は GitHub の規則に合わせた。",
    defDeps := [trunk], assoc := [restack, returnToAuthor], anchors := [tbd "core/config.go" "RequireSignedCommits bool"] },
  { id := waitReason, label := "待つ理由", context := .queue,
    gloss := "tbd-verify が合格でも不合格でもなく終わる時に記録する、足りないもの。検査の結果か、承認。",
    defDeps := [checkResult, approval], anchors := [tbd "core/queue.go" "func ReasonToWait("] },
  { id := landing, label := "反映", context := .queue, role := some .entitlement,
    gloss := "検査の結果と承認がそろった SHA へ、trunk を fast-forward すること。",
    defDeps := [checkResult, approval, trunk], anchors := [tbd "cmd_queue_land.go" "func runQueueLand("] },
  { id := withdrawal, label := "取り下げ", context := .queue,
    gloss := "反映の前に変更をやめること。tbd withdraw で列に印を付けるか、queue の枝を消す。印を付けた端末か、次に動く job が、列から外す。",
    defDeps := [change, landing, line], anchors := [tbd "core/train.go" "func (l Line) Withdraw("] },
  { id := mergeTrain, label := "merge train", context := .queue,
    gloss := "先に入った変更の上に積んで、同時に検査する変更の並び。下の変更が抜けたら、上の変更は積み直して検査し直す。言葉は GitLab に合わせた。",
    defDeps := [change, line, checkResult], assoc := [stale, restack], anchors := [tbd "core/train.go" "func (l Line) Train("] },
  { id := restack, label := "積み直し", context := .queue,
    gloss := "trunk か、下に積んだ変更が変わった時に、job が変更のコミットを新しい下の上に作り直すこと。SHA が変わり、検査はやり直しになる。言葉は Graphite の restack に合わせた。",
    defDeps := [mergeTrain, trunk], anchors := [tbd "core/restack.go" "func (l Line) Restack("] },
  { id := returnToAuthor, label := "差し戻し", context := .queue,
    gloss := "衝突などで積み直せない変更を列から外し、理由を付けて、出した人に返すこと。入れるなら、出した人がもう一度出す。番号と理由の記録は、出し直すか、取り下げるか、30 日たつまで、列に残る。",
    defDeps := [restack, line], assoc := [withdrawal], anchors := [tbd "core/restack.go" "func (l Line) Return("] },
  { id := stickyApproval, label := "sticky approval", context := .queue,
    gloss := "rebase で SHA が変わっても、中身が同じコミットになら使える承認。言葉は Gerrit に合わせた。",
    defDeps := [approval, stale], anchors := [tbd "core/sticky_approval.go" "func WhyApprovalDoesNotStick("] },
  { id := trunkRed, label := "赤", context := .incident, role := some .stop,
    gloss := "trunk-red の issue が開いている間、直しのほかは検査に合格させないこと。直しは、revert か、その issue を参照するコミットだけの変更。",
    defDeps := [trunk, change], assoc := [checkResult], anchors := [tbd "cmd_red_gate.go" "func runRedGateWithConfig("] },
  { id := freeze, label := "凍結", context := .incident, role := some .stop,
    gloss := "障害の間、指定した SHA のほかは反映しないこと。承認できる人が宣言し、列に書いた時に始まり、終わる。",
    defDeps := [landing, line, approver], assoc := [designation], anchors := [tbd "core/line_freeze.go" "type Freeze struct {"] },
  { id := urgent, label := "特急", context := .incident, role := some .fallbackChannel,
    gloss := "障害を直すため、凍結中に列の順番によらず反映する変更。検査と承認は省かない。",
    defDeps := [freeze, line], anchors := [tbd "cmd_land.go" "urgent := fs.Bool("] },
  { id := designation, label := "指定", context := .incident,
    gloss := "承認できる人が、凍結中に反映してよい SHA を 1 つ、40 桁で名指しすること。先頭だけの SHA は使えない。その凍結が終われば効かなくなる。",
    defDeps := [freeze, urgent, approver], anchors := [tbd "core/line_freeze.go" "VerbDesignate"] }
]

theorem terms_wellFormed : WellFormed terms := check_sound _ (by decide)

/-- GitHub がリポジトリの人に付ける役割 (`role_name`)。 -/
inductive RepositoryRole where
  | read | triage | write | maintain | admin
  deriving DecidableEq, Repr

/-- 同じ問い合わせで GitHub が返す、古い形の権限 (`permission`)。 -/
inductive Permission where
  | read | write | admin
  deriving DecidableEq, Repr

def RepositoryRole.permission : RepositoryRole → Permission
  | .read | .triage => .read
  | .write | .maintain => .write
  | .admin => .admin

def RepositoryRole.isApprover (r : RepositoryRole) : Bool := r = .maintain || r = .admin

/-- write と maintain は同じ権限に見えるので、権限からどう判定しても、片方を間違える。 -/
theorem permission_hides_the_approver :
    ¬ ∃ judge : Permission → Bool, ∀ r : RepositoryRole, judge r.permission = r.isApprover := by
  intro ⟨_, h⟩
  exact absurd ((h .write).symm.trans (h .maintain)) (by decide)

/-- GitHub が返す、コメントを書いたアカウントの種類 (user.type)。 -/
inductive AccountType where
  | user | bot
  deriving DecidableEq, Repr

/-- コメントを書く者。クラウドの agent は、始めた人のアカウントで、GitHub App を通して書く。 -/
inductive Writer where
  | person | cloudAgent | workflow
  deriving DecidableEq, Repr

def Writer.account : Writer → AccountType
  | .person | .cloudAgent => .user
  | .workflow => .bot

/-- 人とクラウドの agent は同じアカウントに見えるので、アカウントからどう判定しても、片方を間違える。 -/
theorem account_hides_the_agent :
    ¬ ∃ judge : AccountType → Bool, ∀ w : Writer, judge w.account = decide (w = .person) := by
  intro ⟨_, h⟩
  exact absurd ((h .person).symm.trans (h .cloudAgent)) (by decide)

def order (main invariant : String) : QuintRef := { file := "Spec/tbd_order.qnt", main, invariant }
def wait (main invariant : String) : QuintRef := { file := "Spec/tbd_wait.qnt", main, invariant }
def frozen (main invariant : String) : QuintRef := { file := "Spec/tbd_freeze.qnt", main, invariant }
def withdrawn (main invariant : String) : QuintRef := { file := "Spec/tbd_withdraw.qnt", main, invariant }
def mergeTrainSpec (main invariant : String) : QuintRef := { file := "Spec/tbd_merge_train.qnt", main, invariant }
def sticky (main invariant : String) : QuintRef := { file := "Spec/tbd_sticky_approval.qnt", main, invariant }
def lineMove (main invariant : String) : QuintRef := { file := "Spec/tbd_line_move.qnt", main, invariant }
def red (main invariant : String) : QuintRef := { file := "Spec/tbd_red.qnt", main, invariant }

def claims : List (Claim Term) := [
  -- 順番と承認
  { about := [change, line, landing],
    statement := "列の順番を見ずに反映しても、承認が要らない変更は、列に入った順に反映される",
    verdict := .counterexample, evidence := .violated (order "today" "firstInFirstOut") },
  { about := [change, stale],
    statement := "出し直しを 3 回で打ち切っても、合格する変更は、何度追い越されても諦められない",
    verdict := .counterexample, evidence := .violated (order "today" "nobodyGivesUp") },
  { about := [changeNumber, line, landing],
    statement := "先に入った変更が列にいる間は後の変更を反映しないなら、承認が要らない変更は、列に入った順に反映される",
    verdict := .proved, evidence := .holds (order "ordered" "firstInFirstOut") },
  { about := [approval, stale, line],
    statement := "出し直すたびに SHA ごとの承認を取り直しても、追い越されて無駄になる承認は 3 件までである",
    verdict := .counterexample, evidence := .violated (order "ordered" "atMostThreeWasted") },
  { about := [approver, approval],
    statement := "GitHub が古い形で返す権限 (permission) だけを読んでも、承認できる人を見分けられる",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.Tbd.permission_hides_the_approver"
      (∃ judge : Permission → Bool, ∀ r : RepositoryRole, judge r.permission = r.isApprover)
      permission_hides_the_approver },
  { about := [approver, approval, designation],
    statement := "コメントを書いたアカウントだけを読んでも、人が書いた承認や指定を、クラウドの agent が書いた物と見分けられる",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.Tbd.account_hides_the_agent"
      (∃ judge : AccountType → Bool, ∀ w : Writer, judge w.account = decide (w = .person))
      account_hides_the_agent },
  -- 取り下げ
  { about := [withdrawal, landing],
    statement := "承認で run をやり直す時にだけ queue の枝を確かめても、取り下げた変更は反映されない",
    verdict := .counterexample, evidence := .violated (withdrawn "asked_on_restart" "withdrawnNeverLands") },
  { about := [withdrawal, landing],
    statement := "land の job が queue の枝を見てから trunk を進めるなら、取り下げた変更は反映されない",
    verdict := .counterexample, evidence := .violated (withdrawn "look_then_push" "withdrawnNeverLands") },
  { about := [withdrawal, landing],
    statement := "trunk を進める push で queue の枝も一緒に消し、枝が無ければ両方とも断られるなら、人が run をやり直しても、取り下げた変更は反映されない",
    verdict := .proved, evidence := .holds (withdrawn "with_entry" "withdrawnNeverLands") },
  -- merge train

  { about := [mergeTrain, withdrawal, landing],
    statement := "上の変更の検査が通った時に、下の変更もまとめて反映しても、取り下げた変更は反映されない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "land_together" "withdrawnNeverLands") },

  { about := [mergeTrain, checkResult],
    statement := "検査に落ちた変更を、下の変更の結果を待たずに不合格にしても、不合格になるのは、それ自身に問題がある変更だけである",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "fail_at_once" "onlyBadIsRejected") },

  { about := [mergeTrain, landing],
    statement := "検査を終えた run が、列の先頭を 1 つ反映して終わっても、検査に通った変更が列に取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "one_each" "nobodyIsLeft") },

  { about := [mergeTrain, withdrawal],
    statement := "取り下げた変更を列に残したままにしても、上に積んだ変更が列に取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "withdrawn_stays" "nobodyIsLeft") },

  { about := [mergeTrain, freeze],
    statement := "凍結を解いた job が列を見なくても、検査に通った変更が列に取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "unfreeze_only" "nobodyIsLeft") },

  { about := [mergeTrain, freeze, designation, withdrawal],
    statement := "凍結中に、ほかの変更の上に積んだコミットを指定してそのまま反映しても、取り下げた変更は反映されない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "designated_on_top" "withdrawnNeverLands") },

  { about := [mergeTrain, restack],
    statement := "積み直しを、変更を出した端末に任せても、端末がもう待っていない変更が取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "terminals_restack" "nobodyIsLeft") },

  { about := [restack, checkResult],
    statement := "積み直した job だけが検査を起動しても、runner が落ちた時に、検査の無い変更が取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "pusher_starts" "nobodyIsLeft") },

  { about := [mergeTrain, freeze, urgent],
    statement := "凍結中に、反映を待つ変更の上に積まれた特急をそのままにしても、特急が取り残されることはない",
    verdict := .counterexample, evidence := .violated (mergeTrainSpec "urgent_stays" "nobodyIsLeft") },

  { about := [mergeTrain, landing, withdrawal, freeze, restack],
    statement := "検査の終わり、凍結の解除、指定、取り下げで動く job が、列の先頭から順に 1 つずつ、できるだけ反映し、落ちた変更は先頭に来てから不合格にし、取り下げた変更は外し、下が変わった変更は積み直し、凍結中の特急と、一度でも指定された変更は trunk の真上に移し、検査の無い変更の検査はどの job も起動するなら、反映されるのは検査に合格して取り下げていない変更だけで、取り残される変更は無い",
    verdict := .proved, evidence := .holds (mergeTrainSpec "merge_train" "mergeTrainHolds") },

  { about := [mergeTrain, landing],
    statement := "runner が落ちても、落ちた run の終わりに動く job が、結果なしと書いて残りを片付け、人の操作で動いた job が落ちた時は人がやり直すなら、同じことが成り立つ",
    verdict := .proved, evidence := .holds (mergeTrainSpec "runner_dies" "mergeTrainHolds") },

  { about := [mergeTrain, restack, returnToAuthor, stale],
    statement := "同じ規則なら、凍結が無い時、trunk が赤い時、GitHub が job の push を断った時、署名済みコミット必須の時を除けば、差し戻すのは衝突した変更だけで、1 つの変更を積み直す回数は、不合格、取り下げ、差し戻しで列から外れたか、結果なしで人を待ったほかの変更の数と、列を通らずに trunk が進んだ回数を足した数までである。自分が結果なしで人を待った変更は、もう 1 回増える",
    verdict := .proved, evidence := .holds (mergeTrainSpec "conflicts" "mergeTrainHolds") },

  -- sticky approval

  { about := [stickyApproval],
    statement := "コミットの題名だけを見て承認を引き継いでも、反映されるのは、承認した人が見た中身だけである",
    verdict := .counterexample, evidence := .violated (sticky "title_only" "onlyApprovedContentLands") },

  { about := [stickyApproval, landing],
    statement := "承認されたコミットの親から後に同じ中身が入ったかを見なくても、1 つの承認で反映されるのは 1 回だけである",
    verdict := .counterexample, evidence := .violated (sticky "used_again" "oneLandingPerApproval") },

  { about := [stickyApproval, mergeTrain],
    statement := "承認されたコミットの下にあったコミットを確かめなくても、それが抜けたまま反映されることはない",
    verdict := .counterexample, evidence := .violated (sticky "without_below" "approvedAsSeen") },

  { about := [stickyApproval],
    statement := "期限を決めなくても、古い承認で反映されることはない",
    verdict := .counterexample, evidence := .violated (sticky "no_limit" "approvalIsRecent") },

  { about := [stickyApproval, landing, mergeTrain],
    statement := "中身が同じで、承認されたコミットの親から後に同じ中身が入っておらず、下にあったコミットがすべて入り直し、承認から 24 時間以内の時にだけ引き継ぐなら、1 つの承認で反映されるのは、承認した人が見た中身のコミット 1 つだけである",
    verdict := .proved, evidence := .holds (sticky "sticky" "stickyApprovalHolds") },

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
  -- 赤
  { about := [trunkRed, checkResult],
    statement := "赤の印が読めない時に、赤でないとみなして検査を進めても、赤の間に合格するのは直しだけである",
    verdict := .counterexample, evidence := .violated (red "unread_is_green" "onlyFixesPassInRed") },
  { about := [trunkRed, checkResult],
    statement := "赤の印が読めない時は結果なしで終えるなら、赤の間に合格するのは直しだけである",
    verdict := .proved, evidence := .holds (red "unread_is_no_result" "onlyFixesPassInRed") },
  { about := [trunkRed, landing],
    statement := "赤の印を検査の時にだけ読んでも、赤の間に反映されるのは直しだけである",
    verdict := .counterexample, evidence := .violated (red "unread_is_no_result" "onlyFixesLandInRed") },
  -- 列の引っ越し
  { about := [line, withdrawal, landing],
    statement := "新しい版の列が、前の版が出した変更も引き継いでも、反映された変更を取り下げとみなすことはない",
    verdict := .counterexample, evidence := .violated (lineMove "take_over" "landedIsNotWithdrawn") },
  { about := [line, trunk],
    statement := "新しい版が最初に列へ書く時に前の版の列を閉じても、trunk にある版の job は、いつも自分の列に書ける",
    verdict := .counterexample, evidence := .violated (lineMove "retire_first" "trunkCanUseItsLine") },
  { about := [line, withdrawal, landing],
    statement := "新しい版の列が番号と凍結だけを引き継ぐなら、反映された変更を取り下げとみなすことはない",
    verdict := .proved, evidence := .holds (lineMove "both_lines" "landedIsNotWithdrawn") },
  { about := [line, trunk],
    statement := "trunk が新しい版になってから前の版の列を閉じるなら、trunk にある版の job は、いつも自分の列に書ける",
    verdict := .proved, evidence := .holds (lineMove "both_lines" "trunkCanUseItsLine") },
  { about := [line, freeze, trunk],
    statement := "新しい版が、最初に列へ書く時に凍結を写すだけでも、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う",
    verdict := .counterexample, evidence := .violated (lineMove "copy_once" "newestCommandCounts") },
  { about := [line, freeze, trunk],
    statement := "新しい版が両方の列を読み、新しい命令を知っているほうの凍結に従うなら、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う",
    verdict := .proved, evidence := .holds (lineMove "both_lines" "newestCommandCounts") },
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
  { about := [freeze, designation, landing],
    statement := "凍結の状態が読めない時に、凍結していないとみなして進んでも、凍結中に入るのは指定した SHA だけである",
    verdict := .counterexample, evidence := .violated (frozen "unread_is_not_frozen" "onlyDesignatedLands") },
  { about := [freeze, designation, urgent, landing],
    statement := "land の job が読んだ後に列が書かれたら反映が断られて読み直し、読めない時は反映せず、指定が SHA とその時の凍結に付くなら、特急が 2 件あっても、凍結中に入るのは指定した SHA だけである",
    verdict := .proved, evidence := .holds (frozen "serialized" "onlyDesignatedLands") }
]

def book : Book Term Ctx := { title := "TBD のコミット列", terms, claims, stopScene := .modelled }

theorem book_check : book.check = true := by decide

end Glossary.Tbd
