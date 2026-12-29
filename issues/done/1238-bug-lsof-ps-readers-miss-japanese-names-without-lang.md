# 1238 (bug): locale の設定が無い環境で、日本語名のアプリ・swap・worktree を「使われていない」と読む

起票日: 2026-12-29

## 概要

`mac-uninstall`・`mac-healthcheck`・`tmpclean`・pro-con は、動いているか・開かれているかを lsof と ps の出力で見分ける。locale の設定 (`LANG`・`LC_ALL`・`LC_CTYPE`) が無い環境では、
lsof は ASCII 以外の字を `\xNN` に、ps は `M-f` のような形に書き換えて返す。返ってきた行をそのまま path と比べているので、日本語の名前を見落とす。

## いつ起きるか

- **Claude のデスクトップアプリから起こしたセッションで起きる**。2026-12-29 に動いていた 4 本とも、process の環境に locale の設定が無かった。Claude Code の Bash に `LANG` が無かった記録もある
  ([1059](1059-bug-ruby-json-parse-fails-without-utf8-locale.md)・[1193](1193-bug-go-autobuild-fingerprint-order-depends-on-leaked-locale.md))。`mac-uninstall`・`mac-healthcheck`・`tmpclean` は skill から打つ道具なので、ふだんの使い方で当たる
- 端末から起こしたセッション (同じ日の 11 本) は、`_zshrc` の `LANG=ja_JP.UTF-8` を持つので、日本語の名前を見落とさない
- `\`・制御文字・ZWJ (U+200D) などを含む名前は、lsof が UTF-8 の locale でも書き換えるので、どの環境でも見落とす (2026-12-29 に本物の lsof で実測)
- これらの道具を launchd や cron から起こす設定は、この repo に無い

## 起きること

ASCII の名前と日本語の名前の物を 1 つずつ用意し、`ja_JP.UTF-8`・`LC_ALL=C`・3 つとも無い環境で、表の上の 4 つの関数に本物の lsof と ps を読ませた (2026-12-29)。
`ja_JP.UTF-8` では両方を見つけ、残りの 2 つでは日本語の方だけを見落とした。5 つ目は、lsof が socket の path を書き換えて返すことだけを確かめた。

| 場所 | 起きること |
|---|---|
| `src/doctor/uninstall/inventory.go` の `runningPaths` | 動いている日本語名のアプリを、動いていないと読む。`mac-uninstall` が動いているアプリを断る 3 つの判定 (`plan.go` の `itemsFor`) は、どれもこの一覧を使うので、動いたまま片付けが進む。手で入れたアプリと App Store のアプリは本体がゴミ箱へ移り (戻せる)、cask のアプリは `brew uninstall` が消す (入れ直しが要る)。計画を作る所までは流していない |
| `src/doctor/health/apps.go` の `openFilesIn` | nvim が開いている日本語名の swap を「7 日より古く開かれていないもの」に数え、ゴミ箱へ移す案内を出す。道具が自分で移すことはない |
| `src/pro-con/worktreecmd.go` の `lsofCwds` | path に日本語を含む worktree で動くプロセスを見落とす。worktree を残す理由の 1 つ (`wtclean/judge.go` の「その中を作業ディレクトリにしたプロセスが居る」) が外れる |
| `src/tmpclean/live.go` の `collectProcNames` | `$TMPDIR` の直下の、動いているプロセスと同じ名前の dir を残す守りが、日本語の名前では外れる。3 日より古く、中のファイルが開かれていなければ、ゴミ箱へ移す候補に入る (移すのは承認の後) |
| `scripts/tmux_reap_orphan_servers.sh` | socket の path に日本語を含み、client の繋がっていない生きた tmux サーバを、socket が消えた孤児と読んで止める (コードから読んだだけ)。起こすのは対話シェルの `tt` だけで、そこには `LANG` がある |

lsof と ps を読む所は、2 通りの数え方で全部挙げた。残りは次のとおり。

- `src/tmpclean`: 開かれているファイルの一覧を取る `collectOpen` は 2026-12-28 に直した。ほかの所は、書き換わった字があれば判定できないものとして止めるか残し、または出力が在るかだけを見る
- `src/doctor/disk/guard.go`: `liveTextPaths` は元の字に戻し (`unescapeLsofName`。直した後は `proctree.UnescapeLsofName`)、`appIsLive` は pid だけを読む
- `src/doctor/health/net.go` は path を読まず、`tests/tmux/lib/kill_socket.sh` は pid だけを読む
- ps を読むほかの所は、時刻・pid・英字の道具名だけを見る。path を見るのは次の 2 つで、守りには使っていない (この数え方には漏れがあった。「進捗」の「数え直し」)
  - `src/doctor/health/apps.go` の `appKey`: 日本語名のアプリの Helper を、本体の常駐量に足さない (表示だけ)
  - `src/pro-con/leavecmd.go` の `popupSocket`: 道具が自分で作った一時の dir の path を読むので、`TMPDIR` に日本語が入らない限り外れない

## 対応方針

- lsof の行を読み込む所で、元の字に戻す。`guard.go` の `unescapeLsofName` がその処理で、日本語・`\`・タブ・ZWJ が戻る。Go の 3 か所と `guard.go` で使う置き場を 1 つ決めて移す
  - 比べる所ではなく読み込む所で戻すのは、`runningPaths` が lsof の行・ps の行・symlink を解いた path を 1 つの一覧に混ぜ、`runningBundle` がその path を開いて `Info.plist` を読むから。`lsofCwds` の path は、残す理由の文にも出る
  - 残る制約: ESC のように `^X` の形になる制御文字は戻らない (名前に元からある `^` と区別できない)。そこまで守るなら、`src/tmpclean/live.go` の `lsofInC` と `lsofForm` のように、lsof を C locale で起こして path の方を同じ形に直す
- ps は書き換え方が違う。`runningPaths`・`collectProcNames`・`appKey` が読む ps は、`LC_ALL=en_US.UTF-8` を渡して起こせば、日本語の字がそのまま返る (実測)
- `scripts/tmux_reap_orphan_servers.sh` は、`\` を含む path を、相対 path と同じく「確かめられない」ものとして止めない

## 受け入れ条件

- [x] 日本語名の実行ファイルを動かし、`LC_ALL=C` と、locale の設定が無い環境で、動いていると読むテスト (本物の lsof と ps) → `src/doctor/uninstall/running_live_test.go`
- [x] 日本語名の swap を同じ 2 つの環境で、`\` を含む名前の swap を `ja_JP.UTF-8` で開き、どれも「開かれていないもの」に数えないテスト → `TestNvimSwapSeesOpenSwapWithRewrittenName`
- [x] path に日本語を含む dir を作業ディレクトリにしたプロセスを、同じ 2 つの環境で見つけるテスト → `TestLsofCwdsFindsRewrittenPaths`・`TestWorktreeCleanKeepsBusyWorktreeUnderJapaneseDir`
- [x] 日本語名のプロセスが動いている間、`$TMPDIR` の直下の同じ名前の dir を、同じ 2 つの環境で候補に入れないテスト → `TestDirNamedLikeRunningJapaneseProcessIsKept`
- [x] 日本語を含む path の socket を持ち、client の繋がっていない生きたサーバを、同じ 2 つの環境で孤児に数えないテスト (隔離した tmux) → `tests/tmux/test_reap_orphan_servers.sh` のケース G
- [x] 直した後に、lsof と ps を読む所を数え直し、ほかに残っていないことを確かめる (「進捗」の「数え直し」)

## 進捗

2026-12-29 に直した。commit は次の 4 つ。

- `fix(doctor,pro-con,tmpclean): locale の設定が無い環境でも、日本語の名前のアプリ・swap・worktree を使用中と読む`
- `fix(tmpclean): 名前がバージョン番号の claude を、生きているセッションに数える`
- `fix(pro-con): worktree の片付けが、途中で作り直された dir と symlink の先のもう無い dir を「中ではない」と読まないようにする`
- `docs(tmpclean,proctree): 名前で見分けられないプロセスにスクリプトを足し、proctree の説明に ps と lsof の読み取りを入れる`

直した形は対応方針のとおり。lsof の行は読み込む所で元の字に戻し、ps は UTF-8 の locale を渡して起こす。置き場は `src/proctree` (`UnescapeLsofName`・`PSLocale`) で、
本物の lsof と ps を locale の設定が違う 3 つの環境で読むテストの道具 (`src/proctree/localetest`) も同じ所に置いた。

作業とレビューの中で見つけて、一緒に直したもの:

- `tmpclean` は、ps が ucomm の右を空白で 16 バイトまで埋めて返すのを落としていなかった。どの環境でも、16 バイトに満たない名前を 1 度も照合できず、
  名前がバージョン番号の claude も数えていなかった
- pro-con の `worktree clean` は、濁点のあるフォルダの下で、lsof の綴り (濁点を分ける) と git の綴り (まとめる) が合わず、どの環境でもプロセスを見落としていた。
  在る所は実体 (`os.SameFile`)、もう無い所の名前だけは綴りで比べる形にした (`within`)。所要は worktree 1 個につき 4.0 ms → 6.9 ms (cwd 916 本。3 つの形を交互に 4 回)
- 状態の置き場が相対パスのとき ($XDG_STATE_HOME が相対パス)、`worktree clean` の消す前の守りが重なりを断っていなかった (着手前から)。相対パスの置き場は断るようにした
- `tmpclean` の「動いているプロセスと同じ名前」にも、同じ綴りの見落としがあった。文字列で比べず、名前を `$TMPDIR` の中で引く
- 表示: pro-con の PG のコマンド、`mac-healthcheck` の 16 バイトで切れた名前、`tmpclean` の断りの文

数え直し: 上の「path を見るのは次の 2 つ」には、`tmpclean` の `collectLive`・pro-con の `dispatcher/doing.go`・`_zshrc` の `puma_ps` が漏れていた。前の 2 つは直した。
`puma_ps` は表示だけで、起こす対話シェルには `LANG` があるので直していない。`appKey` は、読んでいる ps を直したので一緒に直った。`popupSocket` は上に書いた理由でそのまま。

反証レビュー (opus) は 4 周。P1 は無し。

| 周 | 見せたもの | P2 | P3 |
|---|---|---|---|
| 1 | 全部 | 2 件とも直した (綴りの違うフォルダの worktree を消す・バージョン番号の claude を 1 度も数えていない) | 6 件と、読んだだけの指摘 4 件 |
| 2 | 1 周目の直し | 1 件を直した (`within`。もう無い worktree の session の記録が残り続ける・テストの置き場が空のときに cwd の下を許す) | 7 件 |
| 3 | 2 周目の直し (`within`) | なし | 6 件。うち 5 件を直した (相対パスの状態の置き場・途中で作り直された dir・symlink の先のもう無い dir・テストの漏れ・文書の食い違い) |
| 4 | 3 周目の直し | 1 件は記録だけ (綴りも違う path で、判定の途中に作り直された dir。下) | 3 件。2 件を直した (大小を区別する volume で落ちるテスト・所要の測り方)。切れた symlink の先は記録だけ (下) |

採らなかった指摘 (もう一度出すなら、括弧の中を崩す実測を添える):

- SJIS などの locale で `UnescapeLsofName` が別の名前を返す (この repo の道具を SJIS の locale で起こす環境が無い。関数の説明に前提を書いた)
- argv[0] を書き換えて動き、名前が 16 バイトを超えるプロセスと、改行を含む名前を見落とす (ps のどの列にも名前が出ない。`src/tmpclean/README.md` の「検出しないもの」)
- 制御文字の扱いが shell と Go で違う (`^` は名前に元からある字と区別できない。shell の道具はサーバを止めるので、確かめられなければ止めない)
- 親が先に終わった内蔵の検索を claude に数え、`session` の種類が止まる (止まる方を選んだ。名前だけで拾ったものを飛ばすと、argv[0] を変えた claude のセッションを消しうる)
- もう無い名前どうしで濁点の書き方が違うもの・切れた symlink の先を「中」と読めない (綴りで比べるしかない所。`within` のコメントに書いた)。
  worktree の中の symlink の先にある、切れた symlink だけは、3 周目の直しで「中」から「外」に変わった (乱数の 400,000 組のうち 2 組)。lsof は実体の path を
  返すので、プロセスの cwd はこの形にならない。`claude agents` の cwd がこの形になるかは確かめていない
- 綴りも違う path で、判定の 2 回の `os.Stat` の間に dir が作り直されると「外」と読む (作り直し続けながら 12,140 回判定して、大小だけの違いで 168 回)。
  一覧と消す直前の 2 回判定するので、2 回とも当たらなければ消さない

4 周目の直しは判定を変えていないので、5 周目は回していない (答えが変わらないことを、乱数の transcript 4,000 本で確かめた)。

直していないもの: pro-con には、path を綴りで比べる所がほかにも残る。どれも「片付かない」向きで、消しすぎる向きではない。

- `wtclean` の `scanRepo`・`Judge`: 設定の repo を、濁点を分けた綴りで書くと、その repo の worktree が「git の worktree として登録されていない」になり、
  1 つも片付かない (レビューで再現)
- `wtclean` の `jobOf` (`worktreePath` の照合)・`worktreeLeft`: 同じ綴りの違いで、session の記録が残り続ける (`jobOf` は再現、`worktreeLeft` は読んだだけ)
- `dispatcher` の `samePath`・`runner.go` の `isUnder`: 濁点の綴りが違う repo で、PG を自分のものと認識しない恐れ (読んだだけ)

## 関連

- [1237](1237-retro-nvim-input-gone-sources-2026-12-28.md) の 1 (見つけた経緯)
