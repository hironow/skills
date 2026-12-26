import Glossary.Tbd

/-!
# 用語集 D: TBD の版

リポジトリが使う `tbd` を、別のリリースに替えるまでの言葉。
-/

namespace Glossary.TbdRelease

inductive Term where
  | release | external | lock | shim | template | ownChange | drift | conflict | upgrade
  deriving DecidableEq, Repr

inductive Ctx where
  | version
  deriving DecidableEq, Repr

open Term
open Glossary.Tbd (tbd)

def plan : String → String := tbd "core/upgrade_plan.go"

def terms : List (Entry Term Ctx) := [
  { id := release, label := "リリース", context := .version,
    gloss := "tbd の 1 つの版。OS と CPU ごとの tbd と、それを固定する lock からなる。",
    anchors := [tbd "core/lock.go" "type Release struct {"] },
  { id := external, label := "外から取る物", context := .version,
    gloss := "リポジトリで tbd が動くのに要るが、リリースには入っていない物。gh と actions/checkout。",
    defDeps := [release], anchors := [tbd "core/external.go" "type External struct {"] },
  { id := lock, label := "lock", context := .version,
    gloss := "リポジトリが使うリリースとその tbd の sha256、外から取る物の版とハッシュを書いたファイル (.tbd/tbd.lock)。リリースが作り、人は直さない。",
    defDeps := [release, external], anchors := [tbd "core/lock.go" "type Lock struct {"] },
  { id := shim, label := "入口の script", context := .version,
    gloss := "同じ .tbd/ にある lock が示す tbd を取り、sha256 が合う時だけ動かす script (.tbd/bin/tbd)。",
    defDeps := [lock], anchors := [tbd "templates/shim/tbd" "missing $lock"] },
  { id := template, label := "雛形", context := .version,
    gloss := "リリースがリポジトリに置くファイルの元。tbd の中にある。",
    defDeps := [release], assoc := [shim], anchors := [tbd "templates.go" "var managedTemplates"] },
  { id := ownChange, label := "リポジトリ自身の変更", context := .version,
    gloss := "リポジトリのファイルが、使っているリリースの雛形と違うこと。",
    defDeps := [template], anchors := [plan "case sameFile(ours, base):"] },
  { id := drift, label := "drift", context := .version,
    gloss := "リポジトリの部品が、lock が示すリリースと合わないこと。リポジトリに合わせて直してよい部品の違いは、数えるだけで不合格にしない。",
    defDeps := [lock, template], assoc := [ownChange], anchors := [tbd "core/drift.go" "func EvalDrift("] },
  { id := conflict, label := "競合", context := .version,
    gloss := "リポジトリ自身の変更と新しい雛形を、道具だけでは合わせられないこと。人が決める。",
    defDeps := [template, ownChange], anchors := [plan "func UpgradeConflicts("] },
  { id := upgrade, label := "版上げ", context := .version,
    gloss := "雛形と lock を、1 つの変更で別のリリースのものに替えること。リポジトリ自身の変更は残す。",
    defDeps := [release, lock, template, ownChange], assoc := [conflict, drift], anchors := [plan "func PlanUpgrade("] }
]

theorem terms_wellFormed : WellFormed terms := check_sound _ (by decide)

/-- ファイルの中身。ファイルが無ければ `none`。 -/
abbrev File := Option String

inductive Action where
  | keep | write | delete | merge | conflict
  deriving DecidableEq, Repr

/-- 使っているリリースの雛形 `base`、リポジトリのファイル `ours`、新しいリリースの雛形 `theirs` から、扱いを決める。 -/
def decideAction {α} [DecidableEq α] (base ours theirs : Option α) : Action :=
  if base = theirs ∨ ours = theirs then .keep
  else if ours = base then (if theirs = none then .delete else .write)
  else if base = none ∨ ours = none ∨ theirs = none then .conflict
  else .merge

/-- 版上げの後のファイル。両方の変更を合わせる時と、人が決める時は `none`。 -/
def after {α} (a : Action) (ours theirs : Option α) : Option (Option α) :=
  match a with
  | .keep => some ours
  | .write | .delete => some theirs
  | .merge | .conflict => none

/-- リポジトリのファイルと新しい雛形だけを見て、自身の変更が無いと言い当てる方法。 -/
def TellsOwnChange (judge : File → File → Bool) : Prop :=
  ∀ base ours theirs : File, judge ours theirs = decide (ours = base)

/-- 同じファイルが、古い雛形のままのことも、リポジトリが直したものであることもある。 -/
theorem own_change_needs_the_old_template : ¬ ∃ judge, TellsOwnChange judge := by
  intro ⟨_, h⟩
  exact absurd ((h none none none).symm.trans (h (some "") none none)) (by decide)

def KeepsOwnChange : Prop :=
  ∀ base ours theirs : File,
    (ours = base → after (decideAction base ours theirs) ours theirs = some theirs) ∧
    (ours ≠ base →
      after (decideAction base ours theirs) ours theirs = some ours ∨
      after (decideAction base ours theirs) ours theirs = none)

theorem keeps_own_change : KeepsOwnChange := by
  intro base ours theirs
  constructor
  · intro same
    subst same
    by_cases gone : theirs = none <;> by_cases old : ours = theirs <;> simp_all [decideAction, after]
  · intro changed
    unfold decideAction
    split
    · simp [after]
    · split <;> simp [after]

/-- lock の項目。`added` は、後のリリースで増えたもの。 -/
inductive Key where
  | version | releaseRepo | tagPrefix | linuxAMD64 | linuxARM64 | darwinARM64 | windowsAMD64
  | added (n : Nat)
  deriving DecidableEq, Repr

/-- `tbd` を取って確かめるのに要る項目。どのリリースの lock にもある。 -/
def tbdKeys : List Key :=
  [.version, .releaseRepo, .tagPrefix, .linuxAMD64, .linuxARM64, .darwinARM64, .windowsAMD64]

def releaseLock (added : List Nat) : List Key := tbdKeys ++ added.map .added

def readsTbdKeys (lock : List Key) : Bool := tbdKeys.all lock.contains

def refusesOthers (lock : List Key) : Bool := readsTbdKeys lock && lock.all tbdKeys.contains

theorem refusing_others_stops_the_upgrade :
    ¬ ∀ added, refusesOthers (releaseLock added) = true :=
  fun h => absurd (h [0]) (by decide)

def ReadsEveryRelease : Prop :=
  (∀ added, readsTbdKeys (releaseLock added) = true) ∧
  (∀ lock key, key ∈ tbdKeys → key ∉ lock → readsTbdKeys lock = false)

theorem reads_every_release : ReadsEveryRelease := by
  constructor
  · intro added
    simp only [readsTbdKeys, releaseLock, List.all_eq_true, List.contains_iff_mem]
    exact fun key h => List.mem_append_left _ h
  · intro lock key needed missing
    rw [Bool.eq_false_iff]
    intro h
    simp only [readsTbdKeys, List.all_eq_true, List.contains_iff_mem] at h
    exact missing (h key needed)

/-- `actions/checkout` を使う workflow。`pin` はその SHA、`text` はほかの部分。 -/
structure Workflow where
  pin : Nat
  text : String
  deriving DecidableEq, Repr

/-- `actions/checkout` の SHA を、新しい lock の `pin` にそろえる。 -/
def Workflow.align (pin : Nat) (w : Workflow) : Workflow := { w with pin }

/-- リポジトリの workflow だけをそろえて決め、そのままでよいファイルは書かない。 -/
def alignOurs (base ours theirs : Workflow) : Option (Option Workflow) :=
  after (decideAction (some base) (some (ours.align theirs.pin)) (some theirs)) (some ours) (some theirs)

/-- 古い雛形とリポジトリの workflow の両方をそろえて決め、そろえた内容を書く。 -/
def alignBoth (base ours theirs : Workflow) : Option (Option Workflow) :=
  after (decideAction (some (base.align theirs.pin)) (some (ours.align theirs.pin)) (some theirs))
    (some (ours.align theirs.pin)) (some theirs)

theorem unwritten_file_keeps_another_pin :
    ¬ ∀ base ours theirs w, alignOurs base ours theirs = some (some w) → w.pin = theirs.pin :=
  fun h => absurd (h ⟨0, ""⟩ ⟨1, ""⟩ ⟨0, ""⟩ ⟨1, ""⟩ (by decide)) (by decide)

theorem aligning_ours_alone_looks_like_an_own_change :
    ¬ ∀ base theirs, alignOurs base base theirs = some (some theirs) :=
  fun h => absurd (h ⟨0, "a"⟩ ⟨1, "b"⟩) (by decide)

def AligningBothLeavesOnePin : Prop :=
  ∀ base ours theirs : Workflow,
    (∀ w, alignBoth base ours theirs = some (some w) → w.pin = theirs.pin) ∧
    (ours.text = base.text → alignBoth base ours theirs = some (some theirs)) ∧
    (ours.text ≠ base.text →
      alignBoth base ours theirs = some (some (ours.align theirs.pin)) ∨ alignBoth base ours theirs = none)

theorem aligning_both_leaves_one_pin : AligningBothLeavesOnePin := by
  intro base ours theirs
  refine ⟨?_, ?_, ?_⟩
  · intro w
    unfold alignBoth decideAction
    split
    · rintro ⟨⟩; rfl
    · split
      · simp only [reduceCtorEq, ite_false, after, Option.some.injEq]
        rintro rfl; rfl
      · simp [after]
  · intro same
    have aligned : ours.align theirs.pin = base.align theirs.pin := by simp [Workflow.align, same]
    unfold alignBoth decideAction
    rw [aligned]
    split
    · rename_i kept
      have : base.align theirs.pin = theirs := by simpa using kept
      simp [after, this]
    · simp [after]
  · intro changed
    have own : ours.align theirs.pin ≠ base.align theirs.pin := by simp [Workflow.align, changed]
    unfold alignBoth decideAction
    split
    · simp [after]
    · simp [own, after]

/-- ある commit の、lock にある項目と、入口の script が知っている項目。 -/
structure Checkout where
  lock : List Key
  known : List Key

/-- 入口の script は、知らない項目がある lock も、知っている項目が欠けた lock も断る。 -/
def Checkout.starts (c : Checkout) : Bool := c.lock.all c.known.contains && c.known.all c.lock.contains

/-- 版上げを commit に分けた時の、途中の状態。 -/
def lockFirst (old new : List Key) : Checkout := { lock := new, known := old }
def shimFirst (old new : List Key) : Checkout := { lock := old, known := new }

theorem no_order_keeps_every_commit_running :
    ¬ ∀ added, (lockFirst (releaseLock []) (releaseLock added)).starts = true ∨
      (shimFirst (releaseLock []) (releaseLock added)).starts = true :=
  fun h => absurd (h [0]) (by decide)

/-- lock と入口の script を同時に替えると、途中の状態は無い。前も後も、両方が同じリリースのもの。 -/
def OneCommitKeepsRunning : Prop := ∀ added, Checkout.starts { lock := releaseLock added, known := releaseLock added } = true

theorem one_commit_keeps_running : OneCommitKeepsRunning := by
  intro added
  simp [Checkout.starts]

/-- 入口の script `own` を、別の commit の worktree `here` に居て動かす。`pick` は、どちらの lock を読むか。 -/
def runs (pick : Checkout → Checkout → Checkout) (own here : Checkout) : Bool :=
  Checkout.starts { lock := (pick own here).lock, known := own.known }

theorem reading_the_lock_here_stops_in_another_release :
    ¬ ∀ own here : Checkout, own.starts = true → here.starts = true → runs (fun _ here => here) own here = true :=
  fun h => absurd (h ⟨releaseLock [], releaseLock []⟩ ⟨releaseLock [0], releaseLock [0]⟩ (by decide) (by decide)) (by decide)

def ReadingItsOwnLockRunsAnywhere : Prop :=
  ∀ own here : Checkout, own.starts = true → runs (fun own _ => own) own here = true

theorem reading_its_own_lock_runs_anywhere : ReadingItsOwnLockRunsAnywhere := fun _ _ starts => starts

def claims : List (Claim Term) := [
  -- リポジトリ自身の変更
  { about := [upgrade, ownChange, template],
    statement := "使っているリリースの雛形を取らなくても、リポジトリのファイルと新しい雛形を比べれば、リポジトリ自身の変更かどうかを見分けられる",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.own_change_needs_the_old_template"
      (∃ judge, TellsOwnChange judge) own_change_needs_the_old_template },
  { about := [upgrade, ownChange, template, conflict],
    statement := "使っているリリースの雛形、リポジトリのファイル、新しい雛形の 3 つを比べるなら、直していないファイルは新しい雛形になり、直したファイルは、そのまま残るか、両方の変更を合わせるか、競合になる",
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.keeps_own_change" KeepsOwnChange keeps_own_change },
  -- 別のリリースの lock
  { about := [upgrade, lock, release],
    statement := "知らない項目がある lock を断る tbd でも、項目が増えたリリースへ版上げできる",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.refusing_others_stops_the_upgrade"
      (∀ added, refusesOthers (releaseLock added) = true) refusing_others_stops_the_upgrade },
  { about := [upgrade, lock, release],
    statement := "別のリリースの lock から、tbd を取って確かめるのに要る項目だけを読むなら、項目が増えたリリースの lock も読め、要る項目が欠けた lock は断る",
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.reads_every_release" ReadsEveryRelease reads_every_release },
  -- 外から取る物
  { about := [upgrade, external, lock],
    statement := "リポジトリの workflow だけを lock の SHA にそろえて比べ、雛形に変更が無いファイルは書かなくても、lock と違う SHA は残らない",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.unwritten_file_keeps_another_pin"
      (∀ base ours theirs w, alignOurs base ours theirs = some (some w) → w.pin = theirs.pin) unwritten_file_keeps_another_pin },
  { about := [upgrade, external, ownChange, template],
    statement := "リポジトリの workflow だけを lock の SHA にそろえて比べても、リポジトリ自身の変更が無いファイルは、そのまま新しい雛形になる",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.aligning_ours_alone_looks_like_an_own_change"
      (∀ base theirs, alignOurs base base theirs = some (some theirs)) aligning_ours_alone_looks_like_an_own_change },
  { about := [upgrade, external, ownChange, template, lock, conflict],
    statement := "使っているリリースの雛形とリポジトリの workflow の両方を lock の SHA にそろえて比べ、そろえた内容を書くなら、lock と違う SHA は残らず、直していないファイルは新しい雛形になり、直したファイルは、そのまま残るか、両方の変更を合わせるか、競合になる",
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.aligning_both_leaves_one_pin" AligningBothLeavesOnePin aligning_both_leaves_one_pin },
  -- lock と入口の script
  { about := [upgrade, lock, shim],
    statement := "lock の項目が増える版上げで、lock と入口の script を別の commit に分けても、順番を選べば、どの commit でも tbd は動く",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.no_order_keeps_every_commit_running"
      (∀ added, (lockFirst (releaseLock []) (releaseLock added)).starts = true ∨
        (shimFirst (releaseLock []) (releaseLock added)).starts = true) no_order_keeps_every_commit_running },
  { about := [upgrade, lock, shim],
    statement := "lock と入口の script を 1 つの commit で替えるなら、lock の項目が増えても、どの commit でも tbd は動く",
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.one_commit_keeps_running" OneCommitKeepsRunning one_commit_keeps_running },
  { about := [lock, shim, release],
    statement := "入口の script が、いま居るフォルダの lock を読んでも、別のリリースを使う worktree で tbd は動く",
    verdict := .counterexample, evidence := .leanRefutes "Glossary.TbdRelease.reading_the_lock_here_stops_in_another_release"
      (∀ own here : Checkout, own.starts = true → here.starts = true → runs (fun _ here => here) own here = true)
      reading_the_lock_here_stops_in_another_release },
  { about := [lock, shim, release],
    statement := "入口の script が、同じ .tbd/ にある lock を読むなら、どのフォルダに居て動かしても tbd は動く",
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.reading_its_own_lock_runs_anywhere"
      ReadingItsOwnLockRunsAnywhere reading_its_own_lock_runs_anywhere }
]

def book : Book Term Ctx :=
  { title := "TBD の版", terms, claims,
    stopScene := .waived "版上げは手元のファイルを書き換えるだけで、途中で止まっても、main に入るまでほかの変更に影響しない" }

theorem book_check : book.check = true := by decide

end Glossary.TbdRelease
