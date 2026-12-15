# AGENTS.md

着手前に [共通の作業指示](_codex/AGENT.md) を読み、このリポジトリの作業規約は [CLAUDE.md](CLAUDE.md) に従う。

## Forge

Forge はコマンド名ではなく、独立調査・反証・修正・再レビューを繰り返して成果を検証する手順。ホスト共通の入口は [Forgeの共通手順](docs/forge.md)。

- Claude Code: [Forge skill](_claude/skills/forge/SKILL.md) からネイティブ `Workflow` と [forge.js](_claude/workflows/forge.js) を使う。
- Dots: [Dot用の手順](docs/forge-dots.md) に従い、Dot自身のサブエージェントで実施する。Ultra / `gpt-6.3-astra` / effort `max` を使用し、別モデルに切り替えない。
- [forge-dots.js](bin/llm/forge-dots.js) はレビュー担当と次の周回を決めるだけ。外部のCLI、アカウント、認証情報には依存しない。ForgeからCodexを起動しない。
- 親が要件・権限・修正・検証・公開可否を管理する。未完の担当や未実行のテストを完了と扱わない。
