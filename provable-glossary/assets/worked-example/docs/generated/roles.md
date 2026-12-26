<!-- 生成物。`just generate` が `Glossary/*.lean` から作る。手で編集しない。 -->

# 役割と停止の場面

共通の役割を、各用語に付けた役割から一覧にする。停止の場面について各用語集が宣言したことも載せる。宣言は `just check` (stop-check) が確かめる。

## 注文

<!-- stop-scene: ok; in book 映画館のチケット販売 -->
<!-- roles-tagged: 2 -->

停止の場面: 次の用語集で検査モデルにした: 映画館のチケット販売

| 役割 | 用語 |
|---|---|
| 資源 (Resource) | なし |
| 仮確保 (Hold) | なし |
| 外部の確認 (External confirmation) | 支払い |
| 権利 (Entitlement) | 発送 |
| 停止 (Stop) | なし |
| 計画停止 (Planned stop) | なし |
| 期限 (Deadline) | なし |
| 代わりの経路 (Fallback channel) | なし |
| 供給の取り消し (Supply cancellation) | なし |
| 振替 (Reallocation) | なし |

## 映画館のチケット販売

<!-- stop-scene: ok; modelled -->
<!-- roles-tagged: 10 -->

停止の場面: 検査モデルにした。支える主張を下に載せる。

| 役割 | 用語 |
|---|---|
| 資源 (Resource) | 座席 |
| 仮確保 (Hold) | 仮確保 |
| 外部の確認 (External confirmation) | 決済 |
| 権利 (Entitlement) | 入場権 |
| 停止 (Stop) | 緊急メンテナンス |
| 計画停止 (Planned stop) | 通常メンテナンス |
| 期限 (Deadline) | 履行期限 |
| 代わりの経路 (Fallback channel) | 窓口発券 |
| 供給の取り消し (Supply cancellation) | 上映中止 |
| 振替 (Reallocation) | 振替 |

### 停止についての主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 素朴な設計 (発券は支払い済みかどうかだけを見る) で、同じ座席の入場権は高々 1 つ | 入場権, 座席, 緊急メンテナンス | Quint 反例: `Spec/emergency_sale.qnt` `v0_naive.seatExclusive` |
| 未決定 | 緊急メンテナンスが上映開始まで続いたとき、発券保留取引をどう解決するか (時間はモデルの外) | 決済済み・発券保留取引, 上映回, 緊急メンテナンス | 業務側への質問。モデルで示せない理由: 決済の競合のモデルは時刻を持たない。期限のモデル (Spec/deadline.qnt) は解決の手段ごとの帰結を示すが、どれを選ぶかは業務の方針である |
| 反例あり | 引き継ぎを入れた設計で、解決の操作が公平に実行されるなら、履行義務はいつか必ず解決する | 履行義務, 引き継ぎ, 緊急メンテナンス | Quint + TLC 反例: `Spec/obligation.qnt` `ob3_handoff.Liveness` |
| 証明済み | 同じ設計で、さらに復旧がいつか必ず来るなら、履行義務はいつか必ず解決する | 履行義務, 引き継ぎ, 緊急メンテナンス | Quint + TLC 全状態: `Spec/obligation.qnt` `ob3_handoff.LivenessGivenRecovery` |
| 未決定 | 緊急メンテナンスが終わらないとき、空席があっても販売は履行義務を決済に引き継げるか | 引き継ぎ, 緊急メンテナンス, 振替 | 業務側への質問。空白を示す反例: `Spec/obligation.qnt` `ob3_handoff.Liveness` |
| 反例あり | オンライン発券だけの設計で、履行期限を過ぎて観られなかった顧客はいない | 履行期限, 目的の喪失, 緊急メンテナンス | Quint 反例: `Spec/deadline.qnt` `online_only.goalNotLostToTime` |
| 証明済み | 「遮断中は発券しない」「履行期限までに発券する」「遮断が履行期限まで続く」は同時に成り立たない | 遮断完了, 履行期限, 緊急メンテナンス | Lean: `Glossary.Deadline.rules_conflict` |
| 未決定 | 緊急メンテナンス中の窓口発券を認めるか。認めなければ顧客の目的を守れず、認めれば遮断中に発券が起きる | 窓口発券, 緊急メンテナンス, 目的の喪失 | 業務側への質問。空白を示す反例: `Spec/deadline.qnt` `online_only.goalNotLostToTime`, `Spec/deadline.qnt` `box_office.noTicketWhileBlocked` |
| 証明済み | 停止時の規則の案では、流出した情報だけで入場する人はなく、決済済みで開始時刻に来た購入者は断られず、入場も返金もされない取引は残らない | 入場権, 決済済み・発券保留取引, 窓口発券, 返金, 緊急メンテナンス | Quint + TLC 全状態: `Spec/outage_policy.qnt` `draft.Safety` |

## TBD のコミット列

<!-- stop-scene: ok; modelled -->
<!-- roles-tagged: 5 -->

停止の場面: 検査モデルにした。支える主張を下に載せる。

| 役割 | 用語 |
|---|---|
| 資源 (Resource) | trunk |
| 仮確保 (Hold) | なし |
| 外部の確認 (External confirmation) | 検査の結果 |
| 権利 (Entitlement) | 反映 |
| 停止 (Stop) | 赤, 凍結 |
| 計画停止 (Planned stop) | なし |
| 期限 (Deadline) | なし |
| 代わりの経路 (Fallback channel) | 特急 |
| 供給の取り消し (Supply cancellation) | なし |
| 振替 (Reallocation) | なし |

### 停止についての主張

| 判定 | 主張 | 用語 | 証拠 |
|---|---|---|---|
| 反例あり | 凍結を解いた job が列を見なくても、検査に通った変更が列に取り残されることはない | merge train, 凍結 | Quint 反例: `Spec/tbd_merge_train.qnt` `unfreeze_only.nobodyIsLeft` |
| 反例あり | 凍結中に、ほかの変更の上に積んだコミットを指定してそのまま反映しても、取り下げた変更は反映されない | merge train, 凍結, 指定, 取り下げ | Quint 反例: `Spec/tbd_merge_train.qnt` `designated_on_top.withdrawnNeverLands` |
| 反例あり | 凍結中に、反映を待つ変更の上に積まれた特急をそのままにしても、特急が取り残されることはない | merge train, 凍結, 特急 | Quint 反例: `Spec/tbd_merge_train.qnt` `urgent_stays.nobodyIsLeft` |
| 証明済み | 検査の終わり、凍結の解除、指定、取り下げで動く job が、列の先頭から順に 1 つずつ、できるだけ反映し、落ちた変更は先頭に来てから不合格にし、取り下げた変更は外し、下が変わった変更は積み直し、凍結中の特急と、一度でも指定された変更は trunk の真上に移し、検査の無い変更の検査はどの job も起動するなら、反映されるのは検査に合格して取り下げていない変更だけで、取り残される変更は無い | merge train, 反映, 取り下げ, 凍結, 積み直し | Quint + TLC 全状態: `Spec/tbd_merge_train.qnt` `merge_train.mergeTrainHolds` |
| 反例あり | 赤の印が読めない時に、赤でないとみなして検査を進めても、赤の間に合格するのは直しだけである | 赤, 検査の結果 | Quint 反例: `Spec/tbd_red.qnt` `unread_is_green.onlyFixesPassInRed` |
| 証明済み | 赤の印が読めない時は結果なしで終えるなら、赤の間に合格するのは直しだけである | 赤, 検査の結果 | Quint + TLC 全状態: `Spec/tbd_red.qnt` `unread_is_no_result.onlyFixesPassInRed` |
| 反例あり | 赤の印を検査の時にだけ読んでも、赤の間に反映されるのは直しだけである | 赤, 反映 | Quint 反例: `Spec/tbd_red.qnt` `unread_is_no_result.onlyFixesLandInRed` |
| 反例あり | 新しい版が、最初に列へ書く時に凍結を写すだけでも、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う | 列, 凍結, trunk | Quint 反例: `Spec/tbd_line_move.qnt` `copy_once.newestCommandCounts` |
| 証明済み | 新しい版が両方の列を読み、新しい命令を知っているほうの凍結に従うなら、trunk が新しい版になった後は、列にある一番新しい凍結の命令に従う | 列, 凍結, trunk | Quint + TLC 全状態: `Spec/tbd_line_move.qnt` `both_lines.newestCommandCounts` |
| 反例あり | land の job が凍結を読んでから trunk を進めるなら、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 反映 | Quint 反例: `Spec/tbd_freeze.qnt` `read_then_push.onlyDesignatedLands` |
| 反例あり | 指定を SHA でなく変更に付けても、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 特急, 追い越し | Quint 反例: `Spec/tbd_freeze.qnt` `bound_to_change.onlyDesignatedLands` |
| 反例あり | 前の凍結での指定が次の凍結に残っても、凍結中に入るのは、その凍結で指定した SHA だけである | 凍結, 指定, 特急 | Quint 反例: `Spec/tbd_freeze.qnt` `designation_outlives_freeze.onlyDesignatedLands` |
| 反例あり | 凍結の状態が読めない時に、凍結していないとみなして進んでも、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 反映 | Quint 反例: `Spec/tbd_freeze.qnt` `unread_is_not_frozen.onlyDesignatedLands` |
| 証明済み | land の job が読んだ後に列が書かれたら反映が断られて読み直し、読めない時は反映せず、指定が SHA とその時の凍結に付くなら、特急が 2 件あっても、凍結中に入るのは指定した SHA だけである | 凍結, 指定, 特急, 反映 | Quint + TLC 全状態: `Spec/tbd_freeze.qnt` `serialized.onlyDesignatedLands` |

## TBD の版

<!-- stop-scene: ok; waived; 版上げは手元のファイルを書き換えるだけで、途中で止まっても、main に入るまでほかの変更に影響しない -->
<!-- roles-tagged: 0 -->

停止の場面: なし。停止をまたいで途中になるものがない。理由: 版上げは手元のファイルを書き換えるだけで、途中で止まっても、main に入るまでほかの変更に影響しない

| 役割 | 用語 |
|---|---|
| 資源 (Resource) | なし |
| 仮確保 (Hold) | なし |
| 外部の確認 (External confirmation) | なし |
| 権利 (Entitlement) | なし |
| 停止 (Stop) | なし |
| 計画停止 (Planned stop) | なし |
| 期限 (Deadline) | なし |
| 代わりの経路 (Fallback channel) | なし |
| 供給の取り消し (Supply cancellation) | なし |
| 振替 (Reallocation) | なし |

