# dotfiles

**対象は macOS のみ。Linux はサポート対象外**です (2026-08-28 決定 / issue 133)。
Linux でも動きそうに見える箇所がありますが、意図的な対応ではありません
(例: `scripts/tmux_extract_popup.sh` は `pbcopy` を無条件で呼び、`zshlib/_fs_helpers.zsh` の
`mount` パースは macOS の出力形式のみを前提にしています)。CI も macOS runner で回します。

# Installing

```
cd ~
git clone git@github.com:jiikko/dotfiles.git || git clone https://github.com/jiikko/dotfiles.git
cd dotfiles
./setup.sh
```

[for Mac](./mac "for Mac")

## 設計文書・仕様・調査記録

[`docs/README.md`](docs/README.md) が索引。触る前に読む制約 (glogx の bubbletea、テーマ色、tmux の
セッション永続化)、glogx の画面の仕様、tmux 周りの仕組み、nvim の棚卸しがある。
自作ツールの使い方は [`src/README.md`](src/README.md) から各プロジェクトの README へ。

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

`make test` runs lint and the tests **all the way through** and reports every failure at the end;
a lint failure no longer stops the tests from running. Use `make test-lint` when you only want lint.

```

make test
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
make test-self # self-tests of the lint/test/CI machinery in tests/selftest (not part of make test; CI runs them every push)
make test-bats   # bats tests (skips if bats is not installed)
make test-pro-con-slow # pro-con e2e that take a minute or more (not part of make test; CI runs them in src_pro-con.yml)
make test-changed PATHS="a b"  # only the tests that cover the given paths (PATHS is required; DRY_RUN=1 lists them)
make test-dir DIR=tests/<dir>  # run one tests/ directory
make test-fresh  # run the tests in a fresh checkout of HEAD (catches files that are not in git; run before push)
tests/zshrc/test_zshrc.sh  # existing zsh tests (also run via make test)
```

## ツールの使い方

自作ツールの使い方は [`docs/tools/`](docs/tools/) に置いている (索引は [`docs/README.md`](docs/README.md))。

- [Forge](_claude/skills/forge/SKILL.md) — `bin/llm/forge` で専門家の静的調査・レビュー・相互レビューを Codex CLI に任せる
- [tmux のキーと表示](docs/tools/tmux.md) — prefix は `C-t`。ペイン・ウィンドウ操作、popup、ウィンドウ名、Claude Code の作業状態表示
- [動画のシェル関数](docs/tools/video-functions.md) — `repair` / `av1ify` (`av1c`) / `concat`
- [macOS 連携](docs/tools/macos.md) — Karabiner-Elements / `kernel-alloc-watch` / Finder Quick Actions
- [serial-run を他のプロジェクトに組み込む](docs/tools/serial-run.md) — 重いコマンドを 1 本ずつ流す待ち列
- Go で書いた自作ツール (glogx・pro-con など) — [`src/README.md`](src/README.md) から各プロジェクトの README へ

### Forge CLI

macOS と Node.js 22 以降、必要な安全オプションに対応した Codex CLI を用意する。最初の一度だけ、既存の `runtimeout` を準備し、Forge 専用の Codex home で認証する。既に `OPENAI_API_KEY` を使っている場合は別ログインは不要（CLI の認証用で、プロンプトには加えない）。

```bash
~/dotfiles/bin/runtimeout 0 true
CODEX_HOME="$HOME/.codex-forge" codex login

# Codex / Claude Code / 端末からの通常実行（調査対象のリポジトリで実行）
~/dotfiles/bin/llm/forge --language go --path internal/export --path docs/export.md
# 必要な場合は利用可能なモデルと effort を指定
~/dotfiles/bin/llm/forge --mode Minimum --model gpt-6.3-astra --effort high --language go --path internal/export

# Dots から呼ぶ場合だけ（調査目的も --task で渡す）
~/dotfiles/bin/llm/forge --caller dot --language go --path internal/export --task "進捗監視を分ける設計案"
```

- 通常の実行（`--caller codex`、省略可）は Forge の既定 `Standard`。`--mode` で選び直せる。`--model`・`--effort` を省略した項目は、隔離された Codex CLI の既定に従う。個人の Codex 設定を読み込むわけではない。出力の `cli.model`・`cli.effort` が `null` なら、Forge からは指定していない。
- `--caller dot` は `--kind ultra --mode Ultra` の反復分析、モデル `gpt-6.3-astra`、effort `max` に固定。矛盾するモードやモデル設定は受け付けない。指定したモデルや effort に対応しないとき、Forge は別モデルでやり直さない。どちらの入口でも言語の既定は Swift。
- 選択した追跡済み UTF-8 テキストの作業ツリー上の内容だけを送る。未追跡、symlink、資格情報・履歴・ローカル設定のパスやバイナリは除外し、典型的な資格情報の形を本文に検出した場合は送らない。それは全種類の秘密の検知を保証しない。対象は最大60ファイル、各48 KiB、合計192 KiB。送信権限と対象を確認し、上限を超えたら小分けにする。
- 通常の Codex home・履歴・AGENTS は使わない。別の認証専用ディレクトリを使う場合は `FORGE_CODEX_HOME` に絶対パスを指定する。Codex は空の作業ディレクトリで read-only／シェル・外部ツール無効で起動し、対象 repo を変更しない。
- `--jobs` は同時実行数（既定3、最大8）。Ultra の周回上限 `--max-rounds` は既定3、最大5（Dots は最低2）。通常の Ultra も `--kind ultra` を使い、調査目的は `--task` で渡す。
- 開始後に返す結果は stdout の JSON。終了コード0は全呼び出し成功、1は部分失敗を含む実行失敗、2は引数・準備の問題。初期化失敗や `--help` は JSON を返さない。中断は 130（SIGINT）または143（SIGTERM）。`cli.status: incomplete` は成功分があっても指定モードの完了ではない。モックテストは `make test-dir DIR=tests/llm`。
