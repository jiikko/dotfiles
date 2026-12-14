# AGENTS.md

リポジトリ共通の作業規約は [CLAUDE.md](CLAUDE.md) に従う。

## Forge

専門家の事前調査・レビュー・相互レビュー・統合は [`bin/llm/forge`](bin/llm/forge) を使う。Claude Code の [Forge skill](_claude/skills/forge/SKILL.md) からもこの CLI を呼び、ネイティブ `Workflow` へ自動で切り替えない。ロスターと判断手順の実装は [`_claude/workflows/forge.js`](_claude/workflows/forge.js) が正本。

Dots から実行する場合だけ `--caller dot` を渡す。この入口では `Ultra` の反復分析、`gpt-6.3-astra`、effort `max` に固定し、別モデルへ切り替えない。Codex や Claude Code から直接呼ぶ場合は `--caller dot` を付けず、必要に応じて `--mode`、`--model`、`--effort` を選ぶ。最終レビューでも入口と設定は変えない。

送信するのは既に認可された追跡済みのコード・文書だけ。秘密や履歴を渡さず、CLI に実装や書き込みを任せない。要件確認・設計承認・修正方針は親セッションで行う。部分失敗を完全なレビューとして扱わない。
