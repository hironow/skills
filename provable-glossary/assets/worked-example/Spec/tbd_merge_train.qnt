// TBD の列で、待っている変更を積んで同時に検査する (merge train)
//
// 変更は N 件。列に入った変更は、列の最後の変更の上に積んで、すぐ検査する。SHA は、下にある変更の並び (chain) で表す。
// 検査は、chain の中に BAD の変更が 1 つでもあれば落ちる。
// 列の状態と、反映や手放しは、1 回の push で一緒に書く。間に誰かが書けば push は断られるので、1 つの手順とみなす。
// 検査が終わった run は、結果を列に書いてから、列を片付ける (settle)。片付けるものが無くなったら終わる。
// 枝を消すと取り下げになる。枝を消したことで動く job も、列を片付ける。取り下げた人は、変更の run を止めることもある。
// 凍結中は、指定したコミットだけを反映する。
// 列から外れた変更は、待っている端末が、列の最後に積み直す。
// 列を通らない反映 (特急、自動の revert) が 1 回だけ起き、trunk を進める。
// runner も 1 回だけ落ちる。検査中なら、その検査は結果なしになる。片付けの途中なら、その job は、人がやり直すまで止まる。
//
// スイッチ:
//   KEEP_SETTLING   run は、1 つ片付けた後も、次を続けて片付ける
//   FAIL_IN_TURN    検査に落ちた変更は、下にある変更がすべて trunk に入ってから不合格にする
//   DROP_WITHDRAWN  枝が無くなった変更は、上に積んだ変更ごと列から外す
//   ON_THE_TRUNK    指定したコミットも、反映するのは先頭にいて trunk の真上にある時だけである
//   ON_UNFREEZE     凍結を解いた job も、列を片付ける
//   LAND_TOGETHER   上の変更の検査が通れば、下の変更の結果を待たずに、まとめて反映する
//   RUNNER_DIES     runner が落ちることがある。3 件で true も全状態 (約 207 万) を確かめたが、遅いので、2 件で確かめる
module tbd_merge_train {
  const N: int
  const BAD: Set[int]
  const KEEP_SETTLING: bool
  const FAIL_IN_TURN: bool
  const DROP_WITHDRAWN: bool
  const ON_UNFREEZE: bool
  const ON_THE_TRUNK: bool
  const LAND_TOGETHER: bool
  const RUNNER_DIES: bool

  // NoResult は列に残り、先頭に来たら Left になる。
  type Place = Away | Checking | Passed | Failed | NoResult | Dropped | Rejected | Withdrawn | Left | Landed

  type State = {
    place: int -> Place, chain: int -> List[int], line: List[int], trunk: List[int], frozen: bool,
    // entry は、queue に枝がある変更。gone は、取り下げられた変更。checked は、最後に出したコミットが検査に通った変更。
    entry: Set[int], gone: Set[int], checked: Set[int],
    // settling は、列を片付けている job。0 は、凍結、指定、取り下げで動く job。stopped は、その途中で runner が落ちた job。
    settling: Set[int], stopped: Set[int], lost: bool,
    outside: bool, submissions: int -> int, designated: Set[int],
  }

  pure val Changes = 1.to(N)
  pure def member(l: List[int], i: int): bool = l.indices().exists(k => l[k] == i)

  var s: State

  def at(i: int, p: Place): bool = s.place.get(i) == p

  action init = s' = {
    place: Changes.mapBy(_ => Away), chain: Changes.mapBy(_ => []), line: [], trunk: [], frozen: false,
    entry: Set(), gone: Set(), checked: Set(), settling: Set(), stopped: Set(), lost: false,
    outside: false, submissions: Changes.mapBy(_ => 0), designated: Set(),
  }

  // 列の最後の変更の上に積んで出す。
  action submit(i: int): bool = s' = { ...s,
    chain: s.chain.set(i, (if (s.line.length() == 0) s.trunk else s.chain.get(s.line[s.line.length() - 1])).append(i)),
    place: s.place.set(i, Checking), entry: s.entry.union(Set(i)), line: s.line.append(i), checked: s.checked.exclude(Set(i)),
    designated: s.designated.exclude(Set(i)), submissions: s.submissions.set(i, s.submissions.get(i) + 1),
  }

  action arrive(i: int): bool = all { at(i, Away), Changes.forall(j => j < i implies not(at(j, Away))), submit(i) }
  action submitAgain(i: int): bool = all { at(i, Dropped), submit(i) }

  action check(i: int): bool = {
    val bad = BAD.exists(b => member(s.chain.get(i), b))
    all { at(i, Checking), s' = { ...s, place: s.place.set(i, if (bad) Failed else Passed),
      checked: if (bad) s.checked else s.checked.union(Set(i)), settling: s.settling.union(Set(i)) } }
  }

  // 検査中に runner が落ちた。それを片付ける job が動くこともあれば、それも動かないこともある。
  action loseCheck(i: int): bool = all {
    RUNNER_DIES, not(s.lost), at(i, Checking),
    nondet reported = Set(true, false).oneOf()
    s' = { ...s, lost: true, place: s.place.set(i, NoResult), settling: if (reported) s.settling.union(Set(i)) else s.settling },
  }

  // 列にいる間なら、人は検査をやり直せる。
  action checkAgain(i: int): bool = all { at(i, NoResult), s' = { ...s, place: s.place.set(i, Checking) } }

  action loseJob(job: int): bool = all {
    RUNNER_DIES, not(s.lost), s.settling.contains(job),
    s' = { ...s, lost: true, stopped: Set(job), settling: s.settling.exclude(Set(job)) },
  }

  action runJobAgain = all { s.stopped != Set(), s' = { ...s, stopped: Set(), settling: s.settling.union(s.stopped) } }

  // 人は、反映の前ならいつでも取り下げられる。その run を止めることもある。
  action withdraw(i: int): bool = all {
    s.entry.contains(i), s' = { ...s, entry: s.entry.exclude(Set(i)), gone: s.gone.union(Set(i)), settling: s.settling.union(Set(0)) },
  }
  action cancel(i: int): bool = all { s.gone.contains(i), s.settling.contains(i), s' = { ...s, settling: s.settling.exclude(Set(i)) } }

  // 列から i を、上に積んだ変更ごと外す。上の変更は、端末が出し直す。その枝が消えていれば、それも取り下げである。
  def without(i: int, why: Place): State = {
    val above = Changes.filter(j => j != i and member(s.line, j) and member(s.chain.get(j), i))
    { ...s,
      place: Changes.mapBy(j => if (j == i) why else if (not(above.contains(j))) s.place.get(j)
        else if (s.entry.contains(j)) Dropped else Withdrawn),
      entry: s.entry.exclude(above.union(Set(i))), line: s.line.select(j => j != i and not(above.contains(j))),
    }
  }

  // changes を反映する。最後の変更の chain が、新しい trunk になる。
  def landed(changes: List[int]): State = { ...s,
    trunk: s.chain.get(changes[changes.length() - 1]), place: Changes.mapBy(j => if (member(changes, j)) Landed else s.place.get(j)),
    entry: s.entry.filter(j => not(member(changes, j))), line: s.line.select(j => not(member(changes, j))),
  }

  // trunk が、i の下にない変更で進んだ。
  def stale(i: int): bool = s.trunk.length() >= s.chain.get(i).length() or s.chain.get(i).slice(0, s.trunk.length()) != s.trunk

  def topMayLand: bool = {
    val top = s.line[s.line.length() - 1]
    at(top, Passed) and s.entry.contains(top) and not(stale(top))
  }

  // 片付けられることを 1 つする。無ければ、この job は終わる。取り下げられた変更は、列のどこにいても先に外す。
  // 凍結中も、反映のほかは片付ける。
  action settle(job: int): bool = all {
    s.settling.contains(job),
    val ends = s.settling.exclude(Set(job))
    val goesOn = if (KEEP_SETTLING) s.settling else ends
    val gone = s.line.select(i => not(s.entry.contains(i)))
    val onTop = if (ON_THE_TRUNK or not(s.frozen)) Set() else s.designated.filter(i => at(i, Passed) and s.entry.contains(i))
    if (onTop != Set()) {
      nondet i = onTop.oneOf()
      s' = { ...landed([i]), settling: goesOn }
    }
    else if (LAND_TOGETHER and not(s.frozen) and s.line.length() > 0 and topMayLand) s' = { ...landed(s.line), settling: goesOn }
    else if (DROP_WITHDRAWN and gone.length() > 0) s' = { ...without(gone[0], Withdrawn), settling: goesOn }
    else if (s.line.length() == 0) s' = { ...s, settling: ends }
    else {
      val i = s.line[0]
      if (not(s.entry.contains(i))) s' = { ...s, settling: ends }
      else if (stale(i)) s' = { ...without(i, Dropped), settling: goesOn }
      else if (at(i, Failed)) s' = { ...without(i, Rejected), settling: goesOn }
      else if (at(i, NoResult)) s' = { ...without(i, Left), settling: goesOn }
      else if (at(i, Passed) and (s.frozen implies s.designated.contains(i))) s' = { ...landed([i]), settling: goesOn }
      else s' = { ...s, settling: ends }
    },
  }

  // 下の変更を待たずに不合格にする。
  action failAtOnce(i: int): bool = all { not(FAIL_IN_TURN), at(i, Failed), s' = without(i, Rejected) }

  // 先頭が結果なしで、それを片付ける job も無いことがある。待っている端末が外す。
  def headIsDead: bool = s.line.length() > 0 and at(s.line[0], NoResult)
  action terminalDrops = all { headIsDead, s' = without(s.line[0], if (s.entry.contains(s.line[0])) Left else Withdrawn) }

  action freeze = all { not(s.frozen), s' = { ...s, frozen: true } }
  action unfreeze = all { s.frozen, s' = { ...s, frozen: false, designated: Set(), settling: if (ON_UNFREEZE) s.settling.union(Set(0)) else s.settling } }

  action designate(i: int): bool = all { s.frozen, member(s.line, i), s' = { ...s, designated: Set(i), settling: s.settling.union(Set(0)) } }

  // 列を通らない反映。凍結中でも起きる。
  action landOutside = all { not(s.outside), s' = { ...s, outside: true, trunk: s.trunk.append(0) } }

  action step = any {
    nondet i = Changes.oneOf()
    any { arrive(i), submitAgain(i), check(i), loseCheck(i), checkAgain(i), withdraw(i), cancel(i), failAtOnce(i), designate(i) },
    nondet job = 0.to(N).oneOf()
    any { settle(job), loseJob(job) },
    runJobAgain, terminalDrops, freeze, unfreeze, landOutside, s' = s,
  }

  val withdrawnNeverLands = s.gone.forall(i => not(member(s.trunk, i)))
  val badNeverLands = BAD.forall(i => not(member(s.trunk, i)))
  val onlyCheckedLands = Changes.forall(i => at(i, Landed) implies s.checked.contains(i))
  val onlyBadIsRejected = Changes.forall(i => at(i, Rejected) implies BAD.contains(i))

  // 出し直すのは、先に入った変更が抜けた時と、列を通らない反映があった時だけである。
  val fewSubmissions = Changes.forall(i => s.submissions.get(i) <= 1 + (if (s.outside) 1 else 0)
    + Changes.filter(j => j != i and Set(Rejected, Withdrawn, Left).contains(s.place.get(j))).size())

  // 動いている run も、列を片付けている job も、止まった job も無く、凍結もしておらず、端末が外せる先頭も無いなら、列は空である。
  val nobodyIsLeft = (Changes.forall(i => not(at(i, Checking))) and s.settling == Set() and s.stopped == Set() and not(s.frozen)
    and not(headIsDead)) implies s.line.length() == 0

  val mergeTrainHolds = and { withdrawnNeverLands, badNeverLands, onlyCheckedLands, onlyBadIsRejected, fewSubmissions, nobodyIsLeft }
}

module merge_train {
  import tbd_merge_train(N = 3, BAD = Set(2), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run laterCheckEndsFirstTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(check(1))
    .then(settle(1)).then(settle(1)).expect(s.trunk == [1] and at(2, Rejected))
  run freezeKeepsOnlyTheTrunkTest = init.then(arrive(1)).then(arrive(2)).then(arrive(3)).then(check(1)).then(check(2)).then(freeze)
    .then(withdraw(3)).then(settle(0)).expect(at(3, Withdrawn) and s.trunk == []).then(settle(1)).then(settle(2)).then(settle(0))
    .then(designate(1)).then(settle(0)).expect(s.trunk == [1]).then(settle(0)).expect(at(2, Rejected))
}

// runner が落ちる。
module runner_dies {
  import tbd_merge_train(N = 2, BAD = Set(2), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = true).*
  run stoppedJobRunsAgainTest = init.then(arrive(1)).then(check(1)).then(loseJob(1)).then(arrive(2)).then(check(2)).then(settle(2))
    .expect(s.trunk == [1]).then(settle(2)).then(runJobAgain).then(settle(1)).expect(s.trunk == [1] and at(2, Rejected))
  run lostCheckLetsTheNextGoOnTest = init.then(arrive(1)).then(arrive(2)).then(loseCheck(1)).then(terminalDrops)
    .expect(at(1, Left) and at(2, Dropped)).then(submitAgain(2)).then(check(2)).expect(at(2, Failed))
}

// 片付けを、1 つで終える。
module one_each {
  import tbd_merge_train(N = 2, BAD = Set(), KEEP_SETTLING = false, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run passedChangeIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(check(1))
    .then(settle(1)).expect(not(nobodyIsLeft))
}

// 検査に落ちたら、下の変更を待たずに不合格にする。
module fail_at_once {
  import tbd_merge_train(N = 2, BAD = Set(1), KEEP_SETTLING = true, FAIL_IN_TURN = false, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run goodChangeIsRejectedTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(failAtOnce(2))
    .expect(not(onlyBadIsRejected))
}

// 取り下げられた変更を、誰も外さない。
module withdrawn_stays {
  import tbd_merge_train(N = 2, BAD = Set(), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = false, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run changeAboveIsLeftTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(settle(2)).then(withdraw(1))
    .then(check(1)).then(settle(1)).then(settle(0)).expect(not(nobodyIsLeft))
}

// 凍結を解いた job は、列を見ない。
module unfreeze_only {
  import tbd_merge_train(N = 2, BAD = Set(), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = false, ON_THE_TRUNK = true, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run passedChangeIsLeftTest = init.then(arrive(1)).then(freeze).then(check(1)).then(settle(1)).then(unfreeze)
    .expect(not(nobodyIsLeft))
}

// 上の変更の検査が通れば、下の変更もまとめて反映する。
module land_together {
  import tbd_merge_train(N = 2, BAD = Set(), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = true, LAND_TOGETHER = true, RUNNER_DIES = false).*
  run withdrawnChangeLandsTest = init.then(arrive(1)).then(arrive(2)).then(withdraw(1)).then(check(2)).then(settle(2))
    .expect(not(withdrawnNeverLands))
}

// 凍結中に、ほかの変更の上に積んだコミットを指定して、そのまま反映する。
module designated_on_top {
  import tbd_merge_train(N = 2, BAD = Set(), KEEP_SETTLING = true, FAIL_IN_TURN = true, DROP_WITHDRAWN = true, ON_UNFREEZE = true, ON_THE_TRUNK = false, LAND_TOGETHER = false, RUNNER_DIES = false).*
  run withdrawnChangeLandsTest = init.then(arrive(1)).then(arrive(2)).then(check(2)).then(freeze).then(withdraw(1)).then(designate(2)).then(settle(0))
    .expect(not(withdrawnNeverLands))
}
