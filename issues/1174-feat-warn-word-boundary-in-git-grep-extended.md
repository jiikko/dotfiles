# 1174 (feat): `git grep -E` の正規表現に `\b` などを書いたら知らせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-17〜）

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
