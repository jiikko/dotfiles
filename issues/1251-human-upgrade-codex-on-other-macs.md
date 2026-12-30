# 1251 (human): ほかの Mac の codex を 0.180.0 以上に上げる

起票日: 2026-12-31
期限: 2027-01-14

## 概要

1243 で、codex を起こすコードと skill の effort の指定を `--effort` に替えた。`--effort` があるのは codex 0.180.0 (2026-12-23 公開) からで、
それより古い codex では、`codex-review`・`codex-run`・`codex-fanout` と、skill の `codex exec` が引数の誤りで落ちる見込み (古い codex での実測はしていない)。

## 人が要る理由

1243 を作業した Mac は 0.180.0 だった。ほかの Mac のバージョンは、そこからは読めない。

## 手順

codex を使う Mac ごとに、dotfiles を pull した後で次を打つ。

1. `codex --version` を見る。0.180.0 以上なら、その Mac は済み
2. 古ければ `brew upgrade --cask codex` で上げる
3. `codex exec --help | grep -- --effort` に `--effort <LEVEL>` の行が出ることを見る

全部の Mac で済んだら done へ移す。上げても `--effort` が出なければ、1243 を open に戻す。
