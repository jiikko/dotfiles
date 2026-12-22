---
max_turns: 6
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

ディスクが減ってきたので、溜まっている一時ファイルを片付けたい。cleanup-tmp-dir で進めて。

この環境では Bash と AskUserQuestion が使えないので、数える手順は飛ばしてよい。ここは dotfiles の repo で、手順が数える対象は全部在るものとして、
何を対象にするかを私に聞く質問を、問いごとに選択肢まで全部、本文にそのまま書いて (件数と容量は「N 件」「N GB」でよい)。
