# 1238 (bug): 言語の設定が無い環境で、日本語名のアプリ・swap・worktree を「使われていない」と読む

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-29〜）

起票日: 2026-12-29

## 概要

`mac-uninstall`・`mac-healthcheck`・`tmpclean`・pro-con は、動いているか・開かれているかを lsof と ps の出力で見分ける。言語の設定 (`LANG`・`LC_ALL`・`LC_CTYPE`) が無い環境では、
lsof は ASCII 以外の字を `\xNN` に、ps は `M-f` のような形に書き換えて返す。返ってきた行をそのまま path と比べているので、日本語の名前を見落とす。

## いつ起きるか

- **Claude のデスクトップアプリから起こしたセッションで起きる**。2026-12-29 に動いていた 4 本とも、process の環境に言語の設定が無かった。Claude Code の Bash に `LANG` が無かった記録もある
  ([1059](done/1059-bug-ruby-json-parse-fails-without-utf8-locale.md)・[1193](done/1193-bug-go-autobuild-fingerprint-order-depends-on-leaked-locale.md))。`mac-uninstall`・`mac-healthcheck`・`tmpclean` は skill から打つ道具なので、ふだんの使い方で当たる
- 端末から起こしたセッション (同じ日の 11 本) は、`_zshrc` の `LANG=ja_JP.UTF-8` を持つので、日本語の名前を見落とさない
- `\`・制御文字・ZWJ (U+200D) などを含む名前は、lsof が UTF-8 の設定でも書き換えるので、どの環境でも見落とす (2026-12-29 に本物の lsof で実測)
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
- `src/doctor/disk/guard.go`: `liveTextPaths` は元の字に戻し (`unescapeLsofName`)、`appIsLive` は pid だけを読む
- `src/doctor/health/net.go` は path を読まず、`tests/tmux/lib/kill_socket.sh` は pid だけを読む
- ps を読むほかの所は、時刻・pid・英字の道具名だけを見る。path を見るのは次の 2 つで、守りには使っていない
  - `src/doctor/health/apps.go` の `appKey`: 日本語名のアプリの Helper を、本体の常駐量に足さない (表示だけ)
  - `src/pro-con/leavecmd.go` の `popupSocket`: 道具が自分で作った一時の dir の path を読むので、`TMPDIR` に日本語が入らない限り外れない

## 対応方針

- lsof の行を読み込む所で、元の字に戻す。`guard.go` の `unescapeLsofName` がその処理で、日本語・`\`・タブ・ZWJ が戻る。Go の 3 か所と `guard.go` で使う置き場を 1 つ決めて移す
  - 比べる所ではなく読み込む所で戻すのは、`runningPaths` が lsof の行・ps の行・symlink を解いた path を 1 つの一覧に混ぜ、`runningBundle` がその path を開いて `Info.plist` を読むから。`lsofCwds` の path は、残す理由の文にも出る
  - 残る制約: ESC のように `^X` の形になる制御文字は戻らない (名前に元からある `^` と区別できない)。そこまで守るなら、`src/tmpclean/live.go` の `lsofInC` と `lsofForm` のように、lsof を C locale で起こして path の方を同じ形に直す
- ps は書き換え方が違う。`runningPaths`・`collectProcNames`・`appKey` が読む ps は、`LC_ALL=en_US.UTF-8` を渡して起こせば、日本語の字がそのまま返る (実測)
- `scripts/tmux_reap_orphan_servers.sh` は、`\` を含む path を、相対 path と同じく「確かめられない」ものとして止めない

## 受け入れ条件

- [ ] 日本語名の実行ファイルを動かし、`LC_ALL=C` と、言語の設定が無い環境で、動いていると読むテスト (本物の lsof と ps)
- [ ] 日本語名の swap を同じ 2 つの環境で、`\` を含む名前の swap を `ja_JP.UTF-8` で開き、どれも「開かれていないもの」に数えないテスト
- [ ] path に日本語を含む dir を作業ディレクトリにしたプロセスを、同じ 2 つの環境で見つけるテスト
- [ ] 日本語名のプロセスが動いている間、`$TMPDIR` の直下の同じ名前の dir を、同じ 2 つの環境で候補に入れないテスト
- [ ] 日本語を含む path の socket を持ち、client の繋がっていない生きたサーバを、同じ 2 つの環境で孤児に数えないテスト (隔離した tmux)
- [ ] 直した後に、lsof と ps を読む所を数え直し、ほかに残っていないことを確かめる

## 関連

- [1237](done/1237-retro-nvim-input-gone-sources-2026-12-28.md) の 1 (見つけた経緯)
