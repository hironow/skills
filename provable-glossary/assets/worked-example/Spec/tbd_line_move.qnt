// TBD の列の引っ越し
//
// 前の版は列を refs/tbd/line に、新しい版は branch の queue/line に置く。新しい版で最初に列へ書く時に、branch ができる。
// 変更 1 は、前の版が出した変更で、前の版の job が反映する。変更 2 は版上げで、新しい版が出す。不合格になることもある。
// 版上げが反映されるまで、trunk の job は前の版で動き、前の列に書く。版上げの後は、新しい版で動く。
// 新しい版の列は、自分が持つ変更の枝が queue に無いのを見ると、取り下げとみなす。
// 凍結の命令は、trunk にある版の job が、自分の列に書く。命令は番号で表し、奇数が凍結、偶数が解除。
// tbd は命令のコメントを 7 日の間は読み直すが、ここでは列だけを頼りにする。
//
// スイッチ:
//   TAKE_OVER     新しい列が、前の列にある変更も引き継ぐ。偽なら、番号と凍結だけを引き継ぐ
//   RETIRE_FIRST  branch を作る時に、前の列を閉じる。偽なら、trunk が新しい版になってから閉じる
//   READ_BOTH     新しい版が、前の列も読み、新しい命令を知っているほうに従う。偽なら、branch を作る時に 1 度写すだけ
module tbd_line_move {
  const TAKE_OVER: bool
  const RETIRE_FIRST: bool
  const READ_BOTH: bool

  type Upgrade = NotSubmitted | InQueue | Rejected | Landed

  // queue に枝がある変更と、新しい列が持つ変更。
  var queued: Set[int]
  var held: Set[int]
  var upgrade: Upgrade
  var oldLanded: bool
  var retired: bool
  var calledWithdrawn: Set[int]
  // 人が最後に書いた命令と、それぞれの列が知っている命令。
  var command: int
  var oldKnows: int
  var newKnows: int

  action commandsStay = all { command' = command, oldKnows' = oldKnows, newKnows' = newKnows }

  action init = all {
    queued' = Set(1), held' = Set(), upgrade' = NotSubmitted, oldLanded' = false, retired' = false, calledWithdrawn' = Set(),
    command' = 0, oldKnows' = 0, newKnows' = 0,
  }

  action submitUpgrade = all {
    Set(NotSubmitted, Rejected).contains(upgrade),
    held' = if (TAKE_OVER and upgrade == NotSubmitted) queued.union(Set(2)) else held.union(Set(2)),
    queued' = queued.union(Set(2)), upgrade' = InQueue, retired' = (retired or RETIRE_FIRST),
    oldLanded' = oldLanded, calledWithdrawn' = calledWithdrawn,
    command' = command, oldKnows' = oldKnows, newKnows' = if (upgrade == NotSubmitted) oldKnows else newKnows,
  }

  action rejectUpgrade = all {
    upgrade == InQueue, upgrade' = Rejected, queued' = queued.exclude(Set(2)), held' = held.exclude(Set(2)),
    oldLanded' = oldLanded, retired' = retired, calledWithdrawn' = calledWithdrawn,
    commandsStay,
  }

  action landUpgrade = all {
    upgrade == InQueue, upgrade' = Landed, queued' = queued.exclude(Set(2)), held' = held.exclude(Set(2)),
    oldLanded' = oldLanded, retired' = retired, calledWithdrawn' = calledWithdrawn,
    commandsStay,
  }

  // 前の列が閉じていると、前の版は何もできない。
  action landOld = all {
    queued.contains(1), not(retired), queued' = queued.exclude(Set(1)), oldLanded' = true,
    held' = held, upgrade' = upgrade, retired' = retired, calledWithdrawn' = calledWithdrawn,
    commandsStay,
  }

  // 新しい版が、枝の無い変更を列から外す。
  action settle = all {
    calledWithdrawn' = calledWithdrawn.union(held.exclude(queued)), held' = held.intersect(queued),
    queued' = queued, upgrade' = upgrade, oldLanded' = oldLanded, retired' = retired,
    commandsStay,
  }

  action retire = all {
    upgrade == Landed, retired' = true,
    queued' = queued, held' = held, upgrade' = upgrade, oldLanded' = oldLanded, calledWithdrawn' = calledWithdrawn,
    commandsStay,
  }

  action obey = all {
    command < 3, command' = command + 1,
    if (upgrade == Landed) all { newKnows' = command + 1, oldKnows' = oldKnows }
    else all { not(retired), oldKnows' = command + 1, newKnows' = newKnows },
    queued' = queued, held' = held, upgrade' = upgrade, oldLanded' = oldLanded, retired' = retired, calledWithdrawn' = calledWithdrawn,
  }

  action step = any { submitUpgrade, rejectUpgrade, landUpgrade, landOld, settle, retire, obey }

  val landedIsNotWithdrawn = not(oldLanded and calledWithdrawn.contains(1))
  val trunkCanUseItsLine = retired implies upgrade == Landed
  val newestCommandCounts = upgrade == Landed implies
    command == (if (READ_BOTH and oldKnows > newKnows) oldKnows else newKnows)
  val lineMoveHolds = landedIsNotWithdrawn and trunkCanUseItsLine and newestCommandCounts
}

module both_lines {
  import tbd_line_move(TAKE_OVER = false, RETIRE_FIRST = false, READ_BOTH = true).*
  run bothLandTest = init.then(submitUpgrade).then(landOld).then(settle).then(landUpgrade).then(retire).expect(lineMoveHolds)
  run rejectedUpgradeTest = init.then(submitUpgrade).then(rejectUpgrade).then(landOld).expect(oldLanded)
  run closedForTheOldVersionTest = init.then(submitUpgrade).then(landUpgrade).then(retire).then(landOld).fail()
  run frozenDuringTheUpgradeTest = init.then(submitUpgrade).then(obey).then(landUpgrade).then(retire)
    .expect(newestCommandCounts and command == 1).then(obey).expect(newestCommandCounts and command == 2)
}

module copy_once {
  import tbd_line_move(TAKE_OVER = false, RETIRE_FIRST = false, READ_BOTH = false).*
  run frozenBeforeTheUpgradeTest = init.then(obey).then(submitUpgrade).then(landUpgrade).expect(newestCommandCounts)
  run frozenDuringTheUpgradeTest = init.then(submitUpgrade).then(obey).then(landUpgrade).expect(not(newestCommandCounts))
}

module take_over {
  import tbd_line_move(TAKE_OVER = true, RETIRE_FIRST = false, READ_BOTH = true).*
  run landedByTheOldVersionTest = init.then(submitUpgrade).then(landOld).then(settle).expect(not(landedIsNotWithdrawn))
}

module retire_first {
  import tbd_line_move(TAKE_OVER = false, RETIRE_FIRST = true, READ_BOTH = true).*
  run rejectedUpgradeTest = init.then(submitUpgrade).then(rejectUpgrade).then(landOld).fail()
}
