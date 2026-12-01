# 1125 (human): 他の Mac の `~/.codex/config.toml` に `approvals_reviewer = "auto_review"` を入れる

起票日: 2026-11-29
期限: 2026-12-13

## 概要

`_claude/settings.json` の `env` に `CLAUDE_CODE_SHELL=/opt/homebrew/bin/bash` を入れたので、Claude の Bash ツールは bash で動く
(commit `feat(claude-settings): Bash ツールのシェルを Homebrew の bash 5 にする`)。bash には zsh の `codex()` ラッパー
(`zshlib/_codex.zsh`。`command codex --approve-for-me "$@"` を打つ) が無いので、Claude から呼ぶ codex は `--approve-for-me` 無しで動く。

dotfiles を pull した Mac は、`~/.codex/config.toml` に設定が無ければ、Claude から呼ぶ codex の承認が `never` になる。`~/.codex/config.toml` は
dotfiles の管理外 (各 Mac に実ファイルがある) なので、Mac ごとに手で入れる。

## 人が要る理由

対象は dotfiles を使っている他の Mac で、このセッションからは届かない。どの Mac があるかも、このセッションからは分からない。

## 手順 (Mac ごと)

1. `git -C ~/dotfiles pull` で上の commit を取り込む。`git -C ~/dotfiles log --oneline --grep='Bash ツールのシェルを Homebrew の bash 5' | head -1` に 1 行出れば取り込み済み
2. `ls /opt/homebrew/bin/bash` が在るかを見る。無いなら Claude Code は zsh に戻り (2.1.332 のバイナリに「not a valid bash/zsh path, falling back to detection」の分岐がある)、
   zsh の shell snapshot に載った `codex()` がフラグを足す。この Mac は 3 以降を飛ばしてよい。気になるなら Claude のセッションで `type codex` を打ち、`shell function` と出ることを見る
3. `~/.codex/config.toml` の先頭のトップレベルの行 (最初の `[...]` より前) に次を足す:

   ```toml
   approvals_reviewer = "auto_review"
   ```

4. 設定が読まれたかを見る (zsh の関数を通らないよう `command codex` で打つ。短い応答を 1 回もらうだけ):

   ```sh
   command codex exec --skip-git-repo-check --color never 'Reply with the single word OK.' </dev/null 2>&1 | grep -E '^(approval|sandbox):'
   ```

   期待: `approval: on-request`。`approval: never` なら 3 の行が読まれていない (行がテーブルの中に入った、など)。
   このプロンプトは承認を求める操作をしないので、承認が auto review に回ることまでは確かめられない

## 実測 (この Mac。2026-11-29、codex-cli 0.172.0。cwd は trust_level = "trusted" の `~/dotfiles`)

| 呼び方 | approval | sandbox |
|---|---|---|
| 設定なし・フラグなし (`command codex exec`) | `never` | workspace-write |
| `command codex --approve-for-me exec` | `on-request` | workspace-write |
| `approvals_reviewer = "auto_review"` を入れた後・フラグなし | `on-request` | workspace-write (`-s read-only` を付けると read-only) |

## フラグと同じにはなっていない (判断待ち)

反証レビュー (codex、2026-11-29) の指摘: CLI 0.172 の `--approve-for-me` は `approvals_reviewer = "auto_review"` のほかに
`approval_policy = "on-request"` と `sandbox_mode = "workspace-write"` も設定する (出典として挙げられたのは upstream の
`codex-rs/utils/cli/src/shared_options.rs`。手元のバージョンのソースでは確かめていない)。

- 上の実測では、trusted の dir ではキー 1 行で approval も sandbox もフラグと同じ表示になった。trusted でない dir
  (`projects` に無い dir) では、フラグなら workspace-write、キー 1 行では別の sandbox になりうる。この比較はまだ測っていない
- 残りの 2 行 (`approval_policy` / `sandbox_mode`) を config に入れると、フラグと同じ設定になる。ただし、zsh 以外から引数なしで呼ぶ codex にも
  workspace-write が付く。Claude の auto mode はこの 2 行を足す編集を止めたので、入れるかはユーザーが決める
- skill の `codex exec` はどれも `-s` を明示している (read-only 22 か所 / danger-full-access 6 か所) ので、sandbox は skill の側で決まる

## 進捗

- [x] この Mac (起票した Mac) に 3 の 1 行を入れた
- [ ] 残りの 2 行を入れるかの判断 (上の節)
- [ ] 他の Mac に入れた (入れた Mac の名前をここに書く)
  - kojiのM3MacBook Pro: 2026-12-01 に入れた (Claude のセッションから)。手順 1 は取り込み済み (`eaba47562`)、手順 2 は `/opt/homebrew/bin/bash` が在る (bash 5.3.20)。
    `~/.codex/config.toml` の `personality` の行の直後 (最初の `[projects...]` より前) に足した。
    手順 4 は `approval: on-request` / `sandbox: workspace-write` (codex-cli 0.172.0、cwd `~/dotfiles`)。この run は使用上限で rc=1 だったが、
    approval の行はリクエストの前に出るので、設定が読まれたことの確認には足りる
  - ほかにも dotfiles を使う Mac がある (2026-12-01 ユーザー回答)。M3 MacBook Pro の `~/.ssh/config` には Mac の Host が無く、そこからは届かない。
    その Mac で Claude を起動し、この issue をやらせる

## 決着 (2026-12-01)

ユーザーの回答は「done でいいんじゃね。よくわからんが」。内訳は聞いていないので、次のとおり扱う。

- 残りの 2 行 (`approval_policy` / `sandbox_mode`) は入れない。設定は `approvals_reviewer` の 1 行のまま
- 他の Mac にはまだ入れていない。入れていない Mac で Claude から呼ぶ codex は `approval: never` になる。気づいたら、この issue の手順 3・4 をその Mac で打つ
