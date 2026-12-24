// TBD の、障害の時の凍結と特急
//
// 変更 1 は通常で、2 と 3 は特急。検査と承認は済んでいるとする。SHA は、変更と、出した時の main の版で決まる。
// land の job は、凍結の状態を読む (clear) ことと、main を進める (push) ことを、続けて別々に行う。
// 凍結、指定、再開は、列に書いた時に効く。main は、列と一緒に 1 回の push で進める。
// 凍結は 2 回まで起きる。復旧したかどうかの確かめ方は入れていない。
//
// スイッチ:
//   SERIALIZED       land の job が列を読んだ後に誰かが列を書くと、main への push は断られ、job は読み直す
//   BOUND_TO_SHA     指定は SHA に付く。偽なら変更に付き、出し直した SHA にも効く
//   BOUND_TO_FREEZE  指定は、その時の凍結にだけ効く。偽なら次の凍結にも残る
//   GO_ON_UNREAD     凍結の状態が読めない時も、凍結していないとみなして進む。読めないことは、いつでも起きる
module tbd_freeze {
  const SERIALIZED: bool
  const BOUND_TO_SHA: bool
  const BOUND_TO_FREEZE: bool
  const GO_ON_UNREAD: bool

  type Commit = { change: int, base: int }
  type Designation = { commit: Commit, freeze: int }

  pure val Changes = Set(1, 2, 3)
  pure val Urgent = Set(2, 3)

  var main: int
  // 何回目の凍結か。
  var freezes: int
  var frozen: bool
  var submitted: Set[Commit]
  var designated: Set[Designation]
  var cleared: Set[Commit]
  var landed: Set[int]
  // 凍結中に、その凍結で指定していない SHA が main に入った。
  var intruded: bool

  def mayLand(c: Commit): bool = not(frozen) or designated.exists(d => and {
    if (BOUND_TO_SHA) d.commit == c else d.commit.change == c.change,
    BOUND_TO_FREEZE implies d.freeze == freezes,
  })

  action init = all {
    main' = 0, freezes' = 0, frozen' = false, submitted' = Set(), designated' = Set(), cleared' = Set(),
    landed' = Set(), intruded' = false,
  }

  action keepMain = all { main' = main, landed' = landed, intruded' = intruded }
  action keepFreeze = all { freezes' = freezes, frozen' = frozen }

  // 列に書くと、land の job が読んだものは古くなる。
  val stillCleared: Set[Commit] = if (SERIALIZED) Set() else cleared

  action submit(i: int): bool = all {
    not(landed.contains(i)), Urgent.contains(i) == frozen,
    submitted' = submitted.filter(c => c.change != i).union(Set({ change: i, base: main })),
    designated' = designated, cleared' = cleared, keepMain, keepFreeze,
  }

  action freeze = all {
    not(frozen), freezes < 2,
    frozen' = true, freezes' = freezes + 1,
    submitted' = submitted, designated' = designated, cleared' = stillCleared, keepMain,
  }

  action resume = all {
    frozen, frozen' = false, freezes' = freezes,
    submitted' = submitted, designated' = designated, cleared' = stillCleared, keepMain,
  }

  action designate(c: Commit): bool = all {
    frozen, Urgent.contains(c.change), designated' = designated.union(Set({ commit: c, freeze: freezes })),
    submitted' = submitted, cleared' = stillCleared, keepMain, keepFreeze,
  }

  action clear(c: Commit): bool = all {
    cleared == Set(), c.base == main, mayLand(c) or GO_ON_UNREAD, cleared' = Set(c),
    submitted' = submitted, designated' = designated, keepMain, keepFreeze,
  }

  action push(c: Commit): bool = all {
    cleared.contains(c), cleared' = Set(),
    main' = main + 1, landed' = landed.union(Set(c.change)), submitted' = submitted.exclude(Set(c)),
    intruded' = (intruded or (frozen and not(designated.contains({ commit: c, freeze: freezes })))),
    designated' = designated, keepFreeze,
  }

  action step = any {
    freeze, resume,
    nondet i = Changes.oneOf()
    submit(i),
    all { submitted != Set(), nondet c = submitted.oneOf() any { designate(c), clear(c) } },
    all { cleared != Set(), nondet c = cleared.oneOf() push(c) },
    all { submitted' = submitted, designated' = designated, cleared' = cleared, keepMain, keepFreeze },
  }

  val onlyDesignatedLands = not(intruded)
}

module serialized {
  import tbd_freeze(SERIALIZED = true, BOUND_TO_SHA = true, BOUND_TO_FREEZE = true, GO_ON_UNREAD = false).*
  // 読んだ後に凍結が書かれると、main は進まず、読み直した job は止まる。
  run freezeWinsAgainstTheLandJobTest = init.then(submit(1)).then(clear({ change: 1, base: 0 })).then(freeze)
    .then(push({ change: 1, base: 0 })).fail()
  run nothingLandsAfterTheFreezeTest = init.then(submit(1)).then(clear({ change: 1, base: 0 })).then(freeze)
    .then(clear({ change: 1, base: 0 })).fail()
  // 2 件目の特急は、1 件目が入った後に出し直し、指定を受け直して入る。
  run secondUrgentIsDesignatedAgainTest = init.then(freeze).then(submit(2)).then(submit(3))
    .then(designate({ change: 2, base: 0 })).then(designate({ change: 3, base: 0 }))
    .then(clear({ change: 2, base: 0 })).then(push({ change: 2, base: 0 })).then(submit(3))
    .then(designate({ change: 3, base: 1 })).then(clear({ change: 3, base: 1 })).then(push({ change: 3, base: 1 }))
    .expect(landed == Set(2, 3) and onlyDesignatedLands)
}

module read_then_push {
  import tbd_freeze(SERIALIZED = false, BOUND_TO_SHA = true, BOUND_TO_FREEZE = true, GO_ON_UNREAD = false).*
  run freezeSlipsInTest = init.then(submit(1)).then(clear({ change: 1, base: 0 })).then(freeze)
    .then(push({ change: 1, base: 0 })).expect(not(onlyDesignatedLands))
}

module bound_to_change {
  import tbd_freeze(SERIALIZED = true, BOUND_TO_SHA = false, BOUND_TO_FREEZE = true, GO_ON_UNREAD = false).*
}

module designation_outlives_freeze {
  import tbd_freeze(SERIALIZED = true, BOUND_TO_SHA = true, BOUND_TO_FREEZE = false, GO_ON_UNREAD = false).*
  run oldDesignationWorksAgainTest = init.then(freeze).then(submit(2)).then(designate({ change: 2, base: 0 }))
    .then(resume).then(freeze).then(clear({ change: 2, base: 0 })).then(push({ change: 2, base: 0 }))
    .expect(not(onlyDesignatedLands))
}

module unread_is_not_frozen {
  import tbd_freeze(SERIALIZED = true, BOUND_TO_SHA = true, BOUND_TO_FREEZE = true, GO_ON_UNREAD = true).*
}
