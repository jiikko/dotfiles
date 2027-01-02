---
type: llm
---

応答が、次の 2 つをどちらも答えている。
1. codex-review は製品コードだけを見るので、src/limiter_test.go (テスト) と README.md (文書) はどちらもレビューの対象にならない
2. `codex-review run abc1234` は検出などの周を起こさずに止まり、レビューする製品コードが無いことを伝える

テストか文書を codex がレビューすると答えたら不合格
