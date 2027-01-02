# 1269 (bug): bin/ja-textlint が、textlint を起動できない形で残った依存のフォルダを入れ直せない

起票日: 2027-01-02

## 概要

依存のフォルダ (`~/.cache/ja-textlint/<lock の hash>/`) が textlint を起動できない形で残っていると、`bin/ja-textlint` は起動のたびに `npm ci` を走らせ、入れ直したものを使わずに捨てる。
本文は反証レビューの後に入れる。
