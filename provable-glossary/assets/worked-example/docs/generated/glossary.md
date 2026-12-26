<!-- 生成物。`just generate` が `Glossary/*.lean` から作る。手で編集しない。 -->

# 用語と主張

## 注文

### 用語

| 用語 | ID | 文脈 | 定義 | 定義依存 | 関連 |
|---|---|---|---|---|---|
| 顧客 | `customer` | sales | 商品を買う主体 |  | 注文 |
| 取引 | `transaction` | sales | 対価と引き換えに権利を渡す商業上の活動 |  |  |
| 注文 | `order` | sales | 顧客が商品を購入するために作成する取引 | 顧客, 取引 | 顧客 |
| 支払い | `payment` | sales | 顧客が注文の代金を払うこと | 顧客, 注文 |  |
| 与信 | `authorization` | sales | カード会社が注文の代金の枠を押さえること。期限があり、お金はまだ動かない | 支払い |  |
| 売上確定 | `capture` | sales | 与信した代金の請求を事業者が確定すること | 与信 |  |
| 発送 | `shipment` | sales | 注文の商品を顧客に送り出すこと | 顧客, 注文 |  |
| キャンセル | `cancellation` | sales | 注文を取りやめること | 注文 |  |
| 確定注文 | `confirmedOrder` | sales | 支払いが完了しており、かつ支払いが未完了の注文 (議論の例のまま) | 注文, 支払い |  |

### 主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 草稿の用語集 (注文と取引が互いを定義に使う) は定義依存が非循環である | 注文, 取引 | Lean (否定を証明): `Glossary.Broken.draft_is_cyclic` |
| 証明済み | 修正した用語集は、ID が一意で、参照先が存在し、定義依存が非循環である | 注文, 顧客, 取引 | Lean: `Glossary.Broken.repaired_wellFormed` |
| 証明済み | 確定注文は空である: どんな注文の型と支払いの意味でも、定義を満たす注文は存在しない | 確定注文 | Lean: `Glossary.EmptyConcept.confirmedOrder_empty` |
| 証明済み | 到達できるどの状態でも、発送かキャンセルができるか、終端である (議論が挙げた網羅性) | 注文, 発送, キャンセル | Quint + TLC 全状態: `Spec/order_coverage.qnt` `order_coverage.discussionCoverage` |
| 反例あり | 到達できるどの状態でも、すべての操作について許可か禁止かが決まっている | 注文, 支払い, 発送, キャンセル | Quint 反例: `Spec/order_coverage.qnt` `order_coverage.everyOpDecided` |
| 未決定 | 支払い済みで発送前の注文はキャンセルできるか | 注文, 支払い, キャンセル | 業務側への質問。空白を示す反例: `Spec/order_coverage.qnt` `order_coverage.paidCancelDecided` |
| 証明済み | 「支払い済み」を 1 つの述語にすると、与信の意味と売上確定の意味の両方には合わせられない | 支払い, 与信, 売上確定 | Lean: `Glossary.PaidStages.paid_is_not_one_notion` |
| 証明済み | 与信で発送し、発送と同時に売上を確定するなら、発送した注文の代金は回収できる | 注文, 与信, 売上確定, 発送 | Quint + TLC 全状態: `Spec/payment_stages.qnt` `capture_at_ship.shippedIsCollectible` |
| 反例あり | 与信で発送し、売上の確定を後に回しても、発送した注文の代金は回収できる | 注文, 与信, 売上確定, 発送 | Quint 反例: `Spec/payment_stages.qnt` `capture_after_ship.shippedIsCollectible` |
| 未決定 | 支払い済みの注文をもう一度支払えるか | 注文, 支払い | 業務側への質問。空白を示す反例: `Spec/order_coverage.qnt` `order_coverage.paidPayDecided` |

## 映画館のチケット販売

### 用語

| 用語 | ID | 文脈 | 定義 | 定義依存 | 関連 |
|---|---|---|---|---|---|
| 顧客 | `customer` | sales | チケットを買う、または買った主体 |  | 仮確保, 決済, 入場権 |
| 上映回 | `screening` | sales | ある作品を、ある日時に、あるスクリーンで上映する 1 回 |  |  |
| 座席 | `seat` | sales | 上映回の中で 1 人が座る場所 | 上映回 |  |
| 仮確保 | `seatHold` | sales | 顧客が決済を終えるまで、座席を他の顧客に売らないでおく取り置き | 顧客, 座席 |  |
| 決済 | `payment` | payment | 顧客が外部の決済サービスを通じて代金を支払うこと。結果は成功・失敗・不明のどれか | 顧客 |  |
| 返金 | `refund` | payment | 成功した決済の代金を顧客に戻すこと | 決済 |  |
| 入場権 | `admission` | ticketing | 顧客が、ある上映回のある座席で鑑賞できる権利 (チケット) | 顧客, 座席 |  |
| 販売経路 | `salesChannel` | operations | 仮確保・決済開始・発券を受け付ける入口 |  |  |
| 通常メンテナンス | `plannedMaintenance` | operations | 新しい仮確保を止め、処理中の取引が片付いてから販売経路を止める作業 | 販売経路 |  |
| 脆弱性 | `vulnerability` | operations | 悪用されると取引や入場権の信頼性を損なう欠陥 |  |  |
| 緊急メンテナンス | `emergencyMaintenance` | operations | 脆弱性を検知して、処理中の取引を待たずに自動で販売経路を止めること | 脆弱性, 販売経路 |  |
| 停止指令 | `cutoffOrder` | operations | 緊急メンテナンスで販売経路を止めると決めた時点。経路はまだ動いている | 緊急メンテナンス |  |
| 遮断完了 | `cutoffApplied` | operations | すべての販売経路が実際に止まった時点 | 停止指令 |  |
| 販売成立 | `saleEstablished` | sales | 未決定: 決済が成功した時点か、入場権を発行した時点か | 決済, 入場権 |  |
| 決済済み・発券保留取引 | `paidPendingIssuance` | sales | 決済は成功したが入場権がまだない取引。仮確保を保ったまま、発券か返金で解決する | 決済, 入場権, 仮確保, 返金 |  |
| 振替 | `rebooking` | sales | 中止になった上映回の入場権を、別の上映回の入場権に替えること | 入場権, 上映回 |  |
| 保護対象 | `protectedCustomer` | sales | 映画館側の事情で上映回が中止になった既存購入者 | 顧客, 入場権, 上映回 |  |
| 回復可能性 | `recoverability` | sales | いまの割当てを延長して、保護対象の全員を振り替えられること | 振替, 保護対象 |  |
| 回復可能性の喪失 | `recoverabilityLoss` | sales | 有効な確定によって回復可能性が失われること | 回復可能性 |  |
| 公平性 | `fairness` | sales | 未決定: 顧客の希望が衝突したとき、誰を優先するかの方針 | 顧客 |  |
| 上映中止 | `screeningCancellation` | operations | 設備故障など映画館側の事情で、上映回を取りやめること | 上映回 |  |
| 履行義務 | `obligation` | sales | 入場権を発行した顧客に対して、鑑賞させるか、振替か返金で埋め合わせる義務 | 入場権, 顧客, 振替, 返金 |  |
| 解決責任者 | `resolutionOwner` | operations | 未解決の履行義務を、解決するまで引き受ける文脈 | 履行義務 |  |
| 権限 | `authority` | operations | ある解決の操作を実行してよいという許可。返金の権限は決済の文脈だけが持つ | 履行義務, 返金 |  |
| 引き継ぎ | `handoff` | operations | 解決責任者が、権限を持つ別の文脈に履行義務を渡すこと | 解決責任者, 権限 |  |
| 進行可能性 | `progressability` | operations | 未解決の履行義務に、責任者が実行できる解決の道が残っていること | 履行義務, 解決責任者, 権限 |  |
| 履行期限 | `fulfillmentDeadline` | sales | それを過ぎると顧客の目的が果たせなくなる時刻。上映開始 | 履行義務, 上映回 |  |
| 目的の喪失 | `goalLoss` | sales | 履行期限を過ぎて、顧客が観られなかったこと。返金で解決しても残る | 履行期限 |  |
| 窓口発券 | `boxOfficeIssue` | ticketing | 販売経路を通さずに入場権を発行すること | 入場権, 販売経路 |  |
| 方針で決まる判断 | `determinedDecision` | sales | 採用した方針のもとで、最善の割当てがどれも同じ顧客に席を渡す判断。システムが自分で実行できる | 公平性, 回復可能性 |  |
| 人への委譲 | `escalation` | operations | 方針で決まらない判断を、権限を持つ人に渡すこと | 方針で決まる判断, 権限 |  |
| 失効した入場権 | `voidedAdmission` | ticketing | 返金などで終わった入場権。持っていた印をすべて消してあり、二度と有効に戻らない | 入場権, 返金 |  |

### 主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 素朴な設計 (発券は支払い済みかどうかだけを見る) で、同じ座席の入場権は高々 1 つ | 入場権, 座席, 緊急メンテナンス | Quint 反例: `Spec/emergency_sale.qnt` `v0_naive.seatExclusive` |
| 反例あり | 発券時に仮確保を確かめる設計で、支払い済み・未発券の取引は座席を保ったまま追跡されている | 決済, 入場権, 仮確保 | Quint 反例: `Spec/emergency_sale.qnt` `v1_guarded.paidIsTracked` |
| 証明済み | 決済済み・発券保留取引を入れた設計で、座席の排他性・決済後の取引保全・遮断完了後に発券なし・通常メンテナンス中に未解決の決済なし、がすべて成り立つ | 決済済み・発券保留取引, 入場権, 座席, 通常メンテナンス, 遮断完了 | Quint + TLC 全状態: `Spec/emergency_sale.qnt` `v2_pending_issuance.Safety` |
| 未決定 | 販売成立は決済成功の時点か、発券の時点か。決済成功とするなら、遮断完了後にも販売が成立する | 販売成立, 遮断完了, 決済 | 業務側への質問。空白を示す反例: `Spec/emergency_sale.qnt` `v2_pending_issuance.noPaymentWhileBlocked` |
| 未決定 | 遮断中に返金してよいか (モデルは許している) | 返金, 遮断完了, 決済済み・発券保留取引 | 業務側への質問。モデルで示せない理由: 決済の競合のモデル (Spec/emergency_sale.qnt) は遮断中の返金を許している。許すか禁じるかで性質は破れないので、どちらが正しいかを示す反例はない |
| 未決定 | 緊急メンテナンスが上映開始まで続いたとき、発券保留取引をどう解決するか (時間はモデルの外) | 決済済み・発券保留取引, 上映回, 緊急メンテナンス | 業務側への質問。モデルで示せない理由: 決済の競合のモデルは時刻を持たない。期限のモデル (Spec/deadline.qnt) は解決の手段ごとの帰結を示すが、どれを選ぶかは業務の方針である |
| 未決定 | 緊急メンテナンスの前に発行した入場権は、脆弱性の影響を調べ終えるまで有効か (モデルの外) | 入場権, 脆弱性 | 業務側への質問。モデルで示せない理由: 脆弱性の影響の調査と、発行済みの入場権の有効性は、どの検査モデルにも状態として書いていない |
| 未決定 | 販売の文脈と決済の文脈が定義の上で互いに依存している。顧客をどの文脈が持つか | 顧客, 決済, 仮確保 | 業務側への質問。モデルで示せない理由: 用語集の定義依存 (Lean) から出た問いで、状態遷移の反例ではない。文脈の分け方は設計と組織の判断である |
| 証明済み | 4 人全員の希望を満たす割当ては存在しない | 振替, 顧客, 座席 | Lean: `Glossary.Fairness.not_all_four` |
| 証明済み | 保護対象の A・B・C は全員振り替えられる | 振替, 保護対象 | Lean: `Glossary.Fairness.abc_possible` |
| 証明済み | A・B・C を全員振り替えるなら、C は必ず 16:00 になる | 回復可能性 | Lean: `Glossary.Fairness.c_must_take_16` |
| 証明済み | C が 13:00 の席を取ると、A と B の両方は振り替えられない | 回復可能性の喪失 | Lean: `Glossary.Fairness.c_at_13_costs` |
| 証明済み | 新規購入の D に席を渡すと、A・B・C の全員は振り替えられない | 回復可能性の喪失, 保護対象 | Lean: `Glossary.Fairness.d_served_costs_protected` |
| 反例あり | 先着順で、確定した割当ては回復可能性を保つ | 回復可能性, 公平性 | Quint 反例: `Spec/rebooking.qnt` `fcfs.noAvoidableLoss` |
| 証明済み | 回復可能性を守る方針で、席の排他性と回復可能性が常に成り立つ | 回復可能性, 座席 | Quint + TLC 全状態: `Spec/rebooking.qnt` `preserving.Safety` |
| 証明済み | 回復可能性を守る方針で、振替がまだの保護対象には確定できる席が必ず残っている | 回復可能性, 保護対象 | Quint + TLC 全状態: `Spec/rebooking.qnt` `preserving.rescueNeverStuck` |
| 証明済み | 回復可能性を守る方針の代償: 新規購入の D は席を得られない | 公平性, 顧客 | Quint + TLC 全状態: `Spec/rebooking.qnt` `preserving.dNeverServed` |
| 未決定 | 公平性としてどの方針を採るか (先着順, 既存購入者優先, 最大履行人数, 選択肢の少ない顧客優先) | 公平性 | 業務側への質問。空白を示す反例: `Spec/rebooking.qnt` `fcfs.noAvoidableLoss` |
| 未決定 | 取引の確認が終わっていない保護対象のために、席を保留するか (モデルの外) | 公平性, 保護対象, 決済 | 業務側への質問。モデルで示せない理由: 振替のモデル (Spec/rebooking.qnt) は、取引の確認の途中という状態を持たない |
| 未決定 | 割当ての優先順位を決め、変える権限は誰にあるか | 公平性 | 業務側への質問。モデルで示せない理由: 権限の割り当ては組織の決めごとで、どの検査モデルの状態にもない |
| 反例あり | 購入完了を終点とみなす設計で、中止になった上映回の入場権は履行義務として数えられている | 履行義務, 上映中止, 入場権 | Quint 反例: `Spec/obligation.qnt` `ob0_no_obligation.cancelledIsOwed` |
| 反例あり | 履行義務を作るだけの設計で、未解決の履行義務には解決責任者がいる | 履行義務, 解決責任者 | Quint 反例: `Spec/obligation.qnt` `ob1_no_owner.owedHasOwner` |
| 反例あり | 責任者を割り当てるだけの設計で、未解決の履行義務には責任者が実行できる解決の道がある | 解決責任者, 権限, 進行可能性 | Quint 反例: `Spec/obligation.qnt` `ob2_no_authority.owedCanProgress` |
| 証明済み | 引き継ぎを入れた設計で、中止の入場権は履行義務になり、責任者がいて、解決の道がある | 履行義務, 解決責任者, 権限, 引き継ぎ, 進行可能性 | Quint + TLC 全状態: `Spec/obligation.qnt` `ob3_handoff.Safety` |
| 証明済み | 未解決の状態から必ず残量の減る一歩を踏めるなら、どの状態からも解決済みに到達できる (状態と操作が何であっても) | 進行可能性, 履行義務 | Lean: `Glossary.Progress.resolvable` |
| 反例あり | 引き継ぎを入れた設計で、解決の操作が公平に実行されるなら、履行義務はいつか必ず解決する | 履行義務, 引き継ぎ, 緊急メンテナンス | Quint + TLC 反例: `Spec/obligation.qnt` `ob3_handoff.Liveness` |
| 証明済み | 同じ設計で、さらに復旧がいつか必ず来るなら、履行義務はいつか必ず解決する | 履行義務, 引き継ぎ, 緊急メンテナンス | Quint + TLC 全状態: `Spec/obligation.qnt` `ob3_handoff.LivenessGivenRecovery` |
| 未決定 | 緊急メンテナンスが終わらないとき、空席があっても販売は履行義務を決済に引き継げるか | 引き継ぎ, 緊急メンテナンス, 振替 | 業務側への質問。空白を示す反例: `Spec/obligation.qnt` `ob3_handoff.Liveness` |
| 証明済み | オンライン発券だけの設計でも、未解決の取引には常に先へ進む道がある (最終的な解決) | 決済済み・発券保留取引, 進行可能性 | Quint + TLC 全状態: `Spec/deadline.qnt` `online_only.owedCanProgress` |
| 反例あり | オンライン発券だけの設計で、履行期限を過ぎて観られなかった顧客はいない | 履行期限, 目的の喪失, 緊急メンテナンス | Quint 反例: `Spec/deadline.qnt` `online_only.goalNotLostToTime` |
| 証明済み | 窓口発券を認める設計で、システムが最後の機会を見送らないなら、履行期限を過ぎて観られなかった顧客はいない | 窓口発券, 履行期限, 目的の喪失 | Quint + TLC 全状態: `Spec/deadline.qnt` `box_office.goalNotLostToTime` |
| 反例あり | 窓口発券を認める設計で、遮断完了後に発券は起きない | 窓口発券, 遮断完了, 入場権 | Quint 反例: `Spec/deadline.qnt` `box_office.noTicketWhileBlocked` |
| 証明済み | 「遮断中は発券しない」「履行期限までに発券する」「遮断が履行期限まで続く」は同時に成り立たない | 遮断完了, 履行期限, 緊急メンテナンス | Lean: `Glossary.Deadline.rules_conflict` |
| 未決定 | 緊急メンテナンス中の窓口発券を認めるか。認めなければ顧客の目的を守れず、認めれば遮断中に発券が起きる | 窓口発券, 緊急メンテナンス, 目的の喪失 | 業務側への質問。空白を示す反例: `Spec/deadline.qnt` `online_only.goalNotLostToTime`, `Spec/deadline.qnt` `box_office.noTicketWhileBlocked` |
| 証明済み | 席が足りる場面 (13:00 に 2 席) では、誰が席を得るかは方針だけで決まる | 方針で決まる判断, 保護対象 | Lean: `Glossary.Autonomy.enough_determined` |
| 証明済み | 席が足りない場面 (13:00 に 1 席) では、誰が席を得るかは方針で決まらない | 方針で決まる判断, 人への委譲 | Lean: `Glossary.Autonomy.short_not_determined` |
| 証明済み | 席が足りる場面で、システムは方針で決まらない選択を 1 つもしない | 方針で決まる判断 | Quint + TLC 全状態: `Spec/autonomy.qnt` `enough_auto.noArbitraryChoice` |
| 証明済み | 席が足りる場面で、人に決定を求めることはない | 人への委譲 | Quint + TLC 全状態: `Spec/autonomy.qnt` `enough_escalate.humanNeverAsked` |
| 反例あり | 席が足りない場面で、人に委ねない設計のシステムは、方針で決まらない選択をしない | 方針で決まる判断, 公平性 | Quint 反例: `Spec/autonomy.qnt` `short_auto.noArbitraryChoice` |
| 証明済み | 席が足りない場面で、人に委ねる設計は、席の排他性と方針を保ち、行き詰まらない | 人への委譲, 方針で決まる判断, 座席 | Quint + TLC 全状態: `Spec/autonomy.qnt` `short_escalate.Safety` |
| 証明済み | 同じ設計で、システムは方針で決まらない選択を自分ではしない | 人への委譲, 方針で決まる判断 | Quint + TLC 全状態: `Spec/autonomy.qnt` `short_escalate.noArbitraryChoice` |
| 反例あり | 席が足りない場面で、人に決定を求めずに済む | 人への委譲 | Quint 反例: `Spec/autonomy.qnt` `short_escalate.humanNeverAsked` |
| 証明済み | 席が足りない場面でも、新規購入の D を断ることは方針だけで決まる | 方針で決まる判断, 顧客 | Quint + TLC 全状態: `Spec/autonomy.qnt` `short_escalate.dNeverServed` |
| 未決定 | 方針で決まらない選択 (A か B か) を誰が決めるか。あるいは、方針に順位付けの規則を足すか | 人への委譲, 権限, 公平性 | 業務側への質問。空白を示す反例: `Spec/autonomy.qnt` `short_escalate.humanNeverAsked` |
| 証明済み | 停止時の規則の案では、流出した情報だけで入場する人はなく、決済済みで開始時刻に来た購入者は断られず、入場も返金もされない取引は残らない | 入場権, 決済済み・発券保留取引, 窓口発券, 返金, 緊急メンテナンス | Quint + TLC 全状態: `Spec/outage_policy.qnt` `draft.Safety` |
| 反例あり | 公表された案内を単純化した扱い (券は有効のまま、氏名を告げれば通す) で、流出した情報だけで入場する人はいない | 入場権, 脆弱性 | Quint 反例: `Spec/outage_policy.qnt` `as_reported.noImpostor` |
| 反例あり | 案から「会場は購入者の一覧で決済済みの客を通す」を外しても、決済済みで開始時刻に来た購入者は断られない | 窓口発券, 決済済み・発券保留取引 | Quint 反例: `Spec/outage_policy.qnt` `without_venue_issue.noLockout` |
| 反例あり | 案から「流出後は本人確認に切り替える」を外しても、流出した情報だけで入場する人はいない | 入場権, 脆弱性 | Quint 反例: `Spec/outage_policy.qnt` `without_identity_check.noImpostor` |
| 反例あり | 案に「氏名を告げるだけの客を通す」を足しても、流出した情報だけで入場する人はいない | 入場権, 脆弱性 | Quint 反例: `Spec/outage_policy.qnt` `with_name_only.noImpostor` |
| 反例あり | 案から「入場できなかった決済済みの客に申し出なしで返金する」を外しても、入場も返金もされない取引は残らない | 返金, 決済済み・発券保留取引 | Quint 反例: `Spec/outage_policy.qnt` `without_auto_refund.noLimbo` |
| 証明済み | 流出した券をすべて無効にすれば、流出した情報だけで入場する人はいない | 入場権, 脆弱性 | Quint + TLC 全状態: `Spec/outage_policy.qnt` `invalidate_all.noImpostor` |
| 反例あり | 流出した券をすべて無効にしても、決済済みで開始時刻に来た購入者は断られない | 入場権, 脆弱性 | Quint 反例: `Spec/outage_policy.qnt` `invalidate_all.noLockout` |
| 反例あり | 有効かどうかを座席の販売済みの印で決め、返金ではその印だけを消す設計で、返金済みの入場権では入場できない | 入場権, 返金, 座席 | Quint 反例: `Spec/reissue.qnt` `r0_seat_marker.noRevival` |
| 反例あり | 返金で券を失効にし、再販では同じ番号の記録を使い回して状態だけを有効に戻す設計で、返金済みの入場権では入場できない | 入場権, 返金 | Quint 反例: `Spec/reissue.qnt` `r1_reused_record.noRevival` |
| 反例あり | 同じ設計で、発行したばかりの入場権は、前の持ち主が残した印を持たない | 入場権, 返金 | Quint 反例: `Spec/reissue.qnt` `r1_reused_record.cleanStart` |
| 証明済み | 返金で記録の中身をすべて消して失効にし、失効した番号は二度と使わず、再販では新しい番号の記録にすべての欄を設定する設計で、返金済みの入場権では入場できず、発行したばかりの入場権は前の持ち主の印を持たない | 失効した入場権, 入場権, 返金, 座席 | Quint + TLC 全状態: `Spec/reissue.qnt` `r2_closed_for_good.Safety` |

## TBD のコミット列

### 用語

| 用語 | ID | 文脈 | 定義 | 定義依存 | 関連 |
|---|---|---|---|---|---|
| trunk | `trunk` | queue | 変更を入れる先のブランチ (main)。同時に 1 つの変更しか進められない。 |  |  |
| 変更 | `change` | queue | tbd land で出す、ひと続きのコミット。先頭の SHA で表す。 | trunk |  |
| 変更番号 | `changeNumber` | queue | 変更が最初に列へ入った順の番号。積み直して SHA が変わっても、番号は変わらない。出した人が中身を直して出し直すと、新しい番号になる。 | 変更 |  |
| 列 | `line` | queue | 順番待ち、検査中、反映待ちの変更の並び。承認待ちと結果なしの変更は、残っていても、ほかの変更を待たせない。 | 変更 | 変更番号 |
| 検査の結果 | `checkResult` | queue | 1 つの SHA を、その時の trunk に対して検査した合否。遅れて届くことがある。 | 変更, trunk |  |
| 追い越し | `stale` | queue | 検査の後に trunk が進み、その結果では反映できなくなること。 | 検査の結果, trunk | 積み直し |
| 承認できる人 | `approver` | queue | GitHub の役割 (role_name) が admin か maintain の人。承認のほか、凍結と指定もできる。GitHub App を通したコメントは、本人のアカウントでも、その人が書いたと数えない。 |  |  |
| 承認 | `approval` | queue | 承認できる人が、trunk に入れてよい SHA を 40 桁で issue に書くこと。書いた時から 24 時間使える。先頭だけの SHA と、書き直したコメントは使えない。 | 変更, 承認できる人 |  |
| 署名済みコミット必須 | `signedCommits` | queue | 人が作ったコミットは、署名が無ければ trunk に入れない設定。job は人の署名を付けられないので、変更を積み直さずに差し戻す。見るのは署名の有無だけで、誰の署名かは見ない。言葉は GitHub の規則に合わせた。 | trunk | 積み直し, 差し戻し |
| 待つ理由 | `waitReason` | queue | tbd-verify が合格でも不合格でもなく終わる時に記録する、足りないもの。検査の結果か、承認。 | 検査の結果, 承認 |  |
| 反映 | `landing` | queue | 検査の結果と承認がそろった SHA へ、trunk を fast-forward すること。 | 検査の結果, 承認, trunk |  |
| 取り下げ | `withdrawal` | queue | 反映の前に変更をやめること。tbd withdraw で列に印を付けるか、queue の枝を消す。印を付けた端末か、次に動く job が、列から外す。 | 変更, 反映, 列 |  |
| merge train | `mergeTrain` | queue | 先に入った変更の上に積んで、同時に検査する変更の並び。下の変更が抜けたら、上の変更は積み直して検査し直す。言葉は GitLab に合わせた。 | 変更, 列, 検査の結果 | 追い越し, 積み直し |
| 積み直し | `restack` | queue | trunk か、下に積んだ変更が変わった時に、job が変更のコミットを新しい下の上に作り直すこと。SHA が変わり、検査はやり直しになる。言葉は Graphite の restack に合わせた。 | merge train, trunk |  |
| 差し戻し | `returnToAuthor` | queue | 衝突などで積み直せない変更を列から外し、理由を付けて、出した人に返すこと。入れるなら、出した人がもう一度出す。番号と理由の記録は、出し直すか、取り下げるか、30 日たつまで、列に残る。 | 積み直し, 列 | 取り下げ |
| sticky approval | `stickyApproval` | queue | rebase で SHA が変わっても、中身が同じコミットになら使える承認。言葉は Gerrit に合わせた。 | 承認, 追い越し |  |
| 赤 | `trunkRed` | incident | trunk-red の issue が開いている間、直しのほかは検査に合格させないこと。直しは、revert か、その issue を参照するコミットだけの変更。 | trunk, 変更 | 検査の結果 |
| 凍結 | `freeze` | incident | 障害の間、指定した SHA のほかは反映しないこと。承認できる人が宣言し、列に書いた時に始まり、終わる。 | 反映, 列, 承認できる人 | 指定 |
| 特急 | `urgent` | incident | 障害を直すため、凍結中に列の順番によらず反映する変更。検査と承認は省かない。 | 凍結, 列 |  |
| 指定 | `designation` | incident | 承認できる人が、凍結中に反映してよい SHA を 1 つ、40 桁で名指しすること。先頭だけの SHA は使えない。その凍結が終われば効かなくなる。 | 凍結, 特急, 承認できる人 |  |

### 主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 列の順番を見ずに反映しても、承認が要らない変更は、列に入った順に反映される | 変更, 列, 反映 | Quint 反例: `Spec/tbd_order.qnt` `today.firstInFirstOut` |
| 反例あり | 出し直しを 3 回で打ち切っても、合格する変更は、何度追い越されても諦められない | 変更, 追い越し | Quint 反例: `Spec/tbd_order.qnt` `today.nobodyGivesUp` |
| 証明済み | 先に入った変更が列にいる間は後の変更を反映しないなら、承認が要らない変更は、列に入った順に反映される | 変更番号, 列, 反映 | Quint + TLC 全状態: `Spec/tbd_order.qnt` `ordered.firstInFirstOut` |
| 反例あり | 出し直すたびに SHA ごとの承認を取り直しても、追い越されて無駄になる承認は 3 件までである | 承認, 追い越し, 列 | Quint 反例: `Spec/tbd_order.qnt` `ordered.atMostThreeWasted` |
| 反例あり | GitHub が古い形で返す権限 (permission) だけを読んでも、承認できる人を見分けられる | 承認できる人, 承認 | Lean (否定を証明): `Glossary.Tbd.permission_hides_the_approver` |
| 反例あり | コメントを書いたアカウントだけを読んでも、人が書いた承認や指定を、クラウドの agent が書いた物と見分けられる | 承認できる人, 承認, 指定 | Lean (否定を証明): `Glossary.Tbd.account_hides_the_agent` |
| 反例あり | 承認で run をやり直す時にだけ queue の枝を確かめても、取り下げた変更は反映されない | 取り下げ, 反映 | Quint 反例: `Spec/tbd_withdraw.qnt` `asked_on_restart.withdrawnNeverLands` |
| 反例あり | land の job が queue の枝を見てから trunk を進めるなら、取り下げた変更は反映されない | 取り下げ, 反映 | Quint 反例: `Spec/tbd_withdraw.qnt` `look_then_push.withdrawnNeverLands` |
| 証明済み | trunk を進める push で queue の枝も一緒に消し、枝が無ければ両方とも断られるなら、人が run をやり直しても、取り下げた変更は反映されない | 取り下げ, 反映 | Quint + TLC 全状態: `Spec/tbd_withdraw.qnt` `with_entry.withdrawnNeverLands` |
| 反例あり | 上の変更の検査が通った時に、下の変更もまとめて反映しても、取り下げた変更は反映されない | merge train, 取り下げ, 反映 | Quint 反例: `Spec/tbd_merge_train.qnt` `land_together.withdrawnNeverLands` |
| 反例あり | 検査に落ちた変更を、下の変更の結果を待たずに不合格にしても、不合格になるのは、それ自身に問題がある変更だけである | merge train, 検査の結果 | Quint 反例: `Spec/tbd_merge_train.qnt` `fail_at_once.onlyBadIsRejected` |
| 反例あり | 検査を終えた run が、列の先頭を 1 つ反映して終わっても、検査に通った変更が列に取り残されることはない | merge train, 反映 | Quint 反例: `Spec/tbd_merge_train.qnt` `one_each.nobodyIsLeft` |
| 反例あり | 取り下げた変更を列に残したままにしても、上に積んだ変更が列に取り残されることはない | merge train, 取り下げ | Quint 反例: `Spec/tbd_merge_train.qnt` `withdrawn_stays.nobodyIsLeft` |
| 反例あり | 凍結を解いた job が列を見なくても、検査に通った変更が列に取り残されることはない | merge train, 凍結 | Quint 反例: `Spec/tbd_merge_train.qnt` `unfreeze_only.nobodyIsLeft` |
| 反例あり | 凍結中に、ほかの変更の上に積んだコミットを指定してそのまま反映しても、取り下げた変更は反映されない | merge train, 凍結, 指定, 取り下げ | Quint 反例: `Spec/tbd_merge_train.qnt` `designated_on_top.withdrawnNeverLands` |
| 反例あり | 積み直しを、変更を出した端末に任せても、端末がもう待っていない変更が取り残されることはない | merge train, 積み直し | Quint 反例: `Spec/tbd_merge_train.qnt` `terminals_restack.nobodyIsLeft` |
| 反例あり | 積み直した job だけが検査を起動しても、runner が落ちた時に、検査の無い変更が取り残されることはない | 積み直し, 検査の結果 | Quint 反例: `Spec/tbd_merge_train.qnt` `pusher_starts.nobodyIsLeft` |
| 反例あり | 凍結中に、反映を待つ変更の上に積まれた特急をそのままにしても、特急が取り残されることはない | merge train, 凍結, 特急 | Quint 反例: `Spec/tbd_merge_train.qnt` `urgent_stays.nobodyIsLeft` |
| 証明済み | 検査の終わり、凍結の解除、指定、取り下げで動く job が、列の先頭から順に 1 つずつ、できるだけ反映し、落ちた変更は先頭に来てから不合格にし、取り下げた変更は外し、下が変わった変更は積み直し、凍結中の特急と、一度でも指定された変更は trunk の真上に移し、検査の無い変更の検査はどの job も起動するなら、反映されるのは検査に合格して取り下げていない変更だけで、取り残される変更は無い | merge train, 反映, 取り下げ, 凍結, 積み直し | Quint + TLC 全状態: `Spec/tbd_merge_train.qnt` `merge_train.mergeTrainHolds` |
| 証明済み | runner が落ちても、落ちた run の終わりに動く job が、結果なしと書いて残りを片付け、人の操作で動いた job が落ちた時は人がやり直すなら、同じことが成り立つ | merge train, 反映 | Quint + TLC 全状態: `Spec/tbd_merge_train.qnt` `runner_dies.mergeTrainHolds` |
| 証明済み | 同じ規則なら、凍結が無い時、trunk が赤い時、GitHub が job の push を断った時、署名済みコミット必須の時を除けば、差し戻すのは衝突した変更だけで、1 つの変更を積み直す回数は、不合格、取り下げ、差し戻しで列から外れたか、結果なしで人を待ったほかの変更の数と、列を通らずに trunk が進んだ回数を足した数までである。自分が結果なしで人を待った変更は、もう 1 回増える | merge train, 積み直し, 差し戻し, 追い越し | Quint + TLC 全状態: `Spec/tbd_merge_train.qnt` `conflicts.mergeTrainHolds` |
| 反例あり | コミットの題名だけを見て承認を引き継いでも、反映されるのは、承認した人が見た中身だけである | sticky approval | Quint 反例: `Spec/tbd_sticky_approval.qnt` `title_only.onlyApprovedContentLands` |
| 反例あり | 承認されたコミットの親から後に同じ中身が入ったかを見なくても、1 つの承認で反映されるのは 1 回だけである | sticky approval, 反映 | Quint 反例: `Spec/tbd_sticky_approval.qnt` `used_again.oneLandingPerApproval` |
| 反例あり | 承認されたコミットの下にあったコミットを確かめなくても、それが抜けたまま反映されることはない | sticky approval, merge train | Quint 反例: `Spec/tbd_sticky_approval.qnt` `without_below.approvedAsSeen` |
| 反例あり | 期限を決めなくても、古い承認で反映されることはない | sticky approval | Quint 反例: `Spec/tbd_sticky_approval.qnt` `no_limit.approvalIsRecent` |
| 証明済み | 中身が同じで、承認されたコミットの親から後に同じ中身が入っておらず、下にあったコミットがすべて入り直し、承認から 24 時間以内の時にだけ引き継ぐなら、1 つの承認で反映されるのは、承認した人が見た中身のコミット 1 つだけである | sticky approval, 反映, merge train | Quint + TLC 全状態: `Spec/tbd_sticky_approval.qnt` `sticky.stickyApprovalHolds` |
| 反例あり | 足りないものを両方とも記録しても、結果と承認が届けば、run は必ずやり直される | 待つ理由, 検査の結果, 承認 | Quint 反例: `Spec/tbd_wait.qnt` `both_reasons.neverStuck` |
| 反例あり | run が終わった時に読み直さなくても、結果と承認が届けば、run は必ずやり直される | 待つ理由, 検査の結果, 承認 | Quint 反例: `Spec/tbd_wait.qnt` `no_reread.neverStuck` |
| 証明済み | 待つ理由を 1 つだけ記録し、run が終わった時にも読み直すなら、結果と承認が届いた run は待ったままにならない | 待つ理由, 検査の結果, 承認 | Quint + TLC 全状態: `Spec/tbd_wait.qnt` `one_reason.neverStuck` |
| 反例あり | 赤の印が読めない時に、赤でないとみなして検査を進めても、赤の間に合格するのは直しだけである | 赤, 検査の結果 | Quint 反例: `Spec/tbd_red.qnt` `unread_is_green.onlyFixesPassInRed` |
| 証明済み | 赤の印が読めない時は結果なしで終えるなら、赤の間に合格するのは直しだけである | 赤, 検査の結果 | Quint + TLC 全状態: `Spec/tbd_red.qnt` `unread_is_no_result.onlyFixesPassInRed` |
| 反例あり | 赤の印を検査の時にだけ読んでも、赤の間に反映されるのは直しだけである | 赤, 反映 | Quint 反例: `Spec/tbd_red.qnt` `unread_is_no_result.onlyFixesLandInRed` |
| 反例あり | 新しい版の列が、前の版が出した変更も引き継いでも、反映された変更を取り下げとみなすことはない | 列, 取り下げ, 反映 | Quint 反例: `Spec/tbd_line_move.qnt` `take_over.landedIsNotWithdrawn` |
| 反例あり | 新しい版が最初に列へ書く時に前の版の列を閉じても、trunk にある版の job は、いつも自分の列に書ける | 列, trunk | Quint 反例: `Spec/tbd_line_move.qnt` `retire_first.trunkCanUseItsLine` |
| 証明済み | 新しい版の列が番号と凍結だけを引き継ぐなら、反映された変更を取り下げとみなすことはない | 列, 取り下げ, 反映 | Quint + TLC 全状態: `Spec/tbd_line_move.qnt` `both_lines.landedIsNotWithdrawn` |
| 証明済み | trunk が新しい版になってから前の版の列を閉じるなら、trunk にある版の job は、いつも自分の列に書ける | 列, trunk | Quint + TLC 全状態: `Spec/tbd_line_move.qnt` `both_lines.trunkCanUseItsLine` |
| 反例あり | 新しい版が、最初に列へ書く時に凍結を写すだけでも、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う | 列, 凍結, trunk | Quint 反例: `Spec/tbd_line_move.qnt` `copy_once.newestCommandCounts` |
| 証明済み | 新しい版が両方の列を読み、新しい命令を知っているほうの凍結に従うなら、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う | 列, 凍結, trunk | Quint + TLC 全状態: `Spec/tbd_line_move.qnt` `both_lines.newestCommandCounts` |
| 反例あり | land の job が凍結を読んでから trunk を進めるなら、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 反映 | Quint 反例: `Spec/tbd_freeze.qnt` `read_then_push.onlyDesignatedLands` |
| 反例あり | 指定を SHA でなく変更に付けても、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 特急, 追い越し | Quint 反例: `Spec/tbd_freeze.qnt` `bound_to_change.onlyDesignatedLands` |
| 反例あり | 前の凍結での指定が次の凍結に残っても、凍結中に入るのは、その凍結で指定した SHA だけである | 凍結, 指定, 特急 | Quint 反例: `Spec/tbd_freeze.qnt` `designation_outlives_freeze.onlyDesignatedLands` |
| 反例あり | 凍結の状態が読めない時に、凍結していないとみなして進んでも、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 反映 | Quint 反例: `Spec/tbd_freeze.qnt` `unread_is_not_frozen.onlyDesignatedLands` |
| 証明済み | land の job が読んだ後に列が書かれたら反映が断られて読み直し、読めない時は反映せず、指定が SHA とその時の凍結に付くなら、特急が 2 件あっても、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 特急, 反映 | Quint + TLC 全状態: `Spec/tbd_freeze.qnt` `serialized.onlyDesignatedLands` |

## TBD の版

### 用語

| 用語 | ID | 文脈 | 定義 | 定義依存 | 関連 |
|---|---|---|---|---|---|
| リリース | `release` | version | tbd の 1 つの版。OS と CPU ごとの tbd と、それを固定する lock からなる。 |  |  |
| 外から取る物 | `external` | version | リポジトリで tbd が動くのに要るが、リリースには入っていない物。gh と actions/checkout。 | リリース |  |
| lock | `lock` | version | リポジトリが使うリリースとその tbd の sha256、外から取る物の版とハッシュを書いたファイル (.tbd/tbd.lock)。リリースが作り、人は直さない。 | リリース, 外から取る物 |  |
| 入口の script | `shim` | version | 同じ .tbd/ にある lock が示す tbd を取り、sha256 が合う時だけ動かす script (.tbd/bin/tbd)。 | lock |  |
| 雛形 | `template` | version | リリースがリポジトリに置くファイルの元。tbd の中にある。 | リリース | 入口の script |
| リポジトリ自身の変更 | `ownChange` | version | リポジトリのファイルが、使っているリリースの雛形と違うこと。 | 雛形 |  |
| drift | `drift` | version | リポジトリの部品が、lock が示すリリースと合わないこと。リポジトリに合わせて直してよい部品の違いは、数えるだけで不合格にしない。 | lock, 雛形 | リポジトリ自身の変更 |
| 競合 | `conflict` | version | リポジトリ自身の変更と新しい雛形を、道具だけでは合わせられないこと。人が決める。 | 雛形, リポジトリ自身の変更 |  |
| 版上げ | `upgrade` | version | 雛形と lock を、1 つの変更で別のリリースのものに替えること。リポジトリ自身の変更は残す。 | リリース, lock, 雛形, リポジトリ自身の変更 | 競合, drift |

### 主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 使っているリリースの雛形を取らなくても、リポジトリのファイルと新しい雛形を比べれば、リポジトリ自身の変更かどうかを見分けられる | 版上げ, リポジトリ自身の変更, 雛形 | Lean (否定を証明): `Glossary.TbdRelease.own_change_needs_the_old_template` |
| 証明済み | 使っているリリースの雛形、リポジトリのファイル、新しい雛形の 3 つを比べるなら、直していないファイルは新しい雛形になり、直したファイルは、そのまま残るか、両方の変更を合わせるか、競合になる | 版上げ, リポジトリ自身の変更, 雛形, 競合 | Lean: `Glossary.TbdRelease.keeps_own_change` |
| 反例あり | 知らない項目がある lock を断る tbd でも、項目が増えたリリースへ版上げできる | 版上げ, lock, リリース | Lean (否定を証明): `Glossary.TbdRelease.refusing_others_stops_the_upgrade` |
| 証明済み | 別のリリースの lock から、tbd を取って確かめるのに要る項目だけを読むなら、項目が増えたリリースの lock も読め、要る項目が欠けた lock は断る | 版上げ, lock, リリース | Lean: `Glossary.TbdRelease.reads_every_release` |
| 反例あり | リポジトリの workflow だけを lock の SHA にそろえて比べ、雛形に変更が無いファイルは書かなくても、lock と違う SHA は残らない | 版上げ, 外から取る物, lock | Lean (否定を証明): `Glossary.TbdRelease.unwritten_file_keeps_another_pin` |
| 反例あり | リポジトリの workflow だけを lock の SHA にそろえて比べても、リポジトリ自身の変更が無いファイルは、そのまま新しい雛形になる | 版上げ, 外から取る物, リポジトリ自身の変更, 雛形 | Lean (否定を証明): `Glossary.TbdRelease.aligning_ours_alone_looks_like_an_own_change` |
| 証明済み | 使っているリリースの雛形とリポジトリの workflow の両方を lock の SHA にそろえて比べ、そろえた内容を書くなら、lock と違う SHA は残らず、直していないファイルは新しい雛形になり、直したファイルは、そのまま残るか、両方の変更を合わせるか、競合になる | 版上げ, 外から取る物, リポジトリ自身の変更, 雛形, lock, 競合 | Lean: `Glossary.TbdRelease.aligning_both_leaves_one_pin` |
| 反例あり | lock の項目が増える版上げで、lock と入口の script を別の commit に分けても、順番を選べば、どの commit でも tbd は動く | 版上げ, lock, 入口の script | Lean (否定を証明): `Glossary.TbdRelease.no_order_keeps_every_commit_running` |
| 証明済み | lock と入口の script を 1 つの commit で替えるなら、lock の項目が増えても、どの commit でも tbd は動く | 版上げ, lock, 入口の script | Lean: `Glossary.TbdRelease.one_commit_keeps_running` |
| 反例あり | 入口の script が、いま居るフォルダの lock を読んでも、別のリリースを使う worktree で tbd は動く | lock, 入口の script, リリース | Lean (否定を証明): `Glossary.TbdRelease.reading_the_lock_here_stops_in_another_release` |
| 証明済み | 入口の script が、同じ .tbd/ にある lock を読むなら、どのフォルダに居て動かしても tbd は動く | lock, 入口の script, リリース | Lean: `Glossary.TbdRelease.reading_its_own_lock_runs_anywhere` |

