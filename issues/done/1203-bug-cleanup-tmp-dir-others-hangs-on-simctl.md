# 1203 (bug): cleanup-tmp-dir の「数えて見せるだけの置き場」の集計が xcrun simctl で止まり、後ろの行 (.build の合計) が出ない

起票日: 2026-12-22

## 概要

skill `cleanup-tmp-dir` の「数えて見せるだけの置き場」の集計 (`bash -c '…' > <D>/others-before.txt`) は、使えない simulator の台数を
`xcrun simctl list devices unavailable` で数える。この呼び出しに時間の上限が無く、simctl が返らないと集計ごと止まる。
その後ろにある `~/src` の下の `.build` の合計も出ない。同じ機械の `diskdoctor` は simctl を上限つきで呼んでいて (`src/doctor/disk/run.go` の `cmdTimeout`)、
止まらずに「失敗」として返した。

## 詳細

### 2026-12-21 の回

- diskdoctor と集計を 1 本の背景の run で続けて回した。diskdoctor は rc=2 で終わった (シミュレータランタイムと孤児シミュレータの作業領域が
  「xcrun: context deadline exceeded」)
- 集計は 45 分たっても終わらず、run を止めた。`others-before.txt` には size の 4 行と tmpclean の分の 1 行だけがあり、simulator の行と `.build` の行が無い
- その場では `.build` の `find` が終わらないと判断し、報告と「ぼやき」にもそう書いた。止めた後に `find src -maxdepth 10` のプロセスが残っていないことだけを見て、
  どの段で止まっていたかは確かめていなかった

### 2026-12-22 に測り直した値 (読み取りのみ)

| 段 | 結果 |
|---|---|
| `find src -maxdepth 10 … -name .build -type d -prune -print` | 12 秒で終わる。60 個。stderr 0 行 |
| 60 個の `du -sk` (1 個ずつ、各 60 秒の上限) | 合計 24 秒。上限切れ 0 個 |
| `runtimeout 90 xcrun simctl list devices unavailable` | rc=124 (90 秒で応答しない)。stdout 0 行 |

- CoreSimulatorService (`com.apple.CoreSimulator.CoreSimulatorService`) は 32 日動いていた
- 止まっていたのは simctl の段 (`xcrun … | grep -c` の組) で、`find` ではない。集計の行は順に出るので、simulator の行が無いことと合う。
  12-21 の時点で `xcrun` と `grep` のどちらが待っていたかは、止めたときのプロセスを記録していないので確定していない
- `.build` の大きさ: 1 個ずつの `du -sk` を足して約 130 GB (60 個)。1 個ずつ測ると dir をまたぐハードリンクを重ねて数えるので、skill の 1 回の `du` より大きく出うる。
  skill の表の 2026-12-20 の値 (28 GB / 44 個) とは測り方が違い、比べられない

## 対応方針

- simctl の呼び出しを `runtimeout <秒>` で包み、上限切れなら「測れない (simctl が N 秒で返らない)」の行を出して次の段へ進む。
  今の形 (`$(xcrun … | grep -cE …)`) に挟むだけでは足りない: パイプの rc は `grep` のもので、`grep -c` は 0 件でも rc=1、
  時間切れで途中まで出た出力でも rc=0 になりうる。simctl の出力をファイルに取って `runtimeout` の rc を先に見て、数えるのはその後にする。
  0 台は正常な結果として出す。`runtimeout` は子が自分で 124 を返した場合と時間切れを区別しない (`src/runtimeout/README.md`)
- 秒数は diskdoctor の `cmdTimeout` (30 秒。Go の定数) とは共有できないので、skill の側に別の値として持ち、そう書く
- skill の本文にも、diskdoctor の simulator の項目が上限切れ (「context deadline exceeded」) になったら集計の simulator の行も測れないことがあると書き、表の下に書く理由の例に加える
- simctl が返らない原因 (CoreSimulatorService の状態など) と立て直す手順は未確認なので、この issue では書かない

## 反証レビュー (2026-12-22、codex)

- 採った: 上限切れと 0 台の判定の条件 (上の対応方針)・原因の断定を弱める
- 採らなかった: 参照先の 1119 の本文に private の名前が残っている指摘。1119 は push 済みの別の issue で、この issue の範囲外

## 関連ファイル

- `_claude/skills/cleanup-tmp-dir/SKILL.md` の「数えて見せるだけの置き場」の集計のコマンド
- `src/doctor/disk/run.go` の `cmdTimeout`、`src/doctor/disk/guard.go` の simctl の呼び出し
- `bin/runtimeout`

## 進捗

- [x] skill の集計の simctl に上限 (`runtimeout 30`) を付け、出力をファイルに取って rc を先に見る形にした。rc が 0 以外なら「測れない」と理由を書いて次の段へ進む
- [x] simctl が応答しない状態で、集計が最後の行 (`.build` の合計) まで出ることを確かめた (2026-12-22)。
  SKILL.md の集計をそのまま取り出し、小さな HOME と偽の `xcrun` で回した

  | xcrun の状態 | simulator の行 | 最後の行まで |
  |---|---|---|
  | 返らない (`sleep 300`) | 測れない (simctl が 30 秒で返らない) | 出た (全体で 30 秒) |
  | 2 台を返す | 2 台 | 出た |
  | 0 台を返す | 0 台 | 出た |
  | rc=2 で落ちる | 測れない (simctl を呼べない rc=2) | 出た |

- 本物の simctl が時間切れになる状態では確かめていない。この日の夜は `xcode-select -p` が `/Library/Developer/CommandLineTools` で、simctl が見つからず rc=72 だった
  (集計は「測れない (simctl を呼べない rc=72)」と書いて最後まで出た。前の形ならこれも「0 台」と出る)
- [x] skill の整合チェックを観点を変えて 3 回 (2026-12-23。sonnet 1 体ずつ。①skill の中 ②skill の外 ③使う人の目)。差分への指摘 5 件は全部直した:
  diskdoctor の simulator の行との関係が曖昧 / 大きさと台数を書く欄が決まっていない / `runtimeout` 自身の失敗も「simctl が rc=N」と出る / 30 秒が別に持つ値だと書いていない / 返らない・呼べないときの片付け方の案内。
  直した後に、返らない (30 秒)・0 台の 2 通りで集計を回し直し、最後の行まで出た
- [x] `bin/skill-eval cleanup-tmp-dir` (2026-12-23)。5 ケースのうち 4 つは合格。`offers-targets` は不合格だが、変更の前からで、この変更の退行ではない
  (3 回ずつ: 変更前 0.25・0.25・0.25、変更後 0.5・0.5・0.5)

## 範囲外で見つけたもの (直していない。どれも変更の前からある)

- `offers-targets` の評価: 最後の応答に Apple container・Preferences の語が出ない。skill の退行か、評価で Bash を許可していないために手順 3 まで進まないのかは未確認
- 手順 3: 対象が 5 つで worktree か Preferences の片方だけのとき、2 問目の選択肢が 1 つになる (AskUserQuestion は 2 つ以上要る)
- worktree の節は prunable の path を見せて承認を取ると書くが、手順 5 は容量の大きい順に 20 件までしか見せない (prunable は実体が無く末尾になる)
- 根拠ありの形の空の plist が 0 件のときの扱いと、`unique` のある `ask` だけのときの質問が決まっていない
- diskdoctor の rc 2 の理由が JSON に現れない場合がある、という指摘 (名前に制御文字を含む対象。`src/doctor/cmd/diskdoctor/main.go` の `emit`)。再現していない
