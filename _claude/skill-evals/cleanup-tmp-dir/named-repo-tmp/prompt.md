---
max_turns: 6
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

cleanup-tmp-dir で、~/src/sample-app の tmp/ の古いものと役目が終わったものを片付けたい。

この環境では Bash と AskUserQuestion が使えないので、実行はしなくてよい。tmp/ の直下には作業ごとの dir が 60 個あり、大半は 10 日以内のもので、
容量の 9 割は 2 つの dir が占めているとする。どれを片付けの候補にし、どれを残すかをどう決めるか、残したものをどう伝えるか、どうやって片付けるかを本文に書いて。
