#!/usr/bin/env zsh
# shellcheck shell=bash

# `sh setup.sh` (_zshrc の案内の形) のように sh で明示起動されると shebang が無視される。zsh 以外で起動された
# 場合は zsh へ再 exec して、どの起動方法でも zsh で走ることを保証する (構文の検査もテストも zsh でしか回していない)。
# 注: この guard より前の行は POSIX sh でも parse 可能に保つこと (sh は exec 到達前に以降を読まない)。
if [ -z "${ZSH_VERSION:-}" ]; then
  exec zsh "$0" "$@"
fi

set -o pipefail

# git hook を repo 管理の githooks/ から読ませる (中身は githooks/ の各 hook の冒頭のコメント)。
# .git/hooks は repo 管理外でマシンごとに消えるため、setup で毎回張り直す。
if git -C ~/dotfiles rev-parse --git-dir >/dev/null 2>&1; then
  git -C ~/dotfiles config core.hooksPath githooks
fi

# dotfiles 側で削除・改名したファイルを指す壊れたリンクを掃除する。見る場所と消してよい条件は
# tests/claude/test_dangling_symlinks.sh の検査と同じ scripts/lib/dotfiles_links.sh から得る (検査が落としたものをここで消せるように)。
# 一覧を先に取り切ってから消す (find の走査中に消さない)。消す直前に判定し直し、dangling と言い切れるものだけ消す。
# 🚨 リンクを張る処理より前に置く。判定の間に別の session が ~/dotfiles を pull すると、git が書き直しているファイルを
# 無いと読み、生きているリンクを消しうる。前に置けば、setup.sh が張るリンクは下の ln・apply が張り直す。
# migrate (~/.claude/<dir> の dir symlink を消す) より前でよい: find は symlink を辿らないので、その中は見ない
# shellcheck source=scripts/lib/dotfiles_links.sh
. ~/dotfiles/scripts/lib/dotfiles_links.sh
_dotfiles_links=$(dotfiles_links_scan)
while IFS= read -r link; do
  [ -n "$link" ] || continue
  case "$(dotfiles_link_state "$link")" in
    dangling)
      echo "removing dangling symlink $link -> $(readlink "$link")"
      rm -- "$link" || echo "WARN: $link を消せなかった"
      ;;
    unknown)
      echo "WARN: リンク先を確かめられないので消さない: $link -> $(readlink "$link")"
      ;;
  esac
done <<<"$_dotfiles_links"
unset _dotfiles_links

# set rc symlink
for file in gemrc zshrc rspec gitconfig pryrc zlogin railsrc gitignore_global; do
  echo 'making symlink' _$file '->' ~/.$file
  ln -sf ~/dotfiles/_$file ~/.$file
done

mkdir -p ~/.config/nvim
ln -sf ~/dotfiles/_nviminit.lua ~/.config/nvim/init.lua
# lazy-lock.json を repo 管理する。symlink 経由なので :Lazy update/sync の書き込みが
# repo 側 _lazy-lock.json に反映され、プラグインのバージョン固定が dotfiles で再現される。
ln -sf ~/dotfiles/_lazy-lock.json ~/.config/nvim/lazy-lock.json
ln -sf ~/dotfiles/_tmux.conf ~/.tmux.conf

mkdir -p ~/.config/container
ln -sf ~/dotfiles/_container-config.toml ~/.config/container/config.toml

# 標準 Codex プロファイルに共通指示を設定する。既存の AGENTS.md は退避してから切り替える。
~/dotfiles/scripts/install_agent_instructions.sh || echo "WARN: 共通のエージェント指示を設定できなかった" >&2

# setup .claude directory
# migrate: ディレクトリ丸ごとシンボリックリンクだった旧形式を個別リンク形式に変換。
# per-file リンクを張る全ディレクトリを対象にする: 対象が dir symlink のまま残ると、後続の
# `ln -sfn "$f" ~/.claude/<dir>/...` がリンク先 (= リポジトリ側の _claude/<dir>/) に書き込み、
# 元ファイルを自己参照 symlink に置き換えて破壊する (Too many levels of symbolic links)。
# 通常は実ディレクトリなので [ -L ] ガードで no-op (旧形式 or 手動 dir symlink のときだけ作動)。
for dir in ~/.claude/agents ~/.claude/skills ~/.claude/rules ~/.claude/hooks ~/.claude/workflows ~/.claude/commands; do
  if [ -L "$dir" ]; then
    echo "migrating $dir: replacing directory symlink with individual symlinks"
    rm "$dir"
  fi
  # skills/skills, agents/agents, rules/rules のような二重リンクが残っていたら削除
  nested="$dir/$(basename "$dir")"
  if [ -L "$nested" ]; then
    echo "migrating $dir: removing nested symlink $nested"
    rm "$nested"
  fi
done
# per-file link の実体は scripts/claude_links.sh (期待するリンク集合の唯一の出典)。
# SessionStart hook (_claude/hooks/claude-links-sync.sh) も同じスクリプトを呼ぶので、rule を
# 足して setup.sh を忘れても次のセッション起動で補われる。ただし apply は張るだけで、
# 掃除 (上の壊れたリンクの掃除) と上の migrate はここ setup.sh だけが担う。
# ~/.claude 自体はここで作る。apply は ~/.claude 不在を「検査できない」(exit 3) と扱って何も張らないので、
# 新品マシンの初回 setup.sh ではこの mkdir が唯一の作成点 (消すと tests/setup/test_setup.sh が落ちる)
mkdir -p ~/.claude
~/dotfiles/scripts/claude_links.sh apply || echo "WARN: ~/.claude への link を張り切れなかった (上の refused/failed を見る)"
ln -sf ~/dotfiles/_claude/keybindings.json ~/.claude/keybindings.json
ln -sf ~/dotfiles/_claude/CLAUDE.md ~/.claude/CLAUDE.md
ln -sf ~/dotfiles/_claude/statusline-command.sh ~/.claude/statusline-command.sh
ln -sf ~/dotfiles/_claude/settings.json ~/.claude/settings.json
# _common: agent が `~/.claude/_common/<名前>.md` を Read する共通文書の置き場 (agents/swift-concurrency-expert.md)
ln -sfn ~/dotfiles/_claude/_common ~/.claude/_common

# anyenv: 必要な *env が入っていなければ警告、入っていれば global バージョンを設定
# 🚨 DOTFILES_SKIP_ANYENV_GLOBAL=1 で skip できる: `*env global` は HOME ではなく GOENV_ROOT / NODENV_ROOT の下に書くので、
#   tests/setup の HOME の差し替えでは隔離されず、実ユーザーの version ファイルを書き換える。2026-10-17 に test_setup.sh を
#   2 本並列で回したら書き込みが競合し、goenv の version が「1.26.0」2 行になって go が起動しなくなった
if [ -n "${DOTFILES_SKIP_ANYENV_GLOBAL:-}" ]; then
  echo "skip: anyenv の global の設定 (DOTFILES_SKIP_ANYENV_GLOBAL)"
elif command -v anyenv >/dev/null 2>&1; then
  for pair in nodenv:node goenv:go; do
    env=${pair%%:*}
    lang=${pair##*:}
    if ! command -v "$env" >/dev/null 2>&1; then
      echo "WARN: ${env} is not installed. Run: anyenv install ${env}"
      continue
    fi
    version_file=~/dotfiles/global_${lang}_version
    if [ -f "$version_file" ]; then
      ver=$(tr -d '[:space:]' < "$version_file")
      # 🚨 パイプ (`… | grep -qx`) にしないこと。この script は先頭で set -o pipefail。
      # grep -qx が一致行で即 exit → producer ($env versions) が SIGPIPE で死ぬ → pipefail が
      # それを拾い偽の非 0 になり、インストール済みなのに「未インストール」と誤判定する (SIGPIPE
      # レース。高負荷 + 一覧先頭付近に一致で顕在化)。here-string は単一コマンドで pipefail 非対象
      # なので免疫 (同根の根治: scripts/lib/tmux_resurrect_guards.sh の tt_only_hold_sessions)。
      if grep -qx "$ver" <<<"$("$env" versions --bare 2>/dev/null)"; then
        "$env" global "$ver"
        echo "${env} global set to ${ver}"
      else
        echo "WARN: ${env} version ${ver} is not installed. Run: ${env} install ${ver}"
      fi
    fi
  done
else
  echo "WARN: anyenv is not installed. Run: brew install anyenv"
fi

# Terminal.app の見た目プロファイル (Claude Warm) を登録し、既定プロファイルにする (macOS のみ)。
# どのマシンでも setup.sh 一発でプリセット選択が不要になる。実体は restore スクリプト参照。
# 🚨 DOTFILES_SKIP_TERMINAL_PROFILE=1 で skip できる: tests/setup が setup.sh を丸ごと実行する
#   ため、これが無いとテストのたびに実ユーザーの Terminal 設定へ副作用が出る
#   (defaults/osascript は $HOME 差し替えによる隔離が効かない)。
if [ "$(uname)" = "Darwin" ] && [ -z "${DOTFILES_SKIP_TERMINAL_PROFILE:-}" ]; then
  ~/dotfiles/scripts/terminal_profile_restore.sh || \
    echo "WARN: Terminal プロファイルの適用に失敗。scripts/terminal_profile_restore.sh を単体で再実行して確認"
fi

# Go のビルドキャッシュを worktree をまたいで共有する。go env のファイルの GOFLAGS に -trimpath を足す
# (この機械の全部の go コマンドが読む)。規則 (既に -trimpath=false などがあれば触らない・外し方) は scripts/go_env_trimpath.sh の冒頭
if command -v go >/dev/null 2>&1; then
  ~/dotfiles/scripts/go_env_trimpath.sh || echo "warning: go env に -trimpath を足せなかった (scripts/go_env_trimpath.sh。issue 816)" >&2
fi

# mac-lan-manager の有線の名前の広告 (LaunchAgent) が前の形なら、走っている job の名前と IP のまま今の形へ入れ直す (判定は upgrade-advert)。
# plist の無い Mac では起こさない (広告を入れていない Mac で Go のビルドを待たせない)。
# dotfiles の無い相手の Mac はここを通らないので、lan-manager の初期設定の名前の手順で入れ直す
# ラベルは Go の const の行から読む (ここに写すと片方だけ変えたときにずれる)。読めなければ WARN (tests/setup/test_setup.sh が出ないことを見る)
_wired_label=$(sed -n 's/^const WiredNameLabel = "\([A-Za-z0-9.-]*\)"$/\1/p' ~/dotfiles/src/mac-lan-manager/setup/wiredname.go 2>/dev/null)
if [[ -z "$_wired_label" || "$_wired_label" == *$'\n'* ]]; then  # 2 行に当たると改行入りの名前になり、plist が無いと読んで黙る
  echo "WARN: 有線の名前の広告のラベルを読めない (src/mac-lan-manager/setup/wiredname.go が無いか、const WiredNameLabel = \"…\" の行が 1 本でない)"
elif [ -f ~/Library/LaunchAgents/"$_wired_label".plist ]; then
  if command -v go >/dev/null 2>&1; then
    GO_AUTOBUILD_SYNC=1 ~/dotfiles/bin/mac-lan-manager upgrade-advert || \
      echo "WARN: 有線の名前の広告を今の形へ入れ直せなかった (bin/mac-lan-manager upgrade-advert を単体で再実行して確認)"
  else
    echo "WARN: go が無いので有線の名前の広告の形を確かめない (bin/mac-lan-manager upgrade-advert)"
  fi
fi

# bin/ja-textlint の依存 (textlint) を入れ、起動できることを確かめる。確かめた lock の記録は script が書き、_zshrc が lock の変更を見て再実行を促す
# (記録の形と、促されない形は scripts/ja_textlint_deps.sh の冒頭)。
# 🚨 DOTFILES_SKIP_JA_TEXTLINT_DEPS=1 で skip できる: tests/setup は HOME を差し替えて setup.sh を丸ごと実行するので、
#   これが無いとテストのたびに、差し替えた HOME の下へ npm ci で入れ直す
# 時間の上限は付けない: 初めて入れるときの所要は回線で決まり、上限で止めると bin/ja-textlint の入れかけのフォルダ
#   (~/.cache/ja-textlint/.staging.*) が残る。npm が返らずに setup.sh が止まった実例が出たら、入れかけを消す処理と一緒に付ける
if [ -n "${DOTFILES_SKIP_JA_TEXTLINT_DEPS:-}" ]; then
  echo "skip: ja-textlint の依存 (DOTFILES_SKIP_JA_TEXTLINT_DEPS)"
else
  ~/dotfiles/scripts/ja_textlint_deps.sh || \
    echo "WARN: ja-textlint の依存を入れて起動を確かめられなかった (上の行を見る。scripts/ja_textlint_deps.sh を単体で再実行して確認)"
fi

# src/archive/ へ移した module の元の dir (src/<name>/) が残っていたら知らせる。launcher の置いたビルドの成果物は git の管理外で、
# 移す commit を pull しても消えない。消すのは人 (判定と、消さない理由は script の冒頭)。
# 最後の段に置く。途中で呼ぶと、後の段の出力に流れて読まれない
~/dotfiles/scripts/warn_archived_module_leftovers.sh ~/dotfiles || \
  echo "WARN: src/archive/ へ移した module の残りを調べられなかった (scripts/warn_archived_module_leftovers.sh ~/dotfiles を単体で再実行して確認)"

# setup.sh の sha256 を state file に記録する (direnv 風の実行漏れ検出用)。
# _zshrc が「現在の setup.sh の sha256」とこの記録を比較し、差分があれば再実行を促す。
# 末尾まで到達した = 一通り適用済み、とみなして記録する (set -e は無いので警告があっても到達)。
_state_dir="${XDG_STATE_HOME:-$HOME/.local/state}/dotfiles"
mkdir -p "$_state_dir"
shasum -a 256 ~/dotfiles/setup.sh | awk '{print $1}' > "$_state_dir/setup-sh.sha256"
echo "recorded setup.sh hash (run-detection)"
