import Glossary.Tbd

/-!
# 用語集 D: TBD の版

リポジトリが使う `tbd` を、別のリリースに替えるまでの言葉。
-/

namespace Glossary.TbdRelease

inductive Term where
  | release | lock | shim | template | ownChange | drift | conflict | upgrade
  deriving DecidableEq, Repr

inductive Ctx where
  | version
  deriving DecidableEq, Repr

open Term
open Glossary.Tbd (tbd)

def plan (text : String) : String := s!"tools/tbd-upgrade/upgrade/plan.go#{text}"

def terms : List (Entry Term Ctx) := [
  { id := release, label := "リリース", context := .version,
    gloss := "tbd の 1 つの版。OS と CPU ごとの tbd と、それを固定する lock からなる。",
    anchors := [tbd "core/lock.go" "ReleaseRepo "] },
  { id := lock, label := "lock", context := .version,
    gloss := "リポジトリが使うリリースと、その tbd の sha256 を書いたファイル (.tbd/tbd.lock)。リリースが作り、人は直さない。",
    defDeps := [release], anchors := [tbd "core/lock.go" "type Lock struct {"] },
  { id := shim, label := "入口の script", context := .version,
    gloss := "lock が示す tbd を取り、sha256 が合う時だけ動かす script (.tbd/bin/tbd)。",
    defDeps := [lock], anchors := [tbd "templates/shim/tbd" "missing $lock"] },
  { id := template, label := "雛形", context := .version,
    gloss := "リリースがリポジトリに置くファイルの元。tbd の中にある。",
    defDeps := [release], assoc := [shim], anchors := [tbd "templates.go" "var managedTemplates"] },
  { id := ownChange, label := "リポジトリ自身の変更", context := .version,
    gloss := "リポジトリのファイルが、使っているリリースの雛形と違うこと。",
    defDeps := [template], anchors := [plan "case same(ours, base):"] },
  { id := drift, label := "drift", context := .version,
    gloss := "リポジトリの部品が、lock が示すリリースと合わないこと。リポジトリに合わせて直してよい部品の違いは、数えるだけで不合格にしない。",
    defDeps := [lock, template], assoc := [ownChange], anchors := [tbd "core/drift.go" "func EvalDrift("] },
  { id := conflict, label := "競合", context := .version,
    gloss := "リポジトリ自身の変更と新しい雛形を、道具だけでは合わせられないこと。人が決める。",
    defDeps := [template, ownChange], anchors := [plan "func Conflicts("] },
  { id := upgrade, label := "版上げ", context := .version,
    gloss := "雛形と lock を、1 つの変更で別のリリースのものに替えること。リポジトリ自身の変更は残す。",
    defDeps := [release, lock, template, ownChange], assoc := [conflict, drift], anchors := [plan "func Plan("] }
]

theorem terms_wellFormed : WellFormed terms := check_sound _ (by decide)

/-- ファイルの中身。ファイルが無ければ `none`。 -/
abbrev File := Option String

inductive Action where
  | keep | write | delete | merge | conflict
  deriving DecidableEq, Repr

/-- 使っているリリースの雛形 `base`、リポジトリのファイル `ours`、新しいリリースの雛形 `theirs` から、扱いを決める。 -/
def decideAction (base ours theirs : File) : Action :=
  if base = theirs ∨ ours = theirs then .keep
  else if ours = base then (if theirs = none then .delete else .write)
  else if base = none ∨ ours = none ∨ theirs = none then .conflict
  else .merge

/-- 版上げの後のファイル。両方の変更を合わせる時と、人が決める時は `none`。 -/
def after (a : Action) (ours theirs : File) : Option File :=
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
    verdict := .proved, evidence := .lean "Glossary.TbdRelease.reads_every_release" ReadsEveryRelease reads_every_release }
]

def book : Book Term Ctx :=
  { title := "TBD の版", terms, claims,
    stopScene := .waived "版上げは手元のファイルを書き換えるだけで、途中で止まっても、main に入るまでほかの変更に影響しない" }

theorem book_check : book.check = true := by decide

end Glossary.TbdRelease
