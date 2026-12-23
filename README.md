# dotfiles

**対象は macOS のみ。Linux はサポート対象外**です (2026-08-28 決定 / issue 133)。
Linux でも動きそうに見える箇所がありますが、意図的な対応ではありません
(例: `scripts/tmux_extract_popup.sh` は `pbcopy` を無条件で呼び、`zshlib/_fs_helpers.zsh` の
`mount` パースは macOS の出力形式のみを前提にしています)。CI も macOS runner で回します
(例外は issue の整合を見る `issues.yml` だけで、ubuntu で回します)。

# Installing

```
cd ~
git clone git@github.com:jiikko/dotfiles.git || git clone https://github.com/jiikko/dotfiles.git
cd dotfiles
./setup.sh
```

[for Mac](./mac "for Mac")

## エージェントの共通指示

[`_codex/AGENT.md`](_codex/AGENT.md) がリポジトリ横断の正本です。標準の Codex プロファイルでは、`./setup.sh` が既存の `~/.codex/AGENTS.md` を退避してから共通指示へのリンクに切り替えます。このリンク設定の対象は標準プロファイルの `AGENTS.md` だけで、標準の `AGENTS.override.md` は変更しません。リポジトリ固有の指示の分け方、他の環境からの読み方、戻し方は [共通指示の導入](docs/agent-instructions.md) を参照してください。

## 設計文書・仕様・調査記録

[`docs/README.md`](docs/README.md) が索引。触る前に読む制約 (glogx の bubbletea、テーマ色、tmux の
セッション永続化)、glogx の画面の仕様、tmux 周りの仕組み、nvim の棚卸しがある。
自作ツールの使い方は [`src/README.md`](src/README.md) から各プロジェクトの README へ。

## Forge

ホストを問わない入口は [Forgeの共通手順](docs/forge.md)。別のAIアシスタントや別リポジトリでは、この文書を明示して読む。

- Claude Codeでは [Forge skill](_claude/skills/forge/SKILL.md) から元のネイティブ [forge.js](_claude/workflows/forge.js) を呼ぶ。
- Dotsでは [Dot用のForge手順](docs/forge-dots.md) に従い、Astra 6.3 / maxのサブエージェントで独立調査・反証・修正・再レビューを行う。別途Codexのログインは不要。

## Git hooks

`githooks/` を `setup.sh` が `core.hooksPath` に設定する。

- `pre-commit`: ステージした差分に、成人向けを匂わせる語や作品番号の書式がないかを civility-lint
  (dotfiles の外にある private repo のツール) で検査する。本体が無いマシンでは警告だけ出して通す。
  誤検出を 1 行だけ通すなら、その行に `civility-lint:ignore` を書く
- `pre-push`: `issues/` を触る push のときだけ、push する commit を展開して issue の整合検査
  (番号の一意性・相対リンク・next の目印など `tests/issues/` の 6 本。数秒) を回し、落ちたら止める。
  今回の push が壊したものでなくても止まる。回す検査と外す検査の一覧は hook の冒頭にある

## Testing

Run the regression test suite (Neovim, tmux, setup.sh, plus existing zsh tests) with:

`make test-unit PATHS="<changed files>"` runs lint and only the tests that name the given files (plus lint and all tests of the Go module a changed file belongs to), and prints what it left to CI.
`make test` runs the tests related to your working-tree diff more broadly, and `make test-full` runs every test. All of them run **all the way through** and report every failure at the end;
a lint failure does not stop the tests from running. Use `make test-lint` when you only want lint.

Inside Claude Code, a hook blocks `make test` / `make test-full` / `make test-self` unless the diff touches shared parts (Makefile, `tests/lib/`, the Go version, ...)
or the command carries `MAKE_TEST_REASON='<why>'`. CI and a human's terminal are not blocked.

```

make test-unit PATHS="bin/ci-log tests/bin/test_ci_log.sh"
```

You can run individual checks as well:

```
make test-syntax # zsh/zlogin/setup.sh syntax checks + tmux/nvim smoke
make test-nvim   # verifies Neovim config loads and lazy.nvim is reachable
make test-tmux   # ensures _tmux.conf can boot a tmux server (skips if tmux sockets are disallowed)
make test-setup  # exercises setup.sh in a temporary HOME
make test-shellcheck # runs shellcheck on shell-compatible scripts
make test-yaml   # yamllint on workflow/pre-commit config
make test-json   # jq validation for JSON configs
make test-lint   # aggregate lint target (shellcheck + zsh syntax + YAML + JSON + karabiner + actionlint + gitconfig + ruby syntax + the repo-wide scripts/check_*.sh gates; full list in the Makefile)
make test-src    # lint + unused check + dupscan gate + test for all Go projects under src/ (same coverage as CI's src_*.yml)
make test-dupscan-gate # only the dupscan gate (duplicated code added since the base; also part of test-src)
make test-runtime # aggregate runtime target (syntax + auto-discovered tests/**/test_*.sh except tests/selftest + bats)
make test        # only what the working-tree diff touches (scripts/test_scope.py picks; lint always runs; switches to everything when shared parts changed)
make test-full   # everything, regardless of the diff
make test-self # self-tests of the lint/test/CI machinery in tests/selftest (not part of make test; CI runs them every push)
make test-bats   # bats tests (skips if bats is not installed)
make test-pro-con-slow # pro-con e2e that take a minute or more (not part of make test; CI runs them in src_pro-con.yml)
make test-unit PATHS="a b"     # only the tests that name the given files + the whole Go module of a changed file (records per-file results for bin/land; DRY_RUN=1 lists them)
make test-changed PATHS="a b"  # the broader selection (whole test dirs, enumerating tests, dependent modules) for the given paths (DRY_RUN=1 lists them)
make test-dir DIR=tests/<dir>  # run one tests/ directory
make test-fresh  # run the tests in a fresh checkout of HEAD (catches files that are not in git; run before push)
tests/zshrc/test_zshrc.sh  # existing zsh tests (also run via make test)
```

## ツールの使い方

自作ツールの使い方は [`docs/tools/`](docs/tools/) に置いている (索引は [`docs/README.md`](docs/README.md))。

- [tmux のキーと表示](docs/tools/tmux.md) — prefix は `C-t`。ペイン・ウィンドウ操作、popup、ウィンドウ名、Claude Code の作業状態表示
- [動画のシェル関数](docs/tools/video-functions.md) — `repair` / `repair-mp4-editlist` / `av1ify` (`av1c`) / `concat`
- [macOS 連携](docs/tools/macos.md) — Karabiner-Elements / `kernel-alloc-watch` / Finder Quick Actions
- [serial-run を他のプロジェクトに組み込む](docs/tools/serial-run.md) — 重いコマンドを 1 本ずつ流す待ち列
- Go で書いた自作ツール (glogx・pro-con など) — [`src/README.md`](src/README.md) から各プロジェクトの README へ
