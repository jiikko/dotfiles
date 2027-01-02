# 1267 (bug): Markdown の hook が、textlint を起動できないときも記録を残さずに知らせを出さない

起票日: 2027-01-02

## 概要

Markdown を書いたときの hook と commit の後の hook は、textlint を起動できないとき (古い Node を指す repo の中など) も、記録を残さずに textlint の知らせを出さない。
本文は反証レビューの後に入れる。
