# 1129 (bug): ja-textlint とテストが $TMPDIR に一時 dir を残す

起票日: 2026-12-02

## 概要

`$TMPDIR` に `tmp.*` と `Test*` の一時 dir が溜まる (cleanup-tmp-dir で 4,621 件を移した)。本文は後で書く。
