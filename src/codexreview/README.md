# codexreview

codex にコード変更をレビューさせる流れを 1 本にした CLI `bin/codex-review`。
skill [`codex-review`](../../_claude/skills/codex-review/SKILL.md) の本体で、codex-lead・codex-drive からも使う。

- 使い方・指定・終了コードは `codex-review help` (本文は `review/usage.go`)
- いつ使うか・対象と指定の選び方・台帳の採否と報告の形は skill に書く。ここには道具の中身だけを書く

## 流れ

見るのは、差分のうち製品コードだけ。製品コードかどうかは `review/target.go` の `isProduct` が決め、外したファイルは `Target.Skipped` に控えて報告に出す (判定を誤ると、そのファイルは誰も見ない)。

対象は、いつも 2 つの commit の差に揃える。未コミットの変更も、どの branch からも参照されない commit に写す (元の checkout の index とファイルは変えない)。

| 順 | 周 | 起こし方 |
|---|---|---|
| 1 | 疎通確認 | 乱数を書いたファイルを codex に `cat` させ、値が返ったことだけを通った証拠にする |
| 2 | 検出 s1〜s3 と、変異 m1 (変更した関数をわざと壊し、既存のテストが落ちるかを見る) | 並べて。s は読むだけ、m1 は使い捨ての worktree で書く |
| 3 | 裏取りと実験 e1 (2 本なら e1a・e1b) と、誰も読んでいないファイルを読む gap | 並べて。e1 は使い捨ての worktree で書く。検出の項目が 0 件なら e1 は起こさない |
| 4 | 上位モデルの反証 sol | `--sol` のときだけ |
| 5 | 台帳 | codex を使わず、`ledger/` が周の出力を合わせる |

- 時間切れの検出は、見るファイルを 2 つに分けて (s1a・s1b) 1 回だけ回し直す。1 つしか無ければ分けない
- e1 が失敗したら、その担当の分だけを、読むだけの裏取り v1 (v1a・v1b) に代える
- 枠が切れたら新しい周を起こさず、終わった分で台帳を出す。`--resume` は、プロンプトが同じなら、終わった周と時間切れの周を回し直さない

## 置き場

| 場所 | 中身 |
|---|---|
| `<本体の checkout>/tmp/codex-review/<session>/run.<日時>.<乱数>/` | `run.json` (指定と対象。`--resume` と `clean` が読む)・`ledger.md`・`rounds` (次の行への symlink) |
| `$TMPDIR/codex-review.<乱数>/rounds/<周>/` | `prompt.md`・`review.out.md` (本文)・`review.log`・`meta.json`・書く周なら `exp.patch` と `progress.md` |
| `$TMPDIR/codex-review-src.<乱数>/src` | 読む周の worktree。run が終わると外す |
| `/private/tmp/codex-review.<乱数>/<周>/` | 書く周の worktree (`x`) とその周の `$TMPDIR` (`t`)。`clean` が外す |
| `~/.local/state/codex-review/history.jsonl` | run ごとの所要・トークン・件数 |

周の出力を checkout の `tmp/` に直接置かない。並べて走る周が検索で見つけて読み、独立に確かめたことにならなくなる (rg と find は symlink を辿らない)。

## 疎通確認が通らないとき

`codex-review ping` だけを打てる。通らなければ、最後に出る log を読む。

- `code-mode host timed out` があれば、codex がコマンドを走らせる補助の実行ファイル (codex の実体と同じ dir の `codex-code-mode-host` と `codex-exec-server`) が動いていない。
  brew で codex を更新すると、実行ファイルに `com.apple.quarantine` の印が付き、macOS がこの 2 つの起動を止めることがある。codex は返事を待って時間切れになるだけで、macOS が止めたことは画面にも log にも出ない。
  印は `xattr -l <ファイル>`、署名は `codesign -dv --verbose=4 <ファイル>` で見る。外す (`xattr -d com.apple.quarantine <ファイル>`) のは、ユーザーの承認を得てから
- それが無ければ、枠 (`ratelimit -source codex`) とログイン (`codex login status`) を見る

## 直すときの約束

- 周の出力の形は `templates/round-output.md`、それを読むのは `ledger/parse.go`。片方だけを変えない
- プロンプトは skill の `templates/` に置き、差し込む値は `review/prompts.go` の `brief` だけにする。直したら、全部の組を書き出して人の目で読む:
  `mkdir -p <dir> && CODEX_REVIEW_DUMP_PROMPTS=<dir> go test ./review -run TestEveryPromptRenders -count=1`
- モデルと effort は `review/round.go` の `luna` と `sol` だけに書く (`tests/claude/test_codex_drive_effort_consistency.sh` が codex-drive の表と照合する)
- 周の名前と置き場の形は、呼び出し側の skill (codex-drive など) も読む。変えるなら `_claude/skills/` を grep する

## 採らなかった形と、戻す条件

- **前の周の項目を次の周が崩していく直列の反証** (R1 → R5): 計測した回は、2 周目から先に約 54 分かかり、2・3 周目の新しい項目は 0 件だった。
  4・5 周目は、同じ入力でも回すたびに別の項目を挙げた。足していたのは「独立にもう 1 回読む」効果と読めるので、並べて走る検出で得る。
  不具合 6 つと罠 2 つを仕込んだ差分 1 種類では、並べる形でも直列の 6 周でも 6 つとも残った (どちらも満点なので、精度の差は測れていない)。
  戻すなら、答えの分かっている不具合を仕込んだ差分で、直列の方が多く拾うことを先に示す
- **台帳を codex に組ませる周**: やることは ID ごとの並べ替えと状態の決定だけで、1 回に 195〜208 秒・24,000〜30,000 トークンかかり、規則の当て方も回ごとに揺れた。
  周の出力が決まった形から大きく外れ、台帳の「読み取れなかった行」が日常的に出るようになったら、形の指示 (`templates/round-output.md`) を先に直す
- **周を `codex-fanout` で起こす形**: 起こせるのは読むだけの run と `codex exec review` で、書く周 (m1・e1) の worktree と `$TMPDIR` を渡せない。周が 1 本終わるたびに次を決めることもできない。
  時間の上限 (`runtimeout`) と枠切れの見分け (`codex-usage-limit`) は、同じ道具を呼んで揃える。codex-fanout が書く run を起こせるようになったら見直す
- **`codex exec review`**: 対象の指定とプロンプトを併用できず、観点を渡せない。併用できるようになったら見直す
- **1 本目の検出が終わるたびに、その項目の実験を始める形**: 速くなるのは一番遅い検出を待つ分だけで、同じ根本原因の項目を別々の周が実験し、木の数も増える

- **`e1` をいつも 1 本で回す形**: 同じ検出の出力から両方を回した 2 組で、1 本は 26 分 57 秒と 25 分 15 秒、2 本に分けると 18 分 34 秒と 21 分 57 秒だった。
  分けると、トークンは約 5.9 万と 9.1 万増える。仕込んだ不具合 6 つはどちらでも残った。枠を節約したい回は `--shared-tests` で 1 本にできる
- **`m1` を検出の後に回す形**: `m1` は 9〜11 分で、同時に走る検出の遅い 1 本 (23〜27 分) より先に終わる。並べても所要は延びない

`templates/part-exp.md` の「GUI のアプリを起動しない」の行は、codex の sandbox (seatbelt) の中の Electron が起動の途中で abort し、クラッシュレポートを残すので置いている
(`codex sandbox -- <Electron の実行ファイル>` で rc=134、sandbox の外では rc=0)。sandbox が WindowServer への接続を許すようになったら外す。

同じファイルには、ポートの待ち受け・Unix socket・ネットワークへの接続が拒まれることも書いてある。`codex exec -s workspace-write` (0.180.0) の中で試すと、3 つとも `Operation not permitted` だった。
Go の `httptest` は panic するので、サーバのテストが 1 本でも混ざるパッケージは、名前で絞らないと全部赤になる。
`-c sandbox_workspace_write.network_access=true` を渡せば 3 つとも通るが、渡さない: 周が走らせるテストや変異が、利用者の手元の DB や外のサービスに届く。

## テスト

`review/` のテストは、`$FAKE/<周の名前>/` の台本どおりに振る舞う偽の codex を、本物の `runtimeout`・`codex-usage-limit`・`main-checkout` と本物のプロンプトで起こす
(`review/fixture_test.go`)。本物の codex は使わない。本物で通すときは、小さな変更で `codex-review run` を 1 回打つ (枠を使う)。
