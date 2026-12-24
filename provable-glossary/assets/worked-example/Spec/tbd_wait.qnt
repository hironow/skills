// TBD の queue の run が待つ理由
//
// 変更は 1 件で、外部の検査の結果と人の承認の両方を要る。run は 2 つを 1 回だけ読み、少し後に終わる。
// 知らせ (結果か承認) は、いつでも 1 回だけ届く。run が終わる前に届いた知らせでは、run をやり直せない。
// 知らせでやり直すのは、その理由だけで待っている run に限る。別の理由で落ちた run を動かさないため。
//
// スイッチ:
//   ONE_REASON  待つ理由を 1 つだけ記録する (外部の結果が先)。偽なら、足りないものを両方とも記録する
//   REREAD      run が終わった時にも、結果と承認を読み直す
module tbd_wait {
  const ONE_REASON: bool
  const REREAD: bool

  type Reason = ExternalResult | Approval
  // reasons が空なら合格。
  type Run = Reading | Ending(Set[Reason]) | Ended(Set[Reason])

  var arrived: Set[Reason]
  var queueRun: Run
  // run の終わりを見て読み直す workflow が、まだ動いていない。
  var rereadDue: bool

  val missing = Set(ExternalResult, Approval).exclude(arrived)
  val recorded = if (ONE_REASON and missing.contains(ExternalResult)) Set(ExternalResult) else missing

  action init = all { arrived' = Set(), queueRun' = Reading, rereadDue' = false }

  action read = all {
    queueRun == Reading, queueRun' = Ending(recorded), arrived' = arrived, rereadDue' = rereadDue,
  }

  action finish = match queueRun {
    | Ending(reasons) => all { queueRun' = Ended(reasons), rereadDue' = REREAD, arrived' = arrived }
    | _ => all { false, queueRun' = queueRun, rereadDue' = rereadDue, arrived' = arrived }
  }

  action reread = all {
    rereadDue, rereadDue' = false, arrived' = arrived,
    queueRun' = if (arrived.exists(r => queueRun == Ended(Set(r)))) Reading else queueRun,
  }

  action arrives(reason: Reason): bool = all {
    not(arrived.contains(reason)), arrived' = arrived.union(Set(reason)), rereadDue' = rereadDue,
    queueRun' = if (queueRun == Ended(Set(reason))) Reading else queueRun,
  }

  action step = any {
    read, finish, reread, arrives(ExternalResult), arrives(Approval),
    all { arrived' = arrived, queueRun' = queueRun, rereadDue' = rereadDue },
  }

  // 結果も承認も届いたのに、待ったまま誰にも起こされない run は無い。
  val neverStuck = (missing == Set() and not(rereadDue)) implies match queueRun {
    | Ended(reasons) => reasons == Set()
    | _ => true
  }
}

module one_reason {
  import tbd_wait(ONE_REASON = true, REREAD = true).*
  run approvalBeforeResultTest = init.then(read).then(finish).then(reread).then(arrives(Approval))
    .then(arrives(ExternalResult)).then(read).then(finish).expect(queueRun == Ended(Set()))
}

module both_reasons {
  import tbd_wait(ONE_REASON = false, REREAD = true).*
  run bothArriveAndNothingRunsTest = init.then(read).then(finish).then(reread).then(arrives(Approval))
    .then(arrives(ExternalResult)).expect(not(neverStuck))
}

module no_reread {
  import tbd_wait(ONE_REASON = true, REREAD = false).*
  run resultArrivesWhileEndingTest = init.then(arrives(Approval)).then(read).then(arrives(ExternalResult)).then(finish)
    .expect(not(neverStuck))
}
