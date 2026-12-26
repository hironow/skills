// TBD の列の引っ越し
//
// 前の版は列を refs/tbd/line に、新しい版は branch の queue/line に置く。新しい版で最初に列へ書く時に、branch ができる。
// 変更 1 は、前の版が出した変更で、前の版の job が反映する。変更 2 は版上げで、新しい版が出す。不合格になることもある。
// 版上げが反映されるまで、trunk の job は前の版で動き、前の列に書く。版上げの後は、新しい版で動く。
// 新しい版の列は、自分が持つ変更の枝が queue に無いのを見ると、取り下げとみなす。
//
// スイッチ:
//   TAKE_OVER     新しい列が、前の列にある変更も引き継ぐ。偽なら、番号と凍結だけを引き継ぐ
//   RETIRE_FIRST  branch を作る時に、前の列を閉じる。偽なら、trunk が新しい版になってから閉じる
module tbd_line_move {
  const TAKE_OVER: bool
  const RETIRE_FIRST: bool

  type Upgrade = NotSubmitted | InQueue | Rejected | Landed

  // queue に枝がある変更と、新しい列が持つ変更。
  var queued: Set[int]
  var held: Set[int]
  var upgrade: Upgrade
  var oldLanded: bool
  var retired: bool
  var calledWithdrawn: Set[int]

  action init = all {
    queued' = Set(1), held' = Set(), upgrade' = NotSubmitted, oldLanded' = false, retired' = false, calledWithdrawn' = Set(),
  }

  action submitUpgrade = all {
    Set(NotSubmitted, Rejected).contains(upgrade),
    held' = if (TAKE_OVER and upgrade == NotSubmitted) queued.union(Set(2)) else held.union(Set(2)),
    queued' = queued.union(Set(2)), upgrade' = InQueue, retired' = (retired or RETIRE_FIRST),
    oldLanded' = oldLanded, calledWithdrawn' = calledWithdrawn,
  }

  action rejectUpgrade = all {
    upgrade == InQueue, upgrade' = Rejected, queued' = queued.exclude(Set(2)), held' = held.exclude(Set(2)),
    oldLanded' = oldLanded, retired' = retired, calledWithdrawn' = calledWithdrawn,
  }

  action landUpgrade = all {
    upgrade == InQueue, upgrade' = Landed, queued' = queued.exclude(Set(2)), held' = held.exclude(Set(2)),
    oldLanded' = oldLanded, retired' = retired, calledWithdrawn' = calledWithdrawn,
  }

  // 前の列が閉じていると、前の版は何もできない。
  action landOld = all {
    queued.contains(1), not(retired), queued' = queued.exclude(Set(1)), oldLanded' = true,
    held' = held, upgrade' = upgrade, retired' = retired, calledWithdrawn' = calledWithdrawn,
  }

  // 新しい版が、枝の無い変更を列から外す。
  action settle = all {
    calledWithdrawn' = calledWithdrawn.union(held.exclude(queued)), held' = held.intersect(queued),
    queued' = queued, upgrade' = upgrade, oldLanded' = oldLanded, retired' = retired,
  }

  action retire = all {
    upgrade == Landed, retired' = true,
    queued' = queued, held' = held, upgrade' = upgrade, oldLanded' = oldLanded, calledWithdrawn' = calledWithdrawn,
  }

  action step = any { submitUpgrade, rejectUpgrade, landUpgrade, landOld, settle, retire }

  val landedIsNotWithdrawn = not(oldLanded and calledWithdrawn.contains(1))
  val trunkCanUseItsLine = retired implies upgrade == Landed
}

module numbers_only {
  import tbd_line_move(TAKE_OVER = false, RETIRE_FIRST = false).*
  run bothLandTest = init.then(submitUpgrade).then(landOld).then(settle).then(landUpgrade).then(retire)
    .expect(landedIsNotWithdrawn and trunkCanUseItsLine)
  run rejectedUpgradeTest = init.then(submitUpgrade).then(rejectUpgrade).then(landOld).expect(oldLanded)
  run closedForTheOldVersionTest = init.then(submitUpgrade).then(landUpgrade).then(retire).then(landOld).fail()
}

module take_over {
  import tbd_line_move(TAKE_OVER = true, RETIRE_FIRST = false).*
  run landedByTheOldVersionTest = init.then(submitUpgrade).then(landOld).then(settle).expect(not(landedIsNotWithdrawn))
}

module retire_first {
  import tbd_line_move(TAKE_OVER = false, RETIRE_FIRST = true).*
  run rejectedUpgradeTest = init.then(submitUpgrade).then(rejectUpgrade).then(landOld).fail()
}
