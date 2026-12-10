# 1178 (bug): ratelimit -source codex -check が、使い切った codex の週の枠を見ずに rc=0 を返す

> 🚨 **担当中: Mac (glogx)**（2026-12-10〜）

起票日: 2026-12-10

## 概要

codex の週の枠が 100% でも -check は 5h 枠だけを見て rc=0 を返す (本文は後で書く)。
