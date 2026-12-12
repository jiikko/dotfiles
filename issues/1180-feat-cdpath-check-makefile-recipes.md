# 1180 (feat): check-cdpath-capture が Makefile の recipe の cd の取り込みも見る

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-12〜）

起票日: 2026-12-10

## 概要

`bin/check-cdpath-capture` は shell script だけを見る。Makefile の recipe の `$$(cd <行き先> && …)` は、冒頭の「検出しないと決めた形」に「shell script ではないので見ない」として載っている。make の `$(shell cd <行き先> && …)` は名指しされていないが、Makefile を探さないので同じく見ない。
ところが make が起こす sh も CDPATH を受け継ぐので、shell script と同じ形で壊れる。今は利用側の repo の rule の文だけで守っている。

## 詳細

- 起きたこと (2026-12-10、ある macOS アプリの private repo): golden ファイルを作り直す Makefile の target が、今ある golden の一覧を `$$(cd <相対パス> && find . …)` で取っていた。
  CDPATH のある環境では cd が行き先を stdout に出し、その行が一覧に混ざって、golden が揃っていても「欠けた」と止めた。同じ recipe には、上書きできる make 変数で行き先を渡す `$$(cd "$$var" && pwd -P)` もあった (相対の値を渡すと値が 2 行になる)
- 測ったこと (macOS の `/bin/sh` と、`SHELL := /bin/bash` の recipe):
  - `$$(cd sub && pwd)` は CDPATH の側の `sub` へ移り、パスを 2 回出す
  - `$$(CDPATH= cd sub && pwd)` は手元の `sub` を返す
  - `$(shell cd sub && pwd)` も CDPATH の側へ移り、2 つのパスを空白でつないだ値になる
  - 行き先が `..`・`./`・`../sub`・絶対パスなら CDPATH を引かない
- 利用側の repo の rule には、「Makefile の recipe と `$(shell cd …)` も `CDPATH= cd` にする」を文で足した。機械では止まらない

## 対応方針

- 対象に Makefile (`GNUmakefile`・`makefile`・`Makefile`・`*.mk`) を足す。見るのは recipe の行の `$$(cd` と、どの行でもの `$(shell cd`。recipe の行はタブで始まる行のほか、ルール行の `;` の後にも書ける。`.RECIPEPREFIX` で別の字に変えた Makefile は、検出しない形に入れるか見分けるかを設計で決める
- dotfiles の lint の経路 (`scripts/check_cdpath_before_cd_capture.sh`) は一覧を作って `CHECK_CDPATH_FILES` で渡し、検査の探索を飛ばす。検査の対象を増やすだけでは dotfiles の lint に Makefile が載らないので、呼び出し元の一覧にも足し、入力ごとの下限 (今は入力ごとに数えている) に Makefile の分を足す。テストもその経路を通す
- 合格の形: `CDPATH= cd` / `CDPATH='' cd`、行き先が `/`・`.`・`..` で始まる (CDPATH を引かない)。変数の行き先 (`"$$var"`) は落とす (中身が相対になりうる)。行内の `cdpath: allow` は shell script と同じに扱う
- 冒頭の「検出しないと決めた形」から Makefile の行を外し、新しく検出しない形 (バックスラッシュの継続行で `$$(` の後に改行する・`define` の中・`include` 先の変数の展開) を書く。継続行は make が 1 つの recipe として sh に渡す有効な形なので、外すなら理由も書く
- `--min` の数に Makefile を入れるかは設計で決める (Makefile を持たない repo で、shell script の数の下限の意味を変えない)
- 利用側の repo の rule の文は、この検査が入ったら「機械で止まる」に書き換える

## 関連ファイル

- `bin/check-cdpath-capture` / `tests/bin/test_check_cdpath_capture.sh` / `scripts/check_cdpath_before_cd_capture.sh` (dotfiles の中の呼び出し元)

## 進捗

- [x] 設計 (Makefile の数え方・recipe の行の見分け方)
- [x] 実装とテスト (検出する形・合格の形・検出しない形を 1 件ずつ)
- [x] 実装をわざと壊して、足したテストが落ちることを確かめる

### 決めたこと (2026-12-12)

- recipe の行を見分けない: Makefile の全部の行 (コメントの行と `define`〜`endef` を除く) で `$$(cd` と `$(shell cd` / `${shell cd` を探す。
  タブ・ルール行の `;` の後・`.RECIPEPREFIX` を変えた recipe を、見分け方の誤りで取りこぼさないため。recipe の外に `$$(cd` を書く理由は無いので誤検出は起きにくい
- 合格の形は shell script と同じ: `CDPATH= cd` / `CDPATH='' cd`、行き先が `/`・`.`・`..` で始まる。変数の行き先 (`"$$var"`) は落とす。行内の `cdpath: allow` は許す
- `--min` は shell script の数だけに掛ける (Makefile を持たない repo で下限の意味を変えない)。Makefile の件数は最後の行に「うち Makefile N」と出す
- dotfiles の lint の経路 (`scripts/check_cdpath_before_cd_capture.sh`) は Makefile の一覧も `CHECK_CDPATH_FILES` に入れ、Makefile の下限を別に持つ (`CHECK_CDPATH_MIN_MAKEFILES`。今は 20。dotfiles の Makefile は 32 本)
- 検出しない形 (冒頭に書いた): バックスラッシュの継続行で `$$(` の後に改行する形・`define` の中・`include` 先や変数で組んだ置換・`unexport CDPATH` と同じ行の `unset CDPATH` による免除

### 検証

- 本物の make (3.81) を CDPATH つきで起こす oracle のテストを置き、検出する形が実際に 2 行・空白つなぎの値を出し、合格の形が手元の dir を返すことを確かめた
- dotfiles 全体で 551 ファイル (うち Makefile 32) に該当なし
- 変異 6 本 (Makefile の名前の判定 / `$(shell` の検出 / `.` で始まる名前の合格 / `define` の除外 / 2 つ目の置換 / lint の経路の配線) は、どれも想定したテストが落ちた
- 反証レビュー (opus、読み取りのみ、2026-12-12) — P2 1・P3 6:
  - 直した: P2 define の本文を丸ごと飛ばしていた (root の Makefile の recipe の主な書き方が `$(call)` で展開する define。本文も判定にかける) /
    P3 継続行 (`\`) を行ごとに読み、`$$(` の後の改行を見落とし、継続するコメントの次の行を赤にしていた (繋いでから判定する) /
    P3 wrapper が追跡しているファイルしか取らず、add の前の Makefile を手元で見ない (`--others --exclude-standard` を足した) /
    P3 Makefile の除外の説明に、shell の除外 (バッククォート・cd の前のコマンド・前置代入) と `!=` が当てはまることを書いた / P3 `$$( cd` のテストを足した。
    define と継続行は、直した判定をわざと外すとテストが落ちることを確かめた (上の `define` の除外の確かめは、除外をやめたので向きが逆になった)
  - 記録だけ: 行き先の判定の偽陽性 (`$(CURDIR)/x`・`$(dir $(abspath …))` は make が絶対パスに展開する・`~/x`・`${shell cd ..}`・make の行末コメント) は `cdpath: allow` で通す。
    `$$(cd '..'foo)` の素通りは作為的な形なので受け入れる
  - 決めていない: Makefile とみなす名前の集合を bin (`is_make`) と wrapper (`make_globs`) が別々に持つ。1 か所に寄せるかをユーザーに聞いている
  - 未確認: check-cdpath-capture を呼ぶ他の repo (my-products の各 repo の `make lint`) で、Makefile と `*.mk` が新しく対象になる。
    慣用句の `$(shell cd $(dir $(lastword $(MAKEFILE_LIST))) && pwd)` は赤になる。配る前に各 repo で 1 回回すか、赤になったら直す
