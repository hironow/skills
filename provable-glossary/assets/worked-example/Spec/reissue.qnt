// 返金と再販: 終わった入場権が、あとで効いてしまわないか
//
// 範囲: 上映回 1 つ、座席 1 つ。元の購入者と、返金のあとで同じ座席を買う人の 2 人。
// 入場権は券の記録で表す。記録は番号 0 と 1 の 2 つ。元の購入者は番号 0 の券を持っている。
// 記録には、状態と、入場口で読み取った印がある。読み取り済みの券は入場口を通れない。
// 時間 (上映開始時刻) と決済は扱わない。
//
// 設計の変種を DESIGN で表す。
//   0  有効かどうかを、座席の「販売済み」の印で決める。返金はその印だけを消す
//   1  券の記録に状態を持たせる。返金は状態を「失効」にするだけで、ほかは消さない。
//      再販は同じ番号の記録を使い回し、状態だけを「有効」に戻す
//   2  返金は記録の中身をすべて消して「失効」にする。失効した番号は二度と使わない。
//      再販は新しい番号の記録を作り、すべての欄を設定する
module reissue {
  const DESIGN: int

  type Status = Unissued | Valid | Voided

  pure val OLD = 0
  pure val NONE = -1

  var seatSold: bool          // 座席の「販売済み」の印
  var status: int -> Status   // 券の記録の状態
  var scanned: int -> bool    // 券の記録の、入場口で読み取った印
  var refunded: bool          // 元の購入者は返金を受けた
  var newNumber: int          // 再販で買った人の券の番号。まだ買っていなければ NONE
  var revived: bool           // 返金を受けた元の購入者が入場した (履歴)
  var newAdmitted: bool       // 再販で買った人が入場した (履歴)
  var newRefused: bool        // 再販で買った人が、最初の提示で断られた (履歴)

  // 入場口の判定。
  def passes(n: int): bool =
    (if (DESIGN == 0) seatSold else status.get(n) == Valid) and not(scanned.get(n))

  // 再販で使う番号。設計 1 は元の番号を使い回す。
  pure val resaleNumber = if (DESIGN == 1) OLD else 1

  action init = all {
    seatSold' = true,
    status' = Map(0 -> Valid, 1 -> Unissued),
    scanned' = Map(0 -> false, 1 -> false),
    refunded' = false,
    newNumber' = NONE,
    revived' = false,
    newAdmitted' = false,
    newRefused' = false,
  }

  // 元の購入者が、返金の前に入場口を通る (ロビーに入る)。
  action oldScans = all {
    not(refunded), passes(OLD),
    scanned' = scanned.set(OLD, true),
    seatSold' = seatSold, status' = status, refunded' = refunded, newNumber' = newNumber,
    revived' = revived, newAdmitted' = newAdmitted, newRefused' = newRefused,
  }

  // 返金。入場権はここで終わる。
  action refund = all {
    not(refunded),
    refunded' = true,
    seatSold' = false,
    status' = (if (DESIGN == 0) status else status.set(OLD, Voided)),
    scanned' = (if (DESIGN == 2) scanned.set(OLD, false) else scanned),
    newNumber' = newNumber, revived' = revived, newAdmitted' = newAdmitted, newRefused' = newRefused,
  }

  // 再販。同じ座席の入場権を、別の人に発行する。
  action resale = all {
    refunded, newNumber == NONE, not(seatSold),
    seatSold' = true,
    newNumber' = resaleNumber,
    status' = status.set(resaleNumber, Valid),
    scanned' = (if (DESIGN == 2) scanned.set(resaleNumber, false) else scanned),
    refunded' = refunded, revived' = revived, newAdmitted' = newAdmitted, newRefused' = newRefused,
  }

  // 返金を受けた元の購入者が、手元の券で入場口を通る。
  action oldReturns = all {
    refunded, passes(OLD),
    revived' = true,
    scanned' = scanned.set(OLD, true),
    seatSold' = seatSold, status' = status, refunded' = refunded, newNumber' = newNumber,
    newAdmitted' = newAdmitted, newRefused' = newRefused,
  }

  // 再販で買った人が、発行されたばかりの券を初めて提示する。
  action newArrives = all {
    newNumber != NONE, not(newAdmitted), not(newRefused),
    newAdmitted' = passes(newNumber),
    newRefused' = not(passes(newNumber)),
    scanned' = (if (passes(newNumber)) scanned.set(newNumber, true) else scanned),
    seatSold' = seatSold, status' = status, refunded' = refunded, newNumber' = newNumber,
    revived' = revived,
  }

  action step = any { oldScans, refund, resale, oldReturns, newArrives }

  // 終わった入場権は、あとで効かない。
  val noRevival = not(revived)

  // 発行したばかりの入場権は、前の持ち主が残した印を持たない (だから最初の提示で断られない)。
  val cleanStart = not(newRefused)

  val Safety = noRevival and cleanStart
}

// 有効かどうかを座席の印で決める。再販で印が戻ると、返金済みの券がまた通る。
module r0_seat_marker {
  import reissue(DESIGN = 0).*

  // 返金の直後は、座席の印が消えているので通らない。
  run refusedUntilResaleTest =
    init.then(refund).then(oldReturns).fail()

  run revivalBySeatMarkerTest =
    init.then(refund).then(resale).then(oldReturns)
      .expect(not(noRevival))
}

// 券に状態を持たせたが、再販で同じ記録を使い回す。
module r1_reused_record {
  import reissue(DESIGN = 1).*

  // 返金の直後は、失効が効いている。
  run voidedUntilResaleTest =
    init.then(refund).then(oldReturns).fail()

  // 再販で状態が有効に戻り、元の購入者の券がまた通る。
  run revivalByReuseTest =
    init.then(refund).then(resale).then(oldReturns)
      .expect(not(noRevival))

  // 元の購入者が残した読み取りの印で、新しい購入者が断られる。
  run leftoverMarkRefusesBuyerTest =
    init.then(oldScans).then(refund).then(resale).then(newArrives)
      .expect(not(cleanStart) and not(newAdmitted))
}

// 返金ですべて消して失効にし、再販は新しい番号で、すべての欄を設定する。
module r2_closed_for_good {
  import reissue(DESIGN = 2).*

  // 直しが働くところ: 再販のあとも、返金済みの券は通らない。
  run voidedStaysVoidedTest =
    init.then(refund).then(resale).then(oldReturns).fail()

  // 直しが働くところ: 元の購入者が印を残していても、新しい購入者は通る。
  run buyerStartsCleanTest =
    init.then(oldScans).then(refund).then(resale).then(newArrives)
      .expect(newAdmitted and Safety)
}
