# 1203 (bug): cleanup-tmp-dir の「数えて見せるだけの置き場」の集計が xcrun simctl で止まり、後ろの行 (.build の合計) が出ない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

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

- [ ] skill の集計の simctl に上限を付ける
- [ ] CoreSimulator が応答しない状態で集計が最後の行まで出ることを確かめる
