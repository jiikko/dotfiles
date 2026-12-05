# 1166 (feat): セッションの時間の内訳を transcript と serial-run の history.log から出す道具

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-05〜）

起票日: 2026-12-05

## 概要

Claude Code のセッションで、時間がどこに使われたか (コマンドの実行・結果の待ち・モデルの生成・人の番・hook の差し戻し) を、
後から transcript を読んで出す道具を作る。検証の列で待った時間は、serial-run が既に残している `history.log` と突き合わせて分ける。

ユーザーの依頼 (2026-12-05、obaket のセッション): 「セッションでの行動ログとか、何がボトルネックだったのかがわかるログツールがあると、
後から解析ができるかもね？実行したコマンドの日時、コマンドが終わった日時とか」。

## なぜ要るか

- 記録は既にある。transcript (`~/.claude/projects/<project>/<session>.jsonl`) は、道具の呼び出し (`tool_use`) と結果 (`tool_result`) の
  それぞれに時刻を持つ。足りないのは読み解く道具で、今は解析のたびに使い捨ての python を書いている
  (同じ obaket のセッションで 2 回: 2026-12-05 05:30 と 22:50。2 回目で下の落とし穴を踏んだ)
- 検証の列 (serial-run) の待ちは、transcript からは「コマンドが長かった」としか見えない。serial-run は終わった run ごとに
  `~/.local/state/serial-run/<lock>/history.log` へ 1 行 (札の番号・並んだ時刻・待った秒・走った秒・rc・cwd・コマンド・結末) を残しているが
  (`src/serialrun/queue.go` の `appendHistory`)、transcript と突き合わせる道具が無い。
  前の分析 (12-05 05:30) では、2 つのセッションを並べたときの一番の待ちがこの列で、実行そのもの (約 1 分) より待ち (約 9 分) が長かった

## 最初の利用例: obaket のセッション d46fadd1 (2026-12-04 00:11 〜 12-05 13:48 UTC) の手で出した内訳

使い捨ての python で transcript から出した値 (2026-12-05 に測った。前景の Bash は「呼び出しから結果まで」):

| 区分 | 回数 | 時間 |
|---|---|---|
| 前景で背景の結果を待つ (sleep / until のループ) | 38 | 141 分 (うち 5 分以上の 15 回で 118 分) |
| 前景のテスト・lint・ビルド | 218 | 146 分 |
| push (pre-push の lint-gates を含む) | 69 | 114 分 |
| 壊す確認 (mutate) | 61 | 20 分 |
| その他の前景の Bash | 1163 | 151 分 |
| 背景で起こした Bash | 140 | (起動だけ。終わりは下の落とし穴 2) |
| モデルの生成 (結果が返ってから次の応答まで) | — | 156 分 |
| Stop hook のスクリプトの実行 (`system/stop_hook_summary` の `hookInfos[].durationMs`) | 221 回の Stop | 約 15 分 (`issue-progress-check.sh` が 11.0 分) |
| Stop hook の差し戻し (block されて続きを処理した回数) | 38 | 差し戻しの後の作業の時間は未測定 |
| compaction (`system/compact_boundary` の `compactMetadata.durationMs`) | 22 | 22.6 分 (最大 96 秒) |

同じ期間 (2026-12-04 09:11 〜 12-05 22:49 JST) の obaket の列 (`repo-obaket-dd7aef0a/history.log`。並行するほかのセッションの run も含む):
run 687 本、待ちの合計 555 分、実行の合計 957 分。1 分以上待った run は 99 本で、その待ちは 513 分。
どの run がこのセッションのものかは cwd (worktree のパス) と時刻でしか分けられず、この手の集計では分けていない

ここから読めること (この道具で毎回出したい形):
- 前景の待ちのループ 15 回・118 分は、その間セッションが他の作業をしていない時間。背景の run の完了の通知を待ち、その間に別の作業
  (次の issue の下読み・issue の書き戻し) を進めれば縮む余地がある。ただし、並べてできる作業が無い時間は縮まない (どちらだったかは未測定)
- push 1 回あたり平均 1.7 分 (69 回)。issue ごとに「コード・issue の done・umbrella の参照」で push が分かれている

## 手で出したときに踏んだ落とし穴 (道具が吸収すること)

1. **1 つのメッセージで並べて打った道具の結果は、遅い方の時刻に引かれることがある**。並べた中の短い呼び出し (`update_plan`・`Edit`) にも、長い Bash が
   終わった頃の時刻で結果が付く組がある (付かない組もある)。素直に足すと `update_plan` 126 回が 29 分、`Edit` 149 回が 20 分に見えた。
   並べた呼び出しの組は、時間を最も長い 1 本に寄せる
2. **背景で起こした Bash の結果は起動の直後に返る** (`toolUseResult.backgroundTaskId` と `backgroundOutputPath` を返す)。実際の終わりは後で届く
   `task-notification` の時刻で取る。task-id と tool-use-id の両方を持つ通知は d46fadd1 で 806 件で、片方しか無い通知 (hook の skip などを知らせるもの) が混ざる。
   サブエージェントは `task-notification` の `duration_ms` で取る (165 件)
3. **記録の並びは時刻順ではない**。d46fadd1 では時刻が前に戻る記録が 619 件あり (attachment 386・assistant 194・user 39。queue-operation も混ざる)、
   compaction の前後に限らない。隣の記録との差を素直に引くと負の値が出た。種類ごとに時刻で並べ直してから測る。
   compaction と Stop hook の所要は引き算で出さず、transcript の値 (上の表の `durationMs`) を読む
4. **人の番を分ける**。`AskUserQuestion` の 15.7 分は人が答えるまでの時間で、セッションの遅さではない。ユーザーの発話の前の空き時間も同じ。
   type が user の記録には、道具の結果・task-notification・hook の差し戻し・system-reminder も入るので、人の発話だけを選ぶ判定が要る

## 作るもの (案)

- `bin/session-timeline [<session-id か jsonl のパス>]` (省いたら cwd の project の最新の transcript)
  - 要約: 上の表の区分ごとの回数・時間、長い呼び出しの上位 N、人の番、hook の差し戻しの回数と、それに使った時間
  - 依頼ごと: ユーザーの発話 1 つから次の発話までを 1 つの依頼として、その中の内訳 (どの依頼で何に時間を使ったか)
  - 時系列: 1 行 1 呼び出し (始まり・終わり・前景 / 背景・区分・description)。`--since` で絞る
  - 出力に載せるのは道具の名前・description・時刻・区分まで。コマンドの本文や結果の本文は出さない (秘密を含みうる)
- serial-run の `history.log` と突き合わせ、長いコマンドのうち列の待ちの分と実行の分を分けて出す。待っていた間に前で走っていた run
  (同じ lock の、時刻が重なる行) を並べ、どのセッションの何の後ろで待ったかを出す

## 決めること

- 言語と置き場所: Go (`src/` の module) か python か。pro-con も transcript を読むが、読むのはトークンの集計 (`src/pro-con/metrics/usage.go`) と
  PG の再開の判定だけで、道具の呼び出しの時刻・task-notification を読む処理は無い。共有できるのは jsonl を開く部分くらい
- 区分の決め方: description とコマンドの字面で分けるか (今回の手の集計の方法)、serial-run の記録と突き合わせて分けるか
- `history.log` の行とセッションの結び付け方: 今は cwd と時刻しかない。serial-run が環境のセッションの id を行に足すか、
  transcript の Bash の時刻と cwd で照合するか。照合するなら、`history.log` のコマンドは `displayCmd` (`src/serialrun/display.go`) で空白を畳んで
  120 字で切ってあるので前方一致になる。時刻は「並んだ時刻」(`enq`) で、走り始めは enq + wait、終わりはさらに + ran。
  `outcome=unqueued` の行は ran が `-`
- `history.log` は追記だけで、消す・切り詰める処理は無い (`src/serialrun` を grep して確認。obaket の列は 2026-10-25 からの行が残る)。
  大きくなったときの扱いは別に決める
- 人の発話の判定 (上の落とし穴 4)。サブエージェントの中身 (`<session>/subagents/*.jsonl`) まで読むか、通知の `duration_ms` だけで足りるか
- 手の集計との差の許容幅 (受け入れ条件 1)。transcript の形が Claude Code のバージョンで変わったとき (d46fadd1 は 2.1.335)、知らない記録・欠けた
  フィールドを失敗にするか読み飛ばすか (読み飛ばすなら件数を出す)
- 526 (pro-con の操作ごとの計測) の「Claude Code 待ちをどこまで割るか」に、この issue の実測 (transcript の時刻・`durationMs` から割れる範囲) を返す

## 受け入れ条件

- [ ] obaket のセッション d46fadd1 の transcript で、上の表と同じ区分の値を出せる (落とし穴 1〜4 を吸収した値。手の集計との差は理由を書く)
- [ ] 並べて打った道具の組 (結果がまとまる組とまとまらない組の両方)・背景の Bash・サブエージェント・compaction・Stop hook の時間を、上の落とし穴のとおりに
  数えるテストがある (実物の jsonl から切り出した fixture)
- [ ] transcript の長い Bash と `history.log` の行を突き合わせ、列の待ちと実行を分けて出せる
- [ ] 入口: `--help`、dotfiles の道具の一覧 (CLAUDE.md・README のどちらか、実装の時点で置き場を決める) に「いつ使うか」を書く

## 関連

- 526 (pro-con の操作ごとの計測の基盤。Claude Code 待ちの内訳を transcript の時刻から出せるかを決める項がある)
- `bin/serial-run` / `src/serialrun/`
- obaket のセッションでの前の分析 (2026-12-05 05:30): 壊す確認の本数と、壊す前の測定の使い回しを rules-checklists に足した

## 進捗

(まだ無い)
