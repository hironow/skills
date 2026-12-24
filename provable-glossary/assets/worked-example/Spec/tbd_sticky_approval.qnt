// TBD の承認を、同じ内容の別の commit に引き継ぐ
//
// commit は、最初からその commit までの内容の並びで表す。並びが同じなら、同じ SHA である。
// 内容は、1 が承認の要らない変更、2 と 3 が承認の要る変更、-2 が 2 の revert である。2 と 3 は、題名が同じで中身が違う。
// chain の先頭から landed 個が trunk に入っている。残りは、列に積まれて検査を待つか、検査を通っている。
// 検査は、trunk より上の commit を下から順に見て、承認の要る commit のそれぞれに、使える承認があるかを調べる。
//
// スイッチ (承認を引き継ぐための規則。1 つでも false にすると、成り立たない性質が出る):
//   SAME_CONTENT  承認された commit と、中身が同じである。false なら、題名だけを見る
//   NOT_USED      承認された commit の親から後に、出し直した commit の下に、同じ中身の commit が入っていない
//   SEEN_BELOW    承認された commit の下にあった中身が、出し直した commit の下にも同じ数だけある。前から trunk にある分は数えない
//   IN_TIME       承認から 24 時間 (LIMIT) 以内である
module tbd_sticky_approval {
  const SAME_CONTENT: bool
  const NOT_USED: bool
  const SEEN_BELOW: bool
  const IN_TIME: bool

  type Approval = { commit: List[int], at: int }

  pure val MAX_CHAIN = 4
  pure val MAX_APPROVALS = 2
  pure val LIMIT = 1
  pure val Protected = Set(2, 3)

  var chain: List[int]
  var landed: int
  // 検査を通った commit の位置と、その時刻。
  var passed: Set[(int, int)]
  var approvals: Set[Approval]
  var now: int

  pure def count(l: List[int], c: int): int = l.indices().filter(k => l[k] == c).size()
  // small の中身が、同じ数だけ large にもある。
  pure def includes(large: List[int], small: List[int]): bool = small.indices().forall(k => count(small, small[k]) <= count(large, small[k]))
  pure def last(l: List[int]): int = l[l.length() - 1]
  pure def parent(l: List[int]): List[int] = l.slice(0, l.length() - 1)
  pure def sameTitle(c: int, d: int): bool = c == d or (Protected.contains(c) and Protected.contains(d))

  // a と b に共通する、最初の部分の長さ。
  pure def common(a: List[int], b: List[int]): int =
    0.to(MAX_CHAIN).filter(n => n <= a.length() and n <= b.length() and a.slice(0, n) == b.slice(0, n)).fold(0, (m, n) => if (n > m) n else m)

  // a に無くて b にある commit。git の a..b と同じ。
  pure def between(a: List[int], b: List[int]): List[int] = b.slice(common(a, b), b.length())

  val trunk = chain.slice(0, landed)

  // 承認 a を、commit b に使える。
  def usable(a: Approval, b: List[int]): bool = and {
    if (SAME_CONTENT) last(a.commit) == last(b) else sameTitle(last(a.commit), last(b)),
    NOT_USED implies count(between(parent(a.commit), parent(b)), last(b)) == 0,
    SEEN_BELOW implies includes(between(parent(a.commit), parent(b)), between(parent(b), parent(a.commit))),
    IN_TIME implies now - a.at <= LIMIT,
  }

  action init = all { chain' = [], landed' = 0, passed' = Set(), approvals' = Set(), now' = 0 }

  // 変更は、まだ入っていない時だけ出せる。revert は、入っている時だけ出せる。
  action submit(c: int): bool = all {
    chain.length() < MAX_CHAIN,
    val present = count(chain, 2) > count(chain, -2)
    if (c == -2) present else if (c == 2) not(present) else count(chain, c) == 0,
    chain' = chain.append(c), landed' = landed, passed' = passed, approvals' = approvals, now' = now,
  }

  // k 番目から上を、列から外す。rebase は、外してから出し直すことで表す。
  action drop(k: int): bool = all {
    landed <= k, k < chain.length(),
    chain' = chain.slice(0, k), passed' = passed.filter(p => p._1 < k), landed' = landed, approvals' = approvals, now' = now,
  }

  // 人は、列にある commit を見て承認する。
  action approve(k: int): bool = all {
    landed <= k, k < chain.length(), Protected.contains(chain[k]), approvals.size() < MAX_APPROVALS,
    approvals' = approvals.union(Set({ commit: chain.slice(0, k + 1), at: now })),
    chain' = chain, landed' = landed, passed' = passed, now' = now,
  }

  action check(k: int): bool = all {
    landed <= k, k < chain.length(), not(passed.exists(p => p._1 == k)),
    landed.to(k).forall(j => Protected.contains(chain[j]) implies approvals.exists(a => usable(a, chain.slice(0, j + 1)))),
    passed' = passed.union(Set((k, now))), chain' = chain, landed' = landed, approvals' = approvals, now' = now,
  }

  action land = all {
    passed.exists(p => p._1 == landed), landed' = landed + 1,
    chain' = chain, passed' = passed, approvals' = approvals, now' = now,
  }

  action wait = all { now <= LIMIT, now' = now + 1, chain' = chain, landed' = landed, passed' = passed, approvals' = approvals }

  action keep = all { now' = now, chain' = chain, landed' = landed, passed' = passed, approvals' = approvals }

  action step = any {
    nondet c = Set(1, 2, -2, 3).oneOf()
    submit(c),
    nondet k = 0.to(MAX_CHAIN - 1).oneOf()
    any { drop(k), approve(k), check(k) },
    land, wait, keep,
  }

  // 位置 p の commit を、承認 a で検査に通してよかった。seesAll は、a を書いた人が下に見た commit が、同じ数だけ下にあること。
  // isNew は、同じ中身の commit が先に入っていれば、a はその上に積まれた commit への承認であること。だから a は、その commit には使えない。
  def sameContent(a: Approval, p: int): bool = last(a.commit) == chain[p]
  def seesAll(a: Approval, p: int): bool = includes(chain.slice(0, p), parent(a.commit))
  def isNew(a: Approval, p: int): bool = 0.to(p - 1).forall(q => chain[q] == chain[p] implies common(parent(a.commit), chain) > q)

  // 検査に通った時に、使える承認があった。反映の時に見ると、その後に来た承認が、使い回しを隠す。
  def eachCheck(ok: (Approval, int, int) => bool): bool =
    passed.forall(p => Protected.contains(chain[p._1]) implies approvals.exists(a => ok(a, p._1, p._2)))

  val onlyApprovedContentLands = eachCheck((a, p, _) => sameContent(a, p))
  val oneLandingPerApproval = eachCheck((a, p, _) => sameContent(a, p) and isNew(a, p))
  val approvedAsSeen = eachCheck((a, p, _) => sameContent(a, p) and seesAll(a, p))
  val approvalIsRecent = eachCheck((a, p, at) => sameContent(a, p) and at - a.at <= LIMIT)

  // 1 つの承認が、4 つをすべて満たす。
  val stickyApprovalHolds = eachCheck((a, p, at) => sameContent(a, p) and isNew(a, p) and seesAll(a, p) and at - a.at <= LIMIT)
}

module sticky {
  import tbd_sticky_approval(SAME_CONTENT = true, NOT_USED = true, SEEN_BELOW = true, IN_TIME = true).*
  run rebasedChangeLandsTest = init.then(submit(2)).then(approve(0)).then(drop(0)).then(submit(1)).then(submit(2)).then(check(0)).then(land)
    .then(check(1)).then(land).expect(trunk == [1, 2] and approvals.size() == 1)
  run olderCopyBelowDoesNotCountTest = init.then(submit(2)).then(approve(0)).then(check(0)).then(land).then(submit(-2)).then(check(1)).then(land)
    .then(submit(2)).then(submit(3)).then(approve(3)).then(drop(2)).then(submit(3)).expect(not(approvals.exists(a => usable(a, chain))))
}

// 題名だけを見る。
module title_only {
  import tbd_sticky_approval(SAME_CONTENT = false, NOT_USED = true, SEEN_BELOW = true, IN_TIME = true).*
  run otherContentLandsTest = init.then(submit(2)).then(approve(0)).then(drop(0)).then(submit(3)).then(check(0)).then(land)
    .expect(not(onlyApprovedContentLands))
}

// revert された変更を、同じ承認でもう 1 度入れられる。変更、その revert、同じ変更を、1 度に出しても同じである。
module used_again {
  import tbd_sticky_approval(SAME_CONTENT = true, NOT_USED = false, SEEN_BELOW = true, IN_TIME = true).*
  run revertedChangeComesBackTest = init.then(submit(2)).then(approve(0)).then(check(0)).then(land).then(submit(-2)).then(check(1)).then(land)
    .then(submit(2)).then(check(2)).then(land).expect(not(oneLandingPerApproval))
  run sameChangeLandsTwiceTest = init.then(submit(2)).then(approve(0)).then(submit(-2)).then(submit(2)).then(check(0)).then(check(1)).then(check(2))
    .then(land).then(land).then(land).expect(not(oneLandingPerApproval))
}

// 承認した人が下に見た commit を、抜いて出せる。
module without_below {
  import tbd_sticky_approval(SAME_CONTENT = true, NOT_USED = true, SEEN_BELOW = false, IN_TIME = true).*
  run changeBelowIsLeftOutTest = init.then(submit(1)).then(submit(2)).then(approve(1)).then(drop(0)).then(submit(2)).then(check(0)).then(land)
    .expect(not(approvedAsSeen))
  run onlyAnOlderCopyIsBelowTest = init.then(submit(2)).then(approve(0)).then(check(0)).then(land).then(submit(-2)).then(check(1)).then(land)
    .then(submit(2)).then(submit(3)).then(approve(3)).then(drop(2)).then(submit(3)).then(check(2)).then(land).expect(not(approvedAsSeen))
}

// 承認に期限が無い。
module no_limit {
  import tbd_sticky_approval(SAME_CONTENT = true, NOT_USED = true, SEEN_BELOW = true, IN_TIME = false).*
  run oldApprovalLandsTest = init.then(submit(2)).then(approve(0)).then(wait).then(wait).then(check(0)).then(land).expect(not(approvalIsRecent))
}
