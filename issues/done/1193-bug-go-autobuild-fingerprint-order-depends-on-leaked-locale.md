# 1193 (bug): go_autobuild の指紋のファイルの並びが、関数の中の local LC_ALL の後に残る locale で変わり、ビルドの直後でも「古い」になる

起票日: 2026-12-19

## 概要

`bin/lib/go_autobuild.zsh` は、入力のファイルの一覧を glob で取る (`"$root"/**/*.go(N)` など。`_go_autobuild_inputs`)。
その並びのまま指紋の文字列にして、`.autobuild.built` の記録と文字列で比べる (`_go_autobuild_stale`)。
glob の並びは照合順 (collation) で決まり、zsh 5.9 では関数の中の `local LC_ALL=en_US.UTF-8` が、関数から戻った後もその locale の照合順を残す。
embed の展開 (`_go_autobuild_embed_files`・`_go_autobuild_go_glob`) は `local LC_ALL=en_US.UTF-8` を持つ。
そのため、同じプロセスでこれを一度通った後に取った指紋と、通る前に取った指紋で、ファイルの並びが変わる。
照合順を決める `LANG` と `LC_COLLATE` が空の環境では (`LC_CTYPE` だけが UTF-8 の環境を含む。`LC_COLLATE=C` を置くと漏れない)、ビルドの経路が記録する指紋と、`go_autobuild_exec --no-build` が新しいプロセスで取る指紋が一致しない。
ビルドした直後でも「バイナリが古い」と判定される。

## 詳細

### 再現 (2026-12-19, zsh 5.9 arm-apple-darwin25.0.0, `LANG`・`LC_ALL`・`LC_COLLATE` は空)

```sh
cd ~/dotfiles/src/ja-writing
zsh -c 'f() { local LC_ALL=en_US.UTF-8; :; }; print -l check/hook*.go(N) | head -2; f; echo "LC_ALL=[$LC_ALL]"; print -l check/hook*.go(N) | head -2'
# check/hook.go / check/hook_bodies.go → f の後: LC_ALL=[] なのに check/hook_bodies.go / check/hook_process.go
```

`emulate -L zsh` を付けた関数でも同じ。

### 起きたこと

- dotfiles の新しい worktree で `make test` を回すと、3 本が赤になった (Claude Code の Bash ツールから。`LANG` が無い)
  - `tests/claude/test_ja_writing_hook.sh` (「3 回ビルドしても、ビルドしない形で ja-writing を起こせない」)
  - `tests/claude/test_ja_textlint_on_edit.sh`
  - `tests/bin/test_ja_textlint.sh`
- 本体の checkout でも同じ。`bin/ja-writing lint` でビルドした直後に、`go_autobuild_exec --no-build` が「no-build: バイナリが古い」で rc=2 を返す
- 記録の指紋と今の指紋は、入っているファイル・mtime・大きさが同じで、並びだけが違う。記録は `hook_bodies.go`・`hook_process.go`・`hook.go` の順で、今は `hook.go` が先
- ビルドの中で指紋を取る時点 (`_go_autobuild_build` の `built_fp`) でも `LC_ALL`・`LC_COLLATE`・`LANG` は空だった (関数を包んで出した)。値は戻っても、照合順は戻っていない

### 影響

- 本番の hook も何も言わずに止まる。`_claude/hooks/ja-writing-hook.sh` と `ja-textlint-on-edit.sh` は `--no-build` で起こし、古いと判定されると rc 0 で何もしない。
  `suggest-dupscan-for-symbol-grep.sh` は `-no-build` が断られると判定できない扱いになる。hook が走る環境に `LANG` が無いかは未確認
- `--no-build` で起こすテスト (上の 3 本) が赤になる
- `--async` で起こす道具 (glogx・treefiler・ratelimit・serial-run など) は、起動のたびに裏で作り直す。`go_autobuild_spawn_if_stale` の指紋は C の順、fork した builder の指紋は漏れた順になる (コードを読んだ推測。所要は未実測)
- `--no-build` でない起動でも、指紋が食い違う間は起動のたびに作り直す (未実測。毎回「building...」が出ることは本体の checkout で見た)
- 端末のように `LANG=ja_JP.UTF-8` などが入っている環境では、どちらの指紋も UTF-8 の照合順になるので起きない (未実測。この理屈で手元の端末で気づかれなかったと推測する)
- embed を持たない module でも起きる。`_go_autobuild_embed_files` は `local LC_ALL` を記録の有無を見る `return 0` より前に置くので、自分の stale の判定だけで照合順が漏れる。並びが C と UTF-8 で変わる名前 (`x.go` と `x_y.go`) があれば、どの module でも食い違う
- 漏れるのは作り直しと `--async` の経路。バイナリが無い初回の `_go_autobuild_build` は、指紋がプロセスで最初の glob なので C の順で記録する。初回の後の `embeds: changed` の作り直しから食い違う

## 対応方針 (案。着手時に決める)

- 案 A: 指紋を作る前にファイルの一覧を、locale に依らない順で並べ直す (`_go_autobuild_fingerprint` の中で `LC_ALL=C` を固定し、`(o)` で並べる)。並べるのは指紋を作る 1 か所なので、glob を書く場所が増えても直す所は増えない。
  ただし `local LC_ALL=C` も同じ形で照合順を漏らす (`LANG` の無い環境で残るのが C なので害は小さい)
- 案 B: `local LC_ALL=…` をやめて、locale を変える処理をサブシェルに閉じ込める。照合順が漏れる元を断つが、glob を書く他の場所 (これから書くものを含む) は守らない
- どちらの案でも記録の並びは変わるので、直した後の最初の起動で一度作り直す。記録の移行は要らない (作り直すだけ)。
  ただし `--no-build` で起こす hook は作り直さないので、人が `bin/ja-writing` などを 1 回打つまで何もしない。直した commit の後に作り直す手順を案内する
- 受け入れ条件:
  - `LANG` の無い環境で、ビルドの後の `--no-build` が rc=0 で起きる。`tests/claude/test_ja_writing_hook.sh` の 3 回の上限の手前で通る
  - 照合順が漏れた状態 (先に `local LC_ALL=en_US.UTF-8` を持つ関数を呼ぶ) と漏れていない状態で、同じ module の指紋が一致することをテストで固定する。
    テストは `env -u LANG -u LC_ALL -u LC_COLLATE` で回し、fixture に C と UTF-8 で並びが変わる名前を置く (書かないと、`LANG` のある端末や CI で、直す前の実装でも緑になる)。直す前の実装に戻すと赤になることを確かめる
  - `tests/bin/test_go_autobuild.sh` に「ビルドの後の `--no-build` が rc 0」を置く (ja-writing を通すテストより直接に固定できる。今の `LC_ALL=C sort` は embed の展開の結果を並べるだけで、指紋は並べていない)
  - 他の glob の並びに頼る箇所 (`bin/lib/go_autobuild.zsh` の外も) を、照合順で結果が変わる形で grep して挙げる

## 関連

- issue 1013 (done): embed の pattern を写すために `local LC_ALL=en_US.UTF-8` を入れた
- issue 1165 (done): 同じ 3 本の赤 (「3 回ビルドしても…」) と、pro-con の `--json` に混ざった「building...」(毎回作り直すことの傍証) を記録し、原因を確かめないまま 12-17 に緑で閉じた。
  この仕組みなら `LANG` の無い環境では毎回赤になるので、12-17 の緑は `LANG` のある環境だったと推測する (未確認)
- skill `cleanup-tmp-dir` の変更を push した木で `make test` を回して見つけた (2026-12-19)

## 関連ファイル

- `bin/lib/go_autobuild.zsh` の `_go_autobuild_inputs`・`_go_autobuild_fingerprint`・`_go_autobuild_stale`・`_go_autobuild_embed_files`・`_go_autobuild_go_glob`
- `tests/claude/test_ja_writing_hook.sh` (3 回ビルドする回避)

## 進捗

- [x] 方針を決める: 案 A。`bin/lib/go_autobuild.zsh` に `_go_autobuild_sort_bytewise` (`local LC_ALL=C` の下で `(@o)`) を足し、`_go_autobuild_fingerprint` が入力の一覧をそれに通してから指紋を作る
  - `local LC_ALL=C` も漏れるが、漏れて残るのは LC_* も LANG も空の区分だけで、そこはもともと C。LANG や LC_* があれば戻る (zsh 5.9 で実測。反証レビューも同じ結論)
  - 案 B (サブシェルに閉じ込める) は採らない。glob を書く他の場所を守らない
- [x] 実装とテスト (commit「fix(go_autobuild): 指紋のファイルの並びを C の照合順に固定し、漏れた locale で変わらないようにする (1193)」と「test(go_autobuild): 指紋がバイト順であることと、呼び出し側の LC_ALL=C でも変わらないことを見る (1193)」)
  - `tests/bin/test_go_autobuild.sh` の節「指紋のファイルの並びは locale に依らない」。locale の変数を外して回し、fixture に x.go と x_y.go を置く。
    前提 (この zsh で照合順が漏れる)・指紋がバイト順・漏れの前後と呼び出し側の LC_ALL (en_US.UTF-8・C) で指紋が同じ・作り直した直後の `--no-build` がそのバイナリを起こす、を見る
  - 変異 (bin/mutate-verify と使い捨ての worktree): 並べ直しを消す → 「照合順を漏らす関数を先に呼ぶと指紋が変わる」が赤。指紋の検査を外した上で並べ直しを消す → E2E の「--no-build が起こせない」が赤。
    `local LC_ALL=C` を外す → 「指紋の並びがバイト順でない」が赤
  - `make test` は LANG の無い環境で rc=0。前は赤だった `tests/claude/test_ja_writing_hook.sh`・`tests/claude/test_ja_textlint_on_edit.sh`・`tests/bin/test_ja_textlint.sh` が緑
- [x] 他に glob の並びに頼る判定: `bin/lib/go_autobuild.zsh` の中には無い (`.autobuild.embeds` は go list の出力の順、`_go_autobuild_sources_newer_than` の `-nt` は並びに依らない)。
  `scripts/tree_fingerprint.sh` は git status の順 (git がバイト順で並べる) で、locale に依らない。`src/` の Go に同じ指紋を計算して比べる実装は無い。関数の中で LC_ALL を変える箇所は go_autobuild の 2 つだけ
- 移行: 入れた後の最初の 1 回は、既存の `.autobuild.built` が全部「古い」と判定される (並びが変わる)。同期の道具は 1 回作り直し、`--async` の道具は裏で 1 回作り直す。
  `--no-build` で起こす hook (`ja-writing-hook.sh`・`ja-textlint-on-edit.sh`・`suggest-dupscan-for-symbol-grep.sh`) は、各マシンで `bin/ja-writing lint </dev/null` と `bin/dupscan --help` を 1 回打つまで何もしない。
  記録を並べ直して比べる互換の処理は足さない (1 回の作り直しで済むことに恒久の分岐を足さない)
- 反証レビュー (opus 2 本): 壊す・回帰の観点では、指紋を食い違わせる手順は見つからなかった (module 4・locale 6 通り・事前の状態 3 通りで指紋が一致)。素通りの観点の P1 (`local LC_ALL=C` を外しても 3 つの検査が緑) は、バイト順と LC_ALL=C の検査を足して直した。
  P3「前提の確認が漏れを直した zsh で常に赤になる」は採らない (前提が崩れたらテストを見直す合図として落とす。理由はテストのコメント)
- 残り (範囲の外): 冒頭のコメントの「実測 0.66ms」に対し、反証レビューの計測では指紋 1 回が 60〜88ms だった (この修正の前からの値。並べ直しの分は 1〜1.5ms)。未実測で直していない
