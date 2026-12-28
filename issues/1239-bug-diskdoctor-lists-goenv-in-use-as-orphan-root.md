# 1239 (bug): diskdoctor が、使っている `~/.goenv` を「未参照のバージョンマネージャ root」に出す

起票日: 2026-12-29

## 概要

`~/.anyenv/envs/goenv` の中の symlink が `~/.goenv` の中身を指していると、Go の本体が `~/.goenv` にあるのに、`diskdoctor` は `~/.goenv` を未参照と読む。本文は反証レビューの後に入れる。
