# 1195 (test): git の起動の検査が、コマンド名を受け取る helper に "git" を渡す形を見ない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`tests/scripts/test_git_calls_hardened.sh` は、`exec.Command("git", ...)` のようにコマンド名を受け取る起動口へ git を渡す形しか見ない。
helper に `"git"` を渡す形 (tmpclean の `runOK(ctx, d, okRC, "git", args...)`) で GitArgs を通し忘れても緑のまま通る。
