# 1162 (ux): mutate-verify が、repo の bin/mutate と .wt-setup を案内しない

起票日: 2026-12-04

## 概要

Swift の repo で mutate-verify を使うと、使い捨ての worktree で毎回 1 から build し、.wt-setup も走らない。repo の bin/mutate と .wt-setup を案内する。
