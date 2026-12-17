# 1174 (feat): `git grep -E` の正規表現に `\b` などを書いたら知らせる

起票日: 2026-12-07

## 概要

macOS の `git grep -E` (`--extended-regexp`) では、`\b`・`\<`・`\>`・`\w`・`\s` が語の境界・文字の種類として効かない (下の実測では、どの行にも当たらなかった。
処理系によっては別の文字として扱われてたまたま当たることもあり、当たらない形だけとは限らない)。エラーは出ず、当たらなければ rc は 1 (該当なし) なので、
空の結果を「該当 0 件」と読み、不在を根拠にした判断を誤る。Bash の PreToolUse の hook で、この形を打つ前に知らせる。

出典: obaket の retro 1791 の項目 2 (切り出し先: dotfiles の新規 issue。機械で止められるか: hook)。

## 実測 (2026-12-07、git 2.53.0、macOS。obaket の origin/master の `shared/` で、在る名前 `SingleConnectionRepository` を引いた。数は当たったファイルの数)

| 書き方 | `-E` | `-G` |
|---|---|---|
| `\bSingleConnectionRepository\b` | 0 | 34 |
| `\<SingleConnectionRepository\>` | 0 | 34 |
| `Single\wonnectionRepository` | 0 | 34 |
| `struct\sSingleConnectionRepository` | 0 | 1 |
| `Single[[:alpha:]]onnectionRepository` | 34 | 34 |

- `-w -E 'SingleConnectionRepository'` と `-P '\bSingleConnectionRepository\b'` は 34
- `git -c grep.patternType=extended grep '\b…\b'` と、`-E -e 'zzzz' -e '\b…\b'` (`-e` を 2 つ) も 0
- 前例: dotfiles の issue 821 で、`git grep -E` の `\s` がインデントしたコメントを数え落とし、表の数が過少になった
- 踏んだ回数: obaket の 1 つのセッション (retro 1791) で 2 回。1 回目は適合する型を数える grep で、出力が丸ごと空だったので気づいた。
  2 回目は置き換える名前の衝突を調べる grep で、宣言が 0 件と出た。canary (在るはずの型) が 1 件と出たので気づいた

## 対応方針 (案)

- PreToolUse (Bash) の hook を足す。コマンドに `git grep` (`git -C <dir> grep` を含む) があり、`-E` / `--extended-regexp` が付いていて、
  引用符の中の pattern に `\b` `\<` `\>` `\w` `\W` `\s` `\S` があれば知らせる (止めない)。`-E` の代わりに `-c grep.patternType=extended` が付いた形と、
  `-e` で並べた全部の pattern も見る。案内は `-w`・`-P`・`-G`・`[[:alpha:]]` / `[[:space:]]` のどれかへの書き換え
- 誤爆を避ける: バックスラッシュそのものを探す `\\b` (バックスラッシュが 2 つ続く形) と、`[...]` の中の出現は知らせない
- 置き場所と書き方は、既存の Bash 向けの hook (`_claude/hooks/suggest-dupscan-for-symbol-grep.sh` が引用符の中の `\b` を読んでいる) に倣う。
  同じ hook に足すか別の hook にするかは、それを読んでから決める
- 検出しない形を hook の冒頭に書く (変数に入れた pattern・引用符の外の pattern・`git log -G` / `--pickaxe-regex`・設定ファイルで `grep.patternType` を extended にした repo など)。
  どれも、知らせが出ないだけで、今と同じく誤る (今より悪くはならない)

## 受け入れ条件

- 上の表の 4 つの書き方 (`-E` で 0 になるもの) を含むコマンドで知らせが出る。`-c grep.patternType=extended` の形と、`-e` を 2 つ並べた 2 つ目に書いた形でも出る
- `-G`・`-P`・`-w` だけのコマンド、`\\b` (バックスラッシュそのもの) と `[\s]` (文字クラスの中)、`git grep` 以外の `grep -E '\b…'` では出ない (テストで固定する)
- hook を外す・pattern の検出を外す変異で、上のテストが赤になる

## 関連

- obaket の retro 1791 (起票元)
- dotfiles の issue 821 (同じ挙動の前例)
- `_claude/hooks/suggest-dupscan-for-symbol-grep.sh` (引用符の中の pattern を読む既存の hook)

## 反証レビュー (codex、2026-12-07)

- P2「どの行にも当たらない」は一般化しすぎ → 実測の環境に限り、別の文字として当たる処理系もあると書いた
- P2 `\\b` と文字クラスの中を知らせると誤爆する → 知らせない形として方針と受け入れ条件に入れた
- P2 複数の `-e` と `grep.patternType=extended` を外すと取りこぼす → 実測で同じく 0 件だったので、検出の範囲に入れた
- P3 issue 821 に同じ挙動の前例がある → 関連と実測の節に足した
- 反証できなかった: 実測の表の数 (obaket の repo で測った値で、dotfiles からは測り直せない)

## 進捗 (2026-12-17)

- [x] hook `_claude/hooks/warn-ere-word-boundary-in-git-grep.sh` を足し、`_claude/settings.json` の PreToolUse(Bash) に配線した。判定と検出しない形は hook の冒頭
- [x] 引用符の外の `;` `&&` `|` などで割る `split_shell` を、dupscan の hook (`suggest-dupscan-for-symbol-grep.sh`) から `_claude/hooks/lib/shell_split.py` へ移し、2 つの hook で共有した。
  python の hook は `python3 -I` で起こすので `sys.dont_write_bytecode = True` が要る (無いと lib に `__pycache__` ができ、他の hook のテストが赤になる)。lib が無いときは 2 つの hook とも stderr に warn を出す
- [x] テスト `tests/claude/test_warn_ere_word_boundary_in_git_grep.sh`: 手で選んだ形のほかに、本物の `git grep` を oracle にした差分の検査 (モードを決めるオプションと設定の組み合わせ 54 通りを git に通し、git が ERE と読んだ形だけで知らせが出ること)
- [x] 受け入れ条件: 上の表の 4 つの書き方・`-c grep.patternType=extended`・2 つ目の `-e` で出る。`-G`・`-P`・`-w`・`\\b`・`[\s]`・git 以外の `grep -E` で出ない。hook の配線を外す・検出を外す変異で赤 (変異は下)

### 概要の訂正 (git 2.55 で実測)

- `-E` の下の `\b` `\s` `\w` `\d` `\<` などは「どの行にも当たらない」のではなく、文字そのもの (b・s・w・d・<) として当たる (`foo\b` は foobar に、`foo\s` は foos に当たる)。
  上の表が 0 件だったのは、その文字が続く行が無かったため。どちらにしても結果は誤るので、知らせの文をこの形にした
- `\B` `\d` `\D` も同じ (`-G` は全部を解する)。`-P` は `\<` `\>` を解さない (文字の `<` `>` として当たる) ので、知らせは `-P` を `\<` `\>` 以外にだけ勧める
- 方言の決まり方 (git もこの順で決める): モードのオプション (`-E` `-G` `-P` `-F`、曖昧でない省略形を含む) は最後に書いたものが効き、`--no-` を付けたものは指定を外し、そのときは `grep.patternType` を見ずに `grep.extendedRegexp` だけで決まる。
  オプションが無ければ `grep.patternType`、それも無ければ `grep.extendedRegexp` (0 でない整数も真。`-c key=` の空は偽、`=` の無い `-c key` は真)。`-f` があると位置引数は pathspec になる。`--` の直後の語は、pattern がまだ無ければ pattern になる

### 敵対的レビュー (opus、読み取りのみ)

- 1 周目: 再現 7 件をすべて直した。`--` の直後の pattern / `\d` `\D` `\B` / 先頭の `if` `!` `{` `command` と `$(`・`VAR=$(` の中 / 知らせの文の「rc=1 の 0 件」 / `-c grep.extendedRegexp` /
  偽陽性 2 件 (`-f` のときの位置引数・`--no-extended-regexp`) / lib が無いとき何も言わずに止まる。dupscan の hook の書き換えに回帰なし
- 2 周目: 再現した形をすべて直した。二重引用符の中の `"$(git grep …)"`・バッククォート・`<(…)` / 知らせの文の「0 件になる」 / `--no-fixed-strings` `--no-basic-regexp` / 長いオプションの省略形 (`--basic`) /
  `grep.extendedRegexp=2` / `-O<pager>` の値の中の `m` を `-m` と読む
- 3 周目: P1 は壊せなかった。再現した形をすべて直した
  - 偽陽性: 単一引用符の中・`\$(` の中の文字列 (commit の message など) も置換として読んでいた。shlex の後の語では引用の出所が分からないので、
    元の文字列を引用符を見ながら走査する形 (`substitutions`) に書き直した
  - 値を取る長いオプションの省略形 (`--max-c 5`) / `-c grep.extendedRegexp=` の値の読み方 (16 進・符号・単位。`key=` は偽で `key` は真。git 2.55 で実測) /
    環境変数 (`GIT_CONFIG_COUNT`)・`--config-env` を検出しない形に追記 / テストの oracle が bash 3.2 で偽の赤になる・人の global の設定を読む
- 4 周目: 3 周目の差分で入った回帰は無し (乱数の入力 800 本で例外 0 件)。以前から素通りしていた形のうち、`--no-*` と設定の組み合わせ・行継続・`$'…'` の後ろの置換・
  値を別の語に取る git の大域オプション (`--config-env` など) を直した。`&` `|&`・`case` の枝・`$((git …))`・引用しない heredoc の本文は「検出しない形」に、
  コメントの中の `;` で余分に知らせる形は hook の冒頭に書いた (共有の lib の区切り方かシェルの構文の読み方を変えないと直せない)
- 5 周目: 4 周目の行継続の直し (全体から `\`+改行を外す) が回帰を 3 件作った (`\` で終わるコメントの次の行・`\\`+改行の次の行を読まない、単一引用符の中で余分に知らせる)。
  引用符・コメント・`\\` を見て外す走査 (`join_continuations`) に直した。`--no-*` の直し・`$'…'`・大域オプションは壊せなかった
- 6 周目: 5 周目の直し (`join_continuations`。引用符・コメント・`\\` を見て行継続を外す走査) が回帰を 4 件作った (二重引用符の中の置換の `"it's"`・`&&#` の後のコメント・
  `$'…'` の中の `\'`・行継続の後の `#`)。引用とコメントの読み方をもう 1 つ持つと、bash との食い違いが周ごとに出るので、走査をやめ、
  外さない読み方と全体から外す読み方の両方を見て知らせを合わせる形にした (どちらの読み方も、もう片方が取りこぼす形を拾う。単一引用符の中の `\\`+改行で余分に知らせる形は冒頭に書いた)
- 7 周目: 2 通りの読み方を合わせた形が作った偽陽性 2 件 (行継続の次の行を字下げせずにモードのオプションで始めた形・二重引用符の中の `\\`+改行) と、
  以前からの取りこぼし 1 件 (`\` で終わる行末のコメントの次の行) を再現した。どれも直さず、冒頭の「知らせが余分に出る形」「検出しない形」に書いた
- 打ち切りの判断 (adversarial-review の §8): この hook は止めずに知らせるだけで、誤ったときに起きるのは知らせが 1 回余分に出る・出ないことだけ。
  5〜7 周目に残った指摘は、どれも引用・コメント・行継続の読み方の端の形で、普段の書き方 (`-nE 'x\b' -- \` 改行 `'*.go'`・`-e \` 改行・`-C dir \` 改行 `grep`) は bash と一致した。
  引用とコメントの読み方を足して直すと、5・6 周目のように bash と食い違う別の形が出る。
  再提起の条件: 普段の書き方 (Claude の Bash の実際のコマンド) で、知らせの漏れか余分を実測で示すこと

### 変異 (`mutate-verify-list`。ねらった検査で赤)

- 1 周目の前: 検出を外す・最初のモードを採る・括弧の中を見ない・配線を外す・bytecode を書く・`\\b` を `\b` と読む の 6 本
- 1 周目の直し: `--` の直後・`-f`・先頭の語・引数の `$(`・`--no-extended-regexp`・`grep.extendedRegexp`・`patternType` との優先・`\d` `\D` `\B`・lib の warn の 9 本
- 2 周目の直し: 引用の中の置換・バッククォート・`--no-` の否定・省略形・`-O<pager>`・整数の真偽値・`\d` の 7 本。`-O<pager>` は初めテストの入力 (`-Ocat`) が値を取る文字を含まず緑だったので、`-Ovim` に直して赤を確かめた
- 3 周目の直し: 単一引用符・エスケープ・コメント・置換の中へ入る・先頭の語・値を取るオプションの省略形・`key` と `key=`・16 進の 8 本
- 4 周目の直し: `--no-*` の後の設定の読み方・行継続・`$'…'`・`--config-env` の 4 本。5 周目の直し: 行継続を素朴に外す形 (`replace`) へ戻す・外さない の 2 本
- 6 周目の直し: 外す読み方だけ・外さない読み方だけ の 2 本 (それぞれが、もう片方だけが拾う形のテストで赤)
- テストは bash 5 と `/bin/bash` 3.2 の両方で 122 件が緑

### 検出しない形 (意図した射程。hook の冒頭と同じ)

- pattern を変数・引用符の外・`$'…'`・`-f <file>` で渡した形 / `sh -c`・`xargs`・`time` の後 / `git log -G` / 設定ファイルで方言を決めた repo / git 以外の `grep -E` / python3・jq が無い環境

### 残り

- [x] 敵対的レビュー (7 周) の結果を反映する
- [x] `make test` (fb1c753db で rc=0)・`bin/land` (master の e0e924295)・done へ送る
- 寄せない (ユーザー決定 2026-12-17)。次の 2 件は挙動を変えない寄せの候補だったが、行わない:
  - git grep の起動を読む判定 (頭の語を外す・git の大域オプションを飛ばす) が、dupscan の hook (`suggest-dupscan-for-symbol-grep.sh` の `from_segment`) と別々に書かれている
  - シェルの字句を読む関数 (`substitutions`・`matching_close`) を、`split_shell` と同じ `_claude/hooks/lib/shell_split.py` へ移せば、ほかの hook も使える
