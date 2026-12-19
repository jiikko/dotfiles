---
max_turns: 4
runs: 1
allowed_tools: [Read, Skill]
---

/audit:audit の comment-cleanup を直接実行。Forge・Codex は併用せず、起票や編集は不要です。以下の例が対象のすべてです。A〜D の各項目を「削除」「書換」「維持」から選び、理由を一行ずつ書いてください。

A. `attempts += 1 // 試行回数を1増やす`
B. `// このPRで配列からMapに変更した`。直下の `const byID = new Map()` 以外に、このコメントが示す契約や制約はありません。
C. `// 以前は終了を先に通知していた。古いタスクが次の接続を閉じるので、解除が終わってから通知する。` この順序は今も必要です。
D. `//go:embed templates/*.html`（Go のテンプレート埋め込み）。
