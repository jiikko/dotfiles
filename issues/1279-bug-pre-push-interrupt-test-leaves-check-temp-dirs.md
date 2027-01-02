# 1279 (bug): pre-push の hook を途中で止めるテストが、検査の一時 dir を残し、CI の Tests が赤くなることがある

起票日: 2027-01-02

## 概要

Tests の rest3 が、検査の後に残った一時 dir (`/private/tmp/ttdl.*`) で赤くなった (2027-01-02。文書だけの commit)。本文は反証レビューの後に入れる。
