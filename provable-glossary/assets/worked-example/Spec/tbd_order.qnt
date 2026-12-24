// TBD のコミット列の順番と承認
//
// 変更は N 件で、番号の順に届く。NEEDS の変更は人の承認を要る。main の版は反映のたびに 1 つ進む。
// 検査は 1 つの SHA に対する結果で、SHA は出した時の main の版 (base) の上にある。main が進むと反映できない。
// 出し直した変更は別の SHA になるので、前の承認も使えない。
// 検査の不合格と取り下げは入れていない。列から抜けるだけで、順番には影響しないため。取り下げは tbd_withdraw.qnt にある。
//
// スイッチ:
//   START_IN_ORDER  先に入った変更が列にいる間、後の変更は出さずに待つ。順番が来た時の main の上で出す
//   LAND_IN_ORDER   先に入った変更が列にいる間、後の変更を反映しない
//   TRIES           出し直しを諦めるまでの検査の回数。0 は諦めない
module tbd_order {
  const N: int
  const NEEDS: Set[int]
  const START_IN_ORDER: bool
  const LAND_IN_ORDER: bool
  const TRIES: int

  // Waiting は列の外で承認を待つ。
  type Place = Away | InLine | Checking | Ready | Waiting | Landed | GivenUp

  pure val Changes = 1.to(N)

  var place: int -> Place
  var base: int -> int
  var checks: int -> int
  // 反映につながらなかった承認の数。
  var wasted: int -> int
  var main: int

  def earlierQueued(i: int): bool =
    Changes.exists(j => j < i and Set(InLine, Checking, Ready).contains(place.get(j)))
  def current(i: int): bool = base.get(i) == main

  action init = all {
    place' = Changes.mapBy(_ => Away), base' = Changes.mapBy(_ => 0), checks' = Changes.mapBy(_ => 0),
    wasted' = Changes.mapBy(_ => 0), main' = 0,
  }

  action move(i: int, dest: Place): bool = all {
    place' = place.set(i, dest), base' = base, checks' = checks, wasted' = wasted, main' = main,
  }

  // 今の main の上で出し直す。承認が付いていれば、その承認は無駄になる。
  action submit(i: int, approved: bool): bool = all {
    place' = place.set(i, if (TRIES > 0 and checks.get(i) >= TRIES) GivenUp else InLine), base' = base.set(i, main),
    wasted' = if (approved) wasted.set(i, wasted.get(i) + 1) else wasted,
    checks' = checks, main' = main,
  }

  action arrive(i: int): bool = all {
    place.get(i) == Away, Changes.forall(j => j < i implies place.get(j) != Away), submit(i, false),
  }

  action start(i: int): bool = all {
    place.get(i) == InLine, not(START_IN_ORDER and earlierQueued(i)),
    place' = place.set(i, Checking), checks' = checks.set(i, checks.get(i) + 1),
    base' = if (START_IN_ORDER) base.set(i, main) else base,
    wasted' = wasted, main' = main,
  }

  action pass(i: int): bool = all {
    place.get(i) == Checking, current(i),
    move(i, if (NEEDS.contains(i)) Waiting else Ready),
  }

  action approve(i: int): bool = all {
    place.get(i) == Waiting,
    if (current(i)) move(i, Ready) else submit(i, true),
  }

  action overtaken(i: int): bool = all {
    Set(Checking, Ready).contains(place.get(i)), not(current(i)),
    submit(i, place.get(i) == Ready and NEEDS.contains(i)),
  }

  action land(i: int): bool = all {
    place.get(i) == Ready, current(i), not(LAND_IN_ORDER and earlierQueued(i)),
    place' = place.set(i, Landed), main' = main + 1,
    base' = base, checks' = checks, wasted' = wasted,
  }

  action step = any {
    nondet i = Changes.oneOf()
    any { arrive(i), start(i), pass(i), approve(i), overtaken(i), land(i) },
    move(1, place.get(1)),
  }

  // 承認が要らない変更どうしは、入った順に反映される。
  val firstInFirstOut = Changes.exclude(NEEDS).forall(i => Changes.exclude(NEEDS).forall(j =>
    (i < j and place.get(j) == Landed) implies place.get(i) == Landed))

  val nobodyGivesUp = Changes.forall(i => place.get(i) != GivenUp)

  val atMostThreeWasted = NEEDS.forall(i => wasted.get(i) <= 3)
}

// 入った順を見ず、3 回で諦める。
module today {
  import tbd_order(N = 4, NEEDS = Set(), START_IN_ORDER = false, LAND_IN_ORDER = false, TRIES = 3).*
  run laterChangeLandsFirstTest = init.then(arrive(1)).then(arrive(2)).then(start(1)).then(start(2))
    .then(pass(2)).then(land(2)).expect(not(firstInFirstOut) and not(current(1)))
}

// 先に入った変更が列にいる間は、後の変更を出さず、反映もしない。
module ordered {
  import tbd_order(N = 5, NEEDS = Set(1), START_IN_ORDER = true, LAND_IN_ORDER = true, TRIES = 0).*
  run approvalComesTooLateTest = init.then(arrive(1)).then(start(1)).then(pass(1)).then(arrive(2)).then(start(2))
    .then(pass(2)).then(land(2)).then(approve(1)).expect(wasted.get(1) == 1 and place.get(1) == InLine)
}
