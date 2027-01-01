# 1261 (human): textlint を 16.2.6 に上げた後、ほかのマシンで ja-textlint を 1 回打つ

起票日: 2027-01-01
期限: 2027-01-08

## 概要

textlint の lock を変えると、pull したマシンでは、依存を入れ直すまで hook の textlint の知らせが出ない。マシンごとに `ja-textlint` を 1 回打つ。本文は反証レビューの後に入れる。
