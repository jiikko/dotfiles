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

### 2026-12-05: `bin/session-timeline` (Go の module `src/sessiontimeline`) と serial-run の session の列

commit:
- `feat(serial-run): history.log の末尾に札を出した session の id の列を足す (issue 1166)` — 9 列目に `CLAUDE_CODE_SESSION_ID` (Claude の外は `-`)。
  読み手は列の数で古い行 (7・8 列) を読み分ける
- `docs(serial-run): history.log の session の列を README の列の説明と書き手のコメントに足す (issue 1166)`
- `feat(session-timeline): Claude Code の session の時間の内訳と serial-run の列の待ちを transcript から出す (issue 1166)` — 道具の本体・テスト・`bin/session-timeline`・CI の workflow・`docs/README.md` の一覧・`src/PACKAGES.md`

決めたこと (上の「決めること」):
- 言語は Go (`src/` の module)。pro-con とは共有しない (読むものが違う)
- 区分は description とコマンドの字面で分ける (`classify.go`)。背景で起こした Bash の中の待ち・再試行は「前景で待つ」に数えない
- `history.log` とセッションの結び付けは、serial-run が書く session の id の列で確定し、列の無い古い行は推定する
  (並んだ時刻が Bash の呼び出しの中・cwd がコマンドに出るパスの下 (その下の隠しディレクトリを除く)・先頭の語がコマンドに出る。
  `bin/test`・`bin/test-shared` が渡す swift / xcodebuild と、`mutate-verify` の一時の worktree の run も合うとみなす)。
  時刻と cwd は合ったがコマンドで外れた行の数を出す
- 人の発話は `turnOrigin = "human"`。turnOrigin の無い古い transcript では、`<` で始まらない文の記録を人の発話とみなし、そう出す
- 知らない記録・形の分からない行は読み飛ばし、種類ごとの件数を `--skipped` で出す。時間を割り当てる記録が 1 つも無ければ rc=2
- サブエージェントの中身は読まない。終わりは知らせの時刻で取る

受け入れ条件:
- [x] d46fadd1 で上の表の区分の値を出せる。2026-12-05 23:34 に測った値 (範囲 12-04 09:11 〜 12-05 23:34、38h22m。手の集計より 45 分長い):
  - 前景で背景の結果を待つ 2h21m (手 141 分。一致)
  - テスト・lint・ビルド 4h03m (手 146 分。差は `bin/test`・`bin/test-shared` 経由のテスト (手の集計では「その他」に入っていた) と、範囲が 45 分長い分)
  - push 2h04m (手 114 分。`bin/land`・`bump-submodule --push` も数える分)
  - 壊す確認 5m18s (手 20 分。手の集計は「壊」を含む description をテストより先に数えた。道具はテストの字面を先に見る)
  - その他の前景の Bash 1h05m (手 151 分。テストに移った分)
  - モデルの生成 4h52m (手 156 分。手の集計は「結果が返ってから次の応答まで」だけを数えた。道具は turn の途中で前景の道具を待っていない時間を全部数える
    (人の発話・知らせ・差し戻しから最初の応答まで、応答の記録どうしの間を含む)。内訳は未分解)
  - Stop hook: 229 回・hook の所要の合計 16m41s (並行して走る hook を足した値) / 過ぎた時間 12m45s / 差し戻し 39 回
  - compaction 23 回・23m49s
  - 人の番 13h26m、手が空いて知らせを待つ 9h16m
- [x] 落とし穴 1〜4 のとおりに数えるテスト (`timeline_test.go`・`serialrun_test.go`)。fixture は実物の記録の形 (2.1.335 の user・assistant・attachment の
  queued_command・system の stop_hook_summary / compact_boundary、history.log の 7〜9 列) を写し、値 (id・時刻・文) は作った値にした
  (実物の transcript には依頼の文・コマンドが入るので、そのまま切り出して commit しない)
- [x] 列の待ちと実行を分けて出す。d46fadd1 で、この session の run 290 本 (推定 290・確定 0)、待ち 4h38m・実行 6h43m (run ごとの値の合計。重なりを含む)。
  長く待った run の前で走っていた run を「この session / 別の session / Claude の外 / session の記録なし」で出す。
  上位は自分の run が自分の run を待たせていた (12-05 18:17 の `swift test` が、この session の 1724 の `make test-only` の 20 分の後ろで 20 分待った)
- [x] 入口: `bin/session-timeline --help` (使い方・読み方・出力に載せるもの・rc)、`docs/README.md` の「ツールの使い方」の表

検証:
- `make -C src/sessiontimeline lint` 0 件・`test` ok。`scripts/check_go_project_lanes.sh` ok
- 壊して赤を見る確認 (`mutate-verify-list`、26 本すべて赤): 並べた組の選び方 (結果の順・優先順位・結果の時刻を先に結び付けること)・背景の印・stop_sequence・text の block の人の発話・時刻の並べ直し・turn の途中の知らせと人の発話・turn の途中の発話で起こし手を変えないこと・人の操作で turn を終えること・turnOrigin の無い transcript の推定と isMeta の扱い・`--since` の回数と一覧と範囲の外・背景の Bash の待ちの区分・`bin/test` の区分・history.log の秒の時刻・隠しディレクトリ・wrapper と mutate-verify の照合・session の id が空のとき・列の違う blockers・見出しの貼り付け・コマンドの本文を出さないこと。最初の 1 周で緑のまま通った 3 本 (並べた組の選び方 2 本・上限を超えた Bash の印) は、テストを足すか、実物で冗長と分かった条件を外して閉じた
- 敵対的レビュー (opus、読み取りだけ) — 下の節

### 敵対的レビュー (2026-12-05、opus) の結果: P1 2・P2 5・P3 9

直したもの:
- P1 turn の途中に届いた背景の知らせ (attachment の queued_command、`commandMode=task-notification`) を読んでいなかった。d46fadd1 に 92 件。
  終わりの知らせが無い背景の呼び出しが 89 → 9 本、この session の run が 166 → 290 本に変わった。turn の途中の人の発話 (`commandMode=prompt`) も依頼に数える
- P1 turnOrigin の無い transcript (2.1.247 など) で人の番が 0 になっていた → 文の形で推定し、出力に注意を出す。turnOrigin の無い isMeta の文は turn を始めない
- P2 `bin/test-shared` が serial-run に渡す swift・`mutate-verify` の一時の worktree の run を推定から落としていた → wrapper を照合に入れた
- P2 `--since` で切っても、回数・一覧・Stop hook・compaction は全期間の値を出していた → 範囲の前は状態を作るためだけに辿る。最後の記録より後の `--since` は rc=2
- P2 `bin/test`・`bin/test-shared` を「その他」に入れていた → テストに入れた
- P2 slash command・Esc での中断の後を「モデルの生成」に入れていた → 人の操作として turn を終える
- P2 `--requests` の見出しに貼り付けの中身・host が差し込んだ文が出た → 外し、トークンに見える長い語を伏せる。usage に出力に載るものを書いた
- P3 並べた組の代表の選び方が、結果の時刻をまだ読んでいない時点で選んでいた (優先順位だけで選ばれていた。壊す確認でも緑のまま通った) → 読み終えた時点で結果と知らせの時刻を結び付けてから辿る
- P3 Stop hook の所要の合計 (並行の hook を足した値) と過ぎた時間の違いを出力に書いた / 列の待ちが重なりを含む合計だと書いた / 背景の Bash の中の待ちを「前景で待つ」に数えない /
  パスの後ろのフラグを読む / 番号の無い行 (`-`) の同一性に並んだ時刻を入れた / 画像だけの人の発話を数える
- テストが守っていなかった箇所 (compaction の区分・sidechain・列の違う blockers・`/.` の条件・session の id が空のとき・inRange・10 列以上の行・peer の起こし手) にテストを足した

直さなかったもの (理由):
- P3 同じ応答の thinking の記録が end_turn を持つとき、text の記録までが「その他の空き」に入る (2.1.319 で確認。d46fadd1 では 39s)。2.1.335 では起きず、量が小さい
- P3 人の許可を待つ道具 (許可の確認・`start_session` の確認の板) の時間は道具の区分に入る。transcript に許可を待った時間の記録が無く分けられない
- P2-1 の残り: `mutate-verify` の一時の worktree の run は、同じ時間に別の session も mutate-verify を流していると、この session の run に数える (推定の限界)。
  serial-run の session の列が書かれた行 (この commit 以降) では起きない
- 推定の照合は、`U=/Users/koji/src/my-products` のような広いパスを持つ Bash では cwd の照合を素通りし、コマンドの先頭の語だけが別の session の run を外す。
  実物では誤った結び付けは見つかっていない (レビューが 171 本を確かめた)。確定の経路 (session の列) は、serial-run を作り直した後の run から実物で通る

### 2 周目の敵対的レビュー (2026-12-05、opus。1 周目を直した commit が対象) の結果: P1 2・P2 3・P3 4

直したもの:
- P1 turnOrigin の無い isMeta の文を一律に読み飛ばしていた (1 周目の直し)。古い transcript では別の session の知らせ・予約・再開も isMeta で来るので、その turn の時間が前の区分に混ざる
  → host が差し込む文脈 (`<system-reminder>`・`<local-command-caveat>`・`<command-message>`・`Base directory for this skill`・`# `) だけを読み飛ばし、それ以外は「別の起こし手」に数える。
  isMeta の文は、< で始まらなくても人の発話と推定しない。文脈の形は最近の transcript 60 本で数えた (isMeta の `<local-command-caveat>` 54・`Base directory` 17・`<command-message>` 4・`# ` 4)
- P1 turn が始まった後、応答の記録が来ないまま次の turn が始まった時間を「モデルの生成」に入れていた (86a3bfe3 で 386h) → 区分「応答の無い turn」に分けた
  (直した後の 86a3bfe3: 応答の無い turn 384h09m・モデルの生成 2h13m。d46fadd1 は応答の無い turn 0.4s で、ほかの区分は 1 周目の後と同じ並び)。
  turn の途中に届く人の発話 (queued_command の prompt) は、応答の前の考え中にも届くので含めない
- P2 人が打った slash command (turnOrigin=human の `<command-message>`) を人の操作 (turn を終える) にしていた → 人の依頼に数え、見出しを command の名前と引数にする
- P2 知らせの無い背景の呼び出し (TaskStop で止めた・上限を超えた後に知らせが来なかった) は終わりが zero になり、serial-run の照合から消えた → 結果の時刻までを照合に使う。
  前景で打って上限 (timedOutAfterMs) を超えて背景へ回った Bash は、前景の一覧にも出す (上限まで前景で待った)
- P2 バージョンをまたいで続く transcript (前半に turnOrigin が無い) で、後半の記録まで古い形として推定していた → turnOrigin を持つ最初の記録より前だけを推定する
- P3 結び付かない知らせの理由に SendMessage・Monitor を足した / 人の発話が 0 件のときの注意の文を、AskUserQuestion と slash command の人の番が残ることに合わせた /
  serial-run の照合に `--since` の前に始まった呼び出しも渡す (範囲の前に打った Bash が範囲の中に並べた run を取りこぼしていた) / 伏せ字の長い語に `/` `+` `=` を入れた

壊す確認 (`mutate-verify-list`、10 本): 応答の無い turn をモデルの生成に戻す・途中の発話も応答の無い turn に数える・isMeta の文を全部読み飛ばす・isMeta の平文を人の発話にする・
人の slash command を人の操作に戻す・見出しを command の名前にしない・上限を超えた Bash を前景の一覧から外す・知らせの無い背景の呼び出しの終わりを zero にする・
照合に範囲の中の呼び出しだけを渡す・伏せ字から `/` `+` `=` を外す、と、バージョンをまたぐ transcript の前半も推定しない (1 本) の 11 本が全部赤 (それぞれ狙ったテストだけが落ちた)

root の `make test` の赤: `test-shellcheck` (`bin/session-timeline` は zsh なので Makefile の `ZSH_SYNTAX_FILES` に足した) と `test-dupscan-gate`
(`sortedKeys`・`sumInts` は標準の `slices.Sorted(maps.Keys(...))` と呼び出し元の数行に、テストの `line` は type・時刻・session を足す `record` にした) は直した。
残りの ja-textlint・ja-writing の hook・tmux の agent panel は issue 1165 (master の木でも赤い) の既知の赤で、この変更と無関係。

### 3 周目の反証レビュー (2026-12-06、opus。2 周目を直した差分が対象) の結果: P1 1・P2 1・P3 3

直したもの:
- P1 turnOrigin を持つ transcript で、turnOrigin の無い task-notification も turn を始めたものに数えていた。この知らせの後にモデルは応答しない
  (直近 300 本で、task_notification の知らせは 1245 件中 1231 件で次の記録が応答。turnOrigin の無い知らせは 53 件中 0 件)。
  そのため、知らせの後の人を待つ時間が「応答の無い turn」か「モデルの生成」に入っていた (0ab1f7c6 の 9762 行目: 知らせの 7 分後に人の発話)
  → turn を起こすのは turnOrigin を持つ知らせだけにした。turnOrigin を書かない古い transcript では見分けられないので、知らせは turn を起こすものとみなす
- P2 応答の無い turn のテストが人 → 人の並びしか見ておらず、知らせ・差し戻しで始まった turn と、次が別の起こし手のときを外しても緑だった → 3 つの並びを足した。
  文脈の形 (`<local-command-caveat>`・`<command-message>`・`# `) も 1 つずつテストに入れた
- P3 前景の Bash が知らせを渡すために背景へ回ったもの (`backgroundedToDeliverMessage`。timedOutAfterMs は付かない) を前景の一覧に出していなかった → 上限を超えたものと同じに扱う
- P3 伏せ字の長い語に `/` を入れたので、見出しのパスまで伏せていた → `/` を外した (`+` `=` は残す)
- P3 `stop()` のコメントが助かる範囲を言い過ぎていた (推定の照合は run の終わりが stop の 5 秒後までのものだけ) → 範囲どおりに直した

直した後の値: 0ab1f7c6 は人の番 23h38m・モデルの生成 2h03m。d46fadd1 は人の番 13h26m・モデルの生成 5h03m。
86a3bfe3 は turnOrigin を書かない 2.1.247〜2.1.275 の transcript で、2026-09-02 12:41 の知らせの後に応答が無く、16 日後の「Continue from where you left off.」で再開している。
古い形では知らせが turn を起こしたかを見分けられないので、この 384h は「応答の無い turn」に残る (session を閉じていた時間)。

壊せなかったもの (レビューの報告): turnOrigin=human を最初に見る順序 (1746 本で、origin の付いた `<command-name>`・中断の記録は 1 件で、その後に応答があった)・`callsInOrder` で範囲の前の呼び出しを渡すこと。

壊す確認 (11 本: 古い transcript 以外の知らせも turn を起こす・古い transcript の知らせを起こさない・知らせ / 差し戻しで始まった turn で応答を待たない・次が別の起こし手でも応答の無い turn にしない・文脈の形を 1 つずつ外す (3 本)・知らせを渡すために回った Bash を前景から外す・伏せ字に `/` を入れる・`+` `=` を外す): 全部赤 (それぞれ狙ったテストだけが落ちた)

### 4 周目の反証レビュー (2026-12-06、opus。3 周目の直しが対象) の結果: P1・P2 なし、P3 3

誤った数字を出す入力は見つからなかった (直近 1746 本で数えた。turnOrigin を持つ最初の記録より後の turnOrigin の無い知らせ 66 件は、次が応答のものが 0 件。
turnOrigin を持つ知らせ 1625 件は、turn の途中に来るものが実質無い。`backgroundedToDeliverMessage` は前景で打った Bash に 1 件だけで、前景から背景へ回った Bash 85 件はどれも timedOutAfterMs かこの印を持つ)。

直したもの:
- P3 バージョンをまたぐ transcript の前半の知らせが turn を起こすことを、テストが見ていなかった (実物の ff461c7c は前半に、次が応答の知らせが 79 件ある) → またぐ並びのテストを足した
- P3 伏せ字から `/` を外したので、`/` を含む base64 の鍵 (区切った部分が 24 字に届かない) が出た → `/` を含む語は、大文字・小文字・数字が全部混ざるときだけ伏せる (パスは残す)。
  実物の人の発話で、前の形だけが伏せていた 27 語はすべてパスで、本物のトークンは 0 件 (レビューの数え)
- P3 `overran`・`wakes` のコメントが直した内容に追いついていなかった → 直した

壊す確認 (3 本: 前半の知らせを turnOrigin の無い transcript のときだけ起こす・`/` を含む鍵を伏せない・パスも伏せる): 全部赤 (それぞれ狙ったテストだけが落ちた)。

5 周目のレビューは回していない: 4 周目で直したのは P3 だけで、どれも変異で赤を確かめた。

