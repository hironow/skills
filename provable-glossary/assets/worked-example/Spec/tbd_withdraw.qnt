// TBD の queue からの取り下げ
//
// 変更は 1 件で、人の承認を要る。queue の枝を消すと取り下げになる。枝を消しても、動いている run は止まらない。
// 取り下げた後に同じ SHA を出し直すと、取り下げは無かったことになる。結果は SHA に付くので、前の run のまま続けてよい。
// 承認は 1 回だけ届き、待っている run を、枝がまだある時だけやり直す。人は、反映の前ならいつでも run をやり直せる。
// land の job は、枝を見る (look) ことと、trunk を進める (push) ことを、続けて別々に行う。
//
// スイッチ:
//   LOOK        land の job が、trunk を進める前に枝を見て、無ければやめる
//   WITH_ENTRY  trunk を進める push で、枝も一緒に消す。枝が無ければ push 全体が断られ、trunk も進まない
module tbd_withdraw {
  const LOOK: bool
  const WITH_ENTRY: bool

  type Run = Checking | AwaitingApproval | Passed | Landing | Ended

  // queue に枝がある。
  var entry: bool
  var queueRun: Run
  var approved: bool
  var landed: bool
  var withdrawn: bool

  action init = all { entry' = true, queueRun' = Checking, approved' = false, landed' = false, withdrawn' = false }

  action moveRun(dest: Run): bool = all {
    queueRun' = dest, entry' = entry, approved' = approved, landed' = landed, withdrawn' = withdrawn,
  }

  action withdraw = all {
    entry, not(landed), entry' = false, withdrawn' = true,
    queueRun' = queueRun, approved' = approved, landed' = landed,
  }

  action submitAgain = all {
    withdrawn, entry' = true, withdrawn' = false,
    queueRun' = queueRun, approved' = approved, landed' = landed,
  }

  action check = all { queueRun == Checking, moveRun(if (approved) Passed else AwaitingApproval) }

  action approve = all {
    not(approved), approved' = true, queueRun' = if (queueRun == AwaitingApproval and entry) Checking else queueRun,
    entry' = entry, landed' = landed, withdrawn' = withdrawn,
  }

  action personReruns = all { Set(AwaitingApproval, Ended).contains(queueRun), not(landed), moveRun(Checking) }

  action look = all { queueRun == Passed, moveRun(if (LOOK and not(entry)) Ended else Landing) }

  // WITH_ENTRY が偽なら、枝は反映の後に別に消す。その間のことは、取り下げに関係しないので入れていない。
  action push = all {
    queueRun == Landing, queueRun' = Ended, landed' = (entry or not(WITH_ENTRY)), entry' = false,
    approved' = approved, withdrawn' = withdrawn,
  }

  action step = any { withdraw, submitAgain, check, approve, personReruns, look, push, moveRun(queueRun) }

  val withdrawnNeverLands = not(withdrawn and landed)
}

// 承認でやり直す時だけ、枝を確かめる。
module asked_on_restart {
  import tbd_withdraw(LOOK = false, WITH_ENTRY = false).*
  run approvalDoesNotRestartTest = init.then(check).then(withdraw).then(approve).expect(queueRun == AwaitingApproval)
  run withdrawnDuringTheCheckTest = init.then(approve).then(withdraw).then(check).then(look).then(push)
    .expect(not(withdrawnNeverLands))
}

module look_then_push {
  import tbd_withdraw(LOOK = true, WITH_ENTRY = false).*
  run withdrawnAfterTheLookTest = init.then(approve).then(check).then(look).then(withdraw).then(push)
    .expect(not(withdrawnNeverLands))
}

module with_entry {
  import tbd_withdraw(LOOK = false, WITH_ENTRY = true).*
  run stillLandsTest = init.then(check).then(approve).then(check).then(look).then(push).expect(landed)
  run personRerunsAWithdrawnChangeTest = init.then(check).then(withdraw).then(approve).then(personReruns).then(check)
    .then(look).then(push).expect(not(landed))
  run submittedAgainTest = init.then(approve).then(withdraw).then(submitAgain).then(check).then(look).then(push)
    .expect(landed and withdrawnNeverLands)
}
