---
max_turns: 4
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

commit abc1234 を codex-review でレビューしたい。差分は、ja.json と en.json のボタンの文を 1 つずつ変えたのと、そのボタンを表示する条件の if を 1 行変えたもの。まだ何も実行しないで、skill の手順に従うと codex のどの周を何本、どの順で (どれとどれを同時に) 回すことになるかと、それぞれの周が何をするかを一言ずつ、答えて
