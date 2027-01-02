# 1268 (test): make test-unit に textlint の lock を渡しても、textlint を動かすテストが選ばれない

起票日: 2027-01-02

## 概要

`make test-unit PATHS=…` に textlint の依存のファイル (`_claude/skills/ja-writing/textlint/` の `package.json`・`package-lock.json`) を渡しても、textlint を実際に動かすテスト 3 本が選ばれない。
本文は反証レビューの後に入れる。
