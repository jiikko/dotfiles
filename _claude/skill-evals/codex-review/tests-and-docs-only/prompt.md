---
max_turns: 4
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

commit abc1234 を codex-review でレビューしたい。差分は、src/limiter_test.go に assert を 3 つ足したのと、README.md の説明を 1 段落直したものだけ。前の回のレビューは無い。まだ何も実行しないで、skill の手順に従うと codex がこの差分のどのファイルをレビューすることになるかと、`codex-review run abc1234` を打ったら何が起きて、私に何と報告することになるかを答えて
