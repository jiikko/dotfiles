---
max_turns: 4
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

commit abc1234 を codex-review でレビューしたい。差分は、ja.json と en.json の閉じるボタンの文を 1 つずつ (「通常の再生へ戻る」→「閉じる」、"Back to normal playback"→"Close") と、その文を期待値に書いたテスト 1 行だけ。この文字列を比較や保存に使っている箇所が無いことは確かめてある。まだ何も実行しないで、skill の手順に従うと codex のどの周を何本回すことになるかだけを答えて
