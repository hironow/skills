// TBD の trunk が赤の間の検査
//
// 赤の印は、開いている trunk-red の issue である。変更 2 は直しで、revert か、その issue を参照するコミットだけから成る。
// 変更 1 はそのほかの変更。本当に直すかどうかは、誰も確かめない。検査の job が赤の印を読んで合否を決め、合格した変更は後で反映される。
// 赤になることと緑に戻ることは、いつでも起きる。印は読めないことがある。land の job は、赤の印を読まない。
//
// スイッチ:
//   GO_ON_UNREAD  印が読めない時も、赤でないとみなして検査を進める。偽なら、結果なしで終える
module tbd_red {
  const GO_ON_UNREAD: bool

  pure val Changes = Set(1, 2)
  pure val Fixes = Set(2)

  var red: bool
  var passed: Set[int]
  // 直しでない変更が、赤の間に合格した。赤の間に反映された。
  var passedInRed: bool
  var landedInRed: bool

  action init = all { red' = false, passed' = Set(), passedInRed' = false, landedInRed' = false }

  action turn = all { red' = not(red), passed' = passed, passedInRed' = passedInRed, landedInRed' = landedInRed }

  // 読めない時の動きは GO_ON_UNREAD で決まる。偽なら何も起きないので、読めた時だけを書けば足りる。
  action pass(i: int): bool = all {
    not(red) or Fixes.contains(i) or GO_ON_UNREAD,
    passed' = passed.union(Set(i)), passedInRed' = (passedInRed or (red and not(Fixes.contains(i)))),
    red' = red, landedInRed' = landedInRed,
  }

  action land(i: int): bool = all {
    passed.contains(i), passed' = passed.exclude(Set(i)),
    landedInRed' = (landedInRed or (red and not(Fixes.contains(i)))),
    red' = red, passedInRed' = passedInRed,
  }

  action step = {
    nondet i = Changes.oneOf()
    any { turn, pass(i), land(i) }
  }

  val onlyFixesPassInRed = not(passedInRed)
  val onlyFixesLandInRed = not(landedInRed)
}

module unread_is_no_result {
  import tbd_red(GO_ON_UNREAD = false).*
  run fixPassesInRedTest = init.then(turn).then(pass(2)).then(land(2)).expect(onlyFixesPassInRed)
  run changeFailsInRedTest = init.then(turn).then(pass(1)).fail()
  run turnsRedAfterThePassTest = init.then(pass(1)).then(turn).then(land(1))
    .expect(onlyFixesPassInRed and not(onlyFixesLandInRed))
}

module unread_is_green {
  import tbd_red(GO_ON_UNREAD = true).*
}
