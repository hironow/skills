// TBD の列で、待っている変更を積んで同時に検査する (merge train)
//
// 変更は N 件。列に入った変更は、列の最後の変更の上に積んで、すぐ検査する。SHA は、下にある変更の並び (chain) で表す。
// 検査は、chain の中に BAD の変更が 1 つでもあれば落ちる。
// 列の状態と、反映や積み直しは、1 回の push で一緒に書く。間に誰かが書けば push は断られるので、1 つの手順とみなす。
// 検査が終わった run は、結果を列に書いてから、列を片付ける (settle)。片付けるものが無くなったら終わる。
// 下が変わった変更は、片付けている job が、新しい下の上に 1 件ずつ積み直す。NEEDS の (i, j) は、j が下に無いと i が衝突することを
// 表す。衝突した変更は、出した人に差し戻す。trunk が赤い時、GitHub が job の push を断った時、署名済みコミット必須の時の差し戻しは、
// ここでは扱わない。
// job の push では検査が始まらない (NoRun)。片付けるものが無くなった job が、検査を起動する。
// 取り下げは、列に印を付けるか、枝を消すことである。印を付けた端末と、枝を消したことで動く job も、列を片付ける。取り下げた人は、
// 変更の run を止めることもある。
// その run の終わりにも job が動く。
// 凍結中は、指定したコミットだけを反映する。新しく出せるのは特急 (URGENT) だけで、特急と指定した変更は、trunk の真上に 1 件で置く。
// 指定した変更は、SHA が変わると指定が効かなくなるが、その後も特急と同じに扱う (urgent)。凍結した job が列を片付けなくても、
// 残る変更は無いことを確かめる。
// 列を通らない反映 (自動の revert) が 1 回だけ起き、trunk を進める。
// runner も 1 回だけ落ちる。検査中なら、その検査は結果なしになる。落ちた run の終わりには別の job が動き、残りを片付ける。
// 人の操作 (凍結の解除、指定、取り下げ) で動いた job が落ちると、人がやり直すまで止まる。
//
// スイッチ:
//   FREEZES         凍結することがある。false なら、積み直した回数を数える
//   KEEP_SETTLING   run は、1 つ片付けた後も、次を続けて片付ける
//   FAIL_IN_TURN    検査に落ちた変更は、下にある変更がすべて trunk に入ってから不合格にする
//   DROP_WITHDRAWN  取り下げられた変更は、列から外す
//   ON_THE_TRUNK    指定したコミットも、反映するのは trunk の真上にある時だけである
//   ON_UNFREEZE     凍結を解いた job も、列を片付ける
//   LAND_TOGETHER   上の変更の検査が通れば、下の変更の結果を待たずに、まとめて反映する
//   JOBS_RESTACK    積み直すのは job である。false なら端末で、もう待っていない端末は積み直さない
//   ANY_JOB_STARTS  検査の無い変更の検査を、どの job も起動する。false なら、積み直した job だけが起動する
//   LEAVE_FROZEN    凍結中、特急と指定した変更を、反映を待つ変更の上から trunk の真上に移す
//   RUNNER_DIES     runner が落ちることがある
module tbd_merge_train {
  const N: int
  const BAD: Set[int]
  const NEEDS: Set[(int, int)]
  const URGENT: Set[int]
  const FREEZES: bool
  const KEEP_SETTLING: bool
  const FAIL_IN_TURN: bool
  const DROP_WITHDRAWN: bool
  const ON_THE_TRUNK: bool
  const ON_UNFREEZE: bool
  const LAND_TOGETHER: bool
  const JOBS_RESTACK: bool
  const ANY_JOB_STARTS: bool
  const LEAVE_FROZEN: bool
  const RUNNER_DIES: bool

  type Place = Away | NoRun | Checking | Passed | Failed | NoResult | Dropped | Rejected | Withdrawn | Returned | Landed

  type State = {
    place: int -> Place, chain: int -> List[int], line: List[int], trunk: List[int], frozen: bool,
    // alone は、ほかの変更を上にも下にも積まない変更。結果なしの変更も、先頭に来たらここに入り、列に残って人を待つ。
    alone: Set[int],
    // gone は、取り下げられた変更。checked は、最後に出したコミットが検査に通った変更。
    gone: Set[int], checked: Set[int],
    // urgent は、凍結が終わるのを待たない変更。asides は、結果なしで人を待ったことがある変更。
    urgent: Set[int], asides: Set[int],
    // settling は、列を片付けている job。0 は、人の操作と、落ちた run の終わりで動く job。stopped は、その 0 が落ちたこと。
    settling: Set[int], stopped: bool, lost: bool,
    // pushed は、ANY_JOB_STARTS が false の時に、積み直した job と変更の組。
    outside: bool, restacks: int -> int, designated: Set[int], pushed: Set[(int, int)],
  }

  pure val Changes = 1.to(N)
  pure def member(l: List[int], i: int): bool = l.indices().exists(k => l[k] == i)

  var s: State

  def at(i: int, p: Place): bool = s.place.get(i) == p

  action init = s' = {
    place: Changes.mapBy(_ => Away), chain: Changes.mapBy(_ => []), line: [], trunk: [], frozen: false, alone: Set(),
    gone: Set(), checked: Set(), urgent: URGENT, asides: Set(), settling: Set(), stopped: false, lost: false,
    outside: false, restacks: Changes.mapBy(_ => 0), designated: Set(), pushed: Set(),
  }

  // 積んで検査する変更の並び。先に反映するものが先に来る。
  def train: List[int] = s.line.select(i => not(s.alone.contains(i)))
  def onTrunk(i: int): bool = s.chain.get(i) == s.trunk.append(i)
  def waitsForPerson(i: int): bool = s.alone.contains(i) and at(i, NoResult)
  def waitsForUnfreeze(i: int): bool = s.frozen and not(s.urgent.contains(i)) and not(s.designated.contains(i))

  // 列の最後の変更の上に積んで出す。取り下げられた変更の上には積まない。凍結中は、特急だけを trunk の真上に出す。
  action arrive(i: int): bool = {
    val last = train.foldl({ chain: s.trunk, open: true }, (below, j) =>
      if (below.open and not(s.gone.contains(j))) { chain: s.chain.get(j), open: true } else { chain: below.chain, open: false })
    all {
      at(i, Away), Changes.forall(j => j < i implies not(at(j, Away))), s.frozen implies URGENT.contains(i),
      s' = { ...s, chain: s.chain.set(i, (if (s.frozen) s.trunk else last.chain).append(i)), place: s.place.set(i, Checking),
        line: s.line.append(i), alone: if (s.frozen) s.alone.union(Set(i)) else s.alone },
    }
  }

  action check(i: int): bool = {
    val bad = BAD.exists(b => member(s.chain.get(i), b))
    all { at(i, Checking), s' = { ...s, place: s.place.set(i, if (bad) Failed else Passed),
      checked: if (bad) s.checked else s.checked.union(Set(i)), settling: s.settling.union(Set(i)) } }
  }

  // 検査中に runner が落ちた。run の終わりに動く job が、結果なしと書く。
  action loseCheck(i: int): bool = all {
    RUNNER_DIES, not(s.lost), at(i, Checking),
    s' = { ...s, lost: true, place: s.place.set(i, NoResult), settling: s.settling.union(Set(0)) },
  }

  // 列にいる間なら、人は検査をやり直せる。
  action checkAgain(i: int): bool = all { at(i, NoResult), s' = { ...s, place: s.place.set(i, Checking) } }

  action loseJob(job: int): bool = all {
    RUNNER_DIES, not(s.lost), s.settling.contains(job),
    val others = s.settling.exclude(Set(job))
    s' = { ...s, lost: true, stopped: job == 0, settling: if (job == 0) others else others.union(Set(0)) },
  }

  action runJobAgain = all { s.stopped, s' = { ...s, stopped: false, settling: s.settling.union(Set(0)) } }

  // 人は、反映の前ならいつでも取り下げられる。その run を止めることもある。
  action withdraw(i: int): bool = all {
    member(s.line, i), not(s.gone.contains(i)), s' = { ...s, gone: s.gone.union(Set(i)), settling: s.settling.union(Set(0)) },
  }
  action cancel(i: int): bool = all {
    s.gone.contains(i), s.settling.contains(i), s' = { ...s, settling: s.settling.exclude(Set(i)).union(Set(0)) },
  }

  // 列を離れた変更について、もう読まない値は消す。結果は同じで、調べる状態が減る。
  def without(i: int, why: Place): State = { ...s, place: s.place.set(i, why), line: s.line.select(j => j != i),
    chain: s.chain.set(i, []), checked: s.checked.exclude(Set(i)), alone: s.alone.exclude(Set(i)), urgent: s.urgent.exclude(Set(i)),
    designated: s.designated.exclude(Set(i)),
  }

  // job が i を below の上に積み直す。alone だった変更は、列の最後に回る。SHA が変わるので、指定は効かなくなる。
  def restacked(job: int, i: int, below: List[int], alone: bool): State = {
    val conflicts = NEEDS.exists(n => n._1 == i and member(s.chain.get(i), n._2) and not(member(below, n._2)))
    if (not(JOBS_RESTACK)) without(i, Dropped)
    else if (conflicts) without(i, Returned)
    else { ...s,
      chain: s.chain.set(i, below.append(i)), place: s.place.set(i, NoRun), checked: s.checked.exclude(Set(i)), designated: s.designated.exclude(Set(i)),
      line: if (s.alone.contains(i) and not(alone)) s.line.select(j => j != i).append(i) else s.line,
      alone: if (alone) s.alone.union(Set(i)) else s.alone.exclude(Set(i)),
      urgent: if (alone) s.urgent.union(Set(i)) else s.urgent,
      restacks: if (FREEZES) s.restacks else s.restacks.set(i, s.restacks.get(i) + 1),
      pushed: if (ANY_JOB_STARTS) s.pushed else s.pushed.union(Set((job, i))),
    }
  }

  // changes を反映する。最後の変更の chain が、新しい trunk になる。
  def landed(changes: List[int]): State = { ...s,
    trunk: s.chain.get(changes[changes.length() - 1]), place: Changes.mapBy(j => if (member(changes, j)) Landed else s.place.get(j)),
    line: s.line.select(j => not(member(changes, j))), chain: Changes.mapBy(j => if (member(changes, j)) [] else s.chain.get(j)),
    alone: s.alone.filter(j => not(member(changes, j))), urgent: s.urgent.filter(j => not(member(changes, j))),
    designated: s.designated.filter(j => not(member(changes, j))),
  }

  // trunk の真上にある変更の結果が決まり、それを片付けられる。
  def isDecided(i: int): bool = or {
    at(i, Failed), at(i, NoResult) and not(s.alone.contains(i)), at(i, Passed) and (s.frozen implies s.designated.contains(i)),
  }
  def decided(i: int): State =
    if (at(i, Failed)) without(i, Rejected)
    else if (at(i, NoResult)) { ...s, alone: s.alone.union(Set(i)), asides: if (FREEZES) s.asides else s.asides.union(Set(i)) }
    else landed([i])

  // 凍結中は、反映を待つ変更をそのまま残し、特急と指定した変更を trunk の真上に移す。
  def canMoveFrozen(i: int): bool =
    if (onTrunk(i)) isDecided(i)
    else and { not(waitsForPerson(i)), not(waitsForUnfreeze(i)), not(s.alone.contains(i) and Set(NoRun, Checking).contains(s.place.get(i))),
      LEAVE_FROZEN or s.alone.contains(i) }

  // 片付けられることを 1 つする。無ければ、検査の無い変更の検査を起動して、この job は終わる。
  // 次に反映する変更を先に片付ける。取り下げられた変更は、列のどこにいても、その前に外す。
  action settle(job: int): bool = all {
    s.settling.contains(job),
    val goesOn = if (KEEP_SETTLING) s.settling else s.settling.exclude(Set(job))
    val gone = s.line.select(i => s.gone.contains(i))
    val onTop = if (ON_THE_TRUNK or not(s.frozen)) [] else s.line.select(i => at(i, Passed) and s.designated.contains(i))
    val frozen = if (s.frozen) s.line.select(canMoveFrozen) else []
    val below = train.indices().mapBy(k => if (k == 0) s.trunk else s.chain.get(train[k - 1]))
    val stale = train.indices().filter(k => s.chain.get(train[k]) != below.get(k).append(train[k]))
    val end = if (train.length() == 0) s.trunk else s.chain.get(train[train.length() - 1])
    val alone = s.line.select(i => s.alone.contains(i) and (at(i, Passed) or at(i, Failed)))
    if (onTop.length() > 0) s' = { ...landed([onTop[0]]), settling: goesOn }
    else if (LAND_TOGETHER and not(s.frozen) and train.length() > 0 and at(train[train.length() - 1], Passed)) s' = { ...landed(train), settling: goesOn }
    else if (DROP_WITHDRAWN and gone.length() > 0) s' = { ...without(gone[0], Withdrawn), settling: goesOn }
    else if (gone.length() > 0) s' = { ...s, settling: s.settling.exclude(Set(job)) }
    else if (frozen.length() > 0) {
      val decidedOnTrunk = frozen.select(onTrunk)
      val i = if (decidedOnTrunk.length() > 0) decidedOnTrunk[0] else frozen[0]
      s' = { ...(if (onTrunk(i)) decided(i) else restacked(job, i, s.trunk, true)), settling: goesOn }
    }
    else if (not(s.frozen) and train.length() > 0 and onTrunk(train[0]) and isDecided(train[0])) s' = { ...decided(train[0]), settling: goesOn }
    else if (not(s.frozen) and stale != Set()) {
      val k = stale.fold(train.length(), (a, b) => if (a < b) a else b)
      s' = { ...restacked(job, train[k], below.get(k), false), settling: goesOn }
    }
    else if (not(s.frozen) and alone.length() > 0) {
      val i = alone[0]
      s' = { ...(if (onTrunk(i) and (at(i, Failed) or train.length() == 0)) decided(i) else restacked(job, i, end, false)), settling: goesOn }
    }
    else {
      val starts = Changes.filter(i => at(i, NoRun) and (ANY_JOB_STARTS or s.pushed.contains((job, i))))
      s' = { ...s, place: Changes.mapBy(i => if (starts.contains(i)) Checking else s.place.get(i)),
        pushed: s.pushed.filter(p => p._1 != job), settling: s.settling.exclude(Set(job)) }
    },
  }

  // 下の変更を待たずに不合格にする。
  action failAtOnce(i: int): bool = all { not(FAIL_IN_TURN), at(i, Failed), s' = without(i, Rejected) }

  action freeze = all { FREEZES, not(s.frozen), s' = { ...s, frozen: true } }
  action unfreeze = all { s.frozen, s' = { ...s, frozen: false, designated: Set(), settling: if (ON_UNFREEZE) s.settling.union(Set(0)) else s.settling } }

  action designate(i: int): bool = all { s.frozen, member(s.line, i), s' = { ...s, designated: s.designated.union(Set(i)), settling: s.settling.union(Set(0)) } }

  // 列を通らない反映。凍結中でも起きる。その job も、列を片付ける。
  action landOutside = all { not(s.outside), s' = { ...s, outside: true, trunk: s.trunk.append(0), settling: s.settling.union(Set(0)) } }

  action step = any {
    nondet i = Changes.oneOf()
    any { arrive(i), check(i), loseCheck(i), checkAgain(i), withdraw(i), cancel(i), failAtOnce(i), designate(i) },
    nondet job = 0.to(N).oneOf()
    any { settle(job), loseJob(job) },
    runJobAgain, freeze, unfreeze, landOutside, s' = s,
  }

  val withdrawnNeverLands = s.gone.forall(i => not(member(s.trunk, i)))
  val badNeverLands = BAD.forall(i => not(member(s.trunk, i)))
  val onlyCheckedLands = Changes.forall(i => at(i, Landed) implies s.checked.contains(i))
  val onlyBadIsRejected = Changes.forall(i => at(i, Rejected) implies BAD.contains(i))
  val onlyConflictsAreReturned = Changes.forall(i => at(i, Returned) implies NEEDS.exists(n => n._1 == i))

  // 積み直すのは、先に入った変更が抜けた時、人を待っていた変更が列に戻る時と、列を通らない反映があった時だけである。
  val fewRestacks = Changes.forall(i => s.restacks.get(i) <= (if (s.outside) 1 else 0) + (if (s.asides.contains(i)) 1 else 0)
    + Changes.filter(j => j != i and (s.asides.contains(j) or Set(Rejected, Withdrawn, Returned).contains(s.place.get(j)))).size())

  // 検査も、列を片付けている job も、止まった job も無い時に、列に残るのは、人を待つ変更だけである。凍結中は、解除を待つ変更
  // (検査に通ったか、下が変わったもの) と、trunk の真上で検査に通って指定を待つ変更も残る。
  val nobodyIsLeft = (Changes.forall(i => not(at(i, Checking))) and s.settling == Set() and not(s.stopped)) implies and {
    Changes.forall(i => not(at(i, NoRun)) and not(at(i, Dropped))),
    s.line.indices().forall(k => waitsForPerson(s.line[k])
      or waitsForUnfreeze(s.line[k]) and (at(s.line[k], Passed) or not(onTrunk(s.line[k])))
      or s.frozen and at(s.line[k], Passed) and onTrunk(s.line[k])),
  }

  val mergeTrainHolds = and {
    withdrawnNeverLands, badNeverLands, onlyCheckedLands, onlyBadIsRejected, onlyConflictsAreReturned, fewRestacks, nobodyIsLeft,
  }
}

module merge_train {
  import tbd_merge_train(N = 3, BAD = Set(2), NEEDS = Set(), URGENT = Set(3), FREEZES = true, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run laterCheckEndsFirstTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(check(1))
    .then(settle(1)).then(settle(1)).expect(s.trunk == [1] and at(2, Rejected))
  run jobRestacksTheNextTest = init.then(arrive(1)).then(arrive(2)).then(arrive(3)).then(check(1)).then(check(2)).then(settle(1)).then(settle(1))
    .then(settle(1)).expect(at(3, NoRun) and s.chain.get(3) == [1, 3]).then(settle(1)).then(check(3)).then(settle(3)).expect(s.trunk == [1, 3])
  run freezeKeepsOnlyTheTrunkTest = init.then(arrive(1)).then(arrive(2)).then(arrive(3)).then(check(1)).then(check(2)).then(freeze)
    .then(withdraw(3)).then(settle(0)).expect(at(3, Withdrawn) and s.trunk == []).then(settle(1)).then(settle(2)).then(settle(0))
    .then(designate(1)).then(settle(0)).expect(s.trunk == [1])
  run urgentLeavesTheTrainTest = init.then(arrive(1)).then(arrive(2)).then(arrive(3)).then(freeze).then(check(1)).then(settle(1))
    .expect(s.chain.get(3) == [3] and s.alone == Set(3)).then(settle(1)).then(check(3)).then(designate(3)).then(settle(0)).expect(s.trunk == [3])
}

// 凍結が無い時の、衝突と、積み直す回数。runner も落ちる。
module conflicts {
  import tbd_merge_train(N = 3, BAD = Set(1), NEEDS = Set((3, 2)), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = true).*
  run conflictIsReturnedTest = init.then(arrive(1)).then(arrive(2)).then(arrive(3)).then(withdraw(2)).then(settle(0)).then(settle(0))
    .expect(at(3, Returned) and s.line == [1])
}

// runner が落ちる。
module runner_dies {
  import tbd_merge_train(N = 2, BAD = Set(1), NEEDS = Set(), URGENT = Set(2), FREEZES = true, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = true).*
  run anotherJobStartsTheRunTest = init.then(arrive(1)).then(arrive(2)).then(check(1)).then(settle(1)).then(settle(1)).then(loseJob(1))
    .expect(at(2, NoRun)).then(settle(0)).then(check(2)).then(settle(2)).expect(s.trunk == [2])
  run stoppedJobRunsAgainTest = init.then(arrive(1)).then(freeze).then(arrive(2)).then(check(2)).then(settle(2)).then(unfreeze).then(loseJob(0))
    .expect(s.settling == Set()).then(runJobAgain).then(settle(0)).expect(s.chain.get(2) == [1, 2])
  run lostCheckLetsTheNextGoOnTest = init.then(arrive(1)).then(arrive(2)).then(loseCheck(1)).then(settle(0)).then(settle(0))
    .expect(waitsForPerson(1) and s.chain.get(2) == [2])
}

// 片付けを、1 つで終える。
module one_each {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = false, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run passedChangeIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(check(1))
    .then(settle(1)).expect(not(nobodyIsLeft))
}

// 検査に落ちたら、下の変更を待たずに不合格にする。
module fail_at_once {
  import tbd_merge_train(N = 2, BAD = Set(1), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = false, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run goodChangeIsRejectedTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(failAtOnce(2))
    .expect(not(onlyBadIsRejected))
}

// 取り下げられた変更を、誰も外さない。
module withdrawn_stays {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = false, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run changeAboveIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(withdraw(1))
    .then(check(1)).then(settle(1)).then(settle(0)).expect(not(nobodyIsLeft))
}

// 凍結を解いた job は、列を見ない。
module unfreeze_only {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(), FREEZES = true, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = false, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run passedChangeIsLeftTest = init.then(arrive(1)).then(freeze).then(check(1)).then(settle(1)).then(unfreeze)
    .expect(not(nobodyIsLeft))
}

// 上の変更の検査が通れば、下の変更もまとめて反映する。
module land_together {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = true, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run withdrawnChangeLandsTest = init.then(arrive(1)).then(arrive(2)).then(withdraw(1)).then(check(2)).then(settle(2))
    .expect(not(withdrawnNeverLands))
}

// 凍結中に、ほかの変更の上に積んだコミットを指定して、そのまま反映する。
module designated_on_top {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(), FREEZES = true, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = false, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run withdrawnChangeLandsTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(freeze).then(withdraw(1)).then(designate(2)).then(settle(0))
    .expect(not(withdrawnNeverLands))
}

// 積み直しを、端末に任せる。
module terminals_restack {
  import tbd_merge_train(N = 2, BAD = Set(1), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = false, ANY_JOB_STARTS = true, LEAVE_FROZEN = true, RUNNER_DIES = false).*
  run changeAboveIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(1)).then(settle(1)).then(settle(1)).then(settle(1))
    .expect(not(nobodyIsLeft))
}

// 積み直した job だけが、検査を起動する。
module pusher_starts {
  import tbd_merge_train(N = 2, BAD = Set(1), NEEDS = Set(), URGENT = Set(), FREEZES = false, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = false, LEAVE_FROZEN = true, RUNNER_DIES = true).*
  run commitWithoutARunIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(1)).then(settle(1)).then(settle(1)).then(loseJob(1)).then(settle(0))
    .expect(not(nobodyIsLeft))
}

// 凍結中、特急を、反映を待つ変更の上に残す。
module urgent_stays {
  import tbd_merge_train(N = 2, BAD = Set(), NEEDS = Set(), URGENT = Set(2), FREEZES = true, KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_THE_TRUNK = true, ON_UNFREEZE = true, LAND_TOGETHER = false, JOBS_RESTACK = true, ANY_JOB_STARTS = true, LEAVE_FROZEN = false, RUNNER_DIES = false).*
  run urgentChangeIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(freeze).then(check(1)).then(check(2)).then(settle(1)).then(settle(2))
    .expect(not(nobodyIsLeft))
}
