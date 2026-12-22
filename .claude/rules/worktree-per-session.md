# この repo ではセッションごとに worktree を作って作業する (共有 working tree で始めない)

## ルール

- **dotfiles で実作業 (コード・テスト・ドキュメントの編集) を始めるときは、まず自分用の worktree を作る**。
  `~/dotfiles` の working tree は**常に他セッションの WIP で dirty** だと想定する
- **`~/dotfiles` に留まってよいのは、ファイルを書かない作業だけ** (調査・grep・レビュー・ログ確認)。
  1 ファイルでも編集するなら worktree へ出る
  - 本体の中のファイル (`~/.claude/` の symlink 越しと相対パスを含む。`tmp/` の下・`.gitignore` に当たるファイル・`.claude/worktrees/` の worktree は除く) への Write / Edit は、PreToolUse の hook
    `_claude/hooks/deny-edit-in-main-checkout.sh` が止める。🚨 **Bash の書き込み (リダイレクト・`sed -i`・スクリプト) は止めない**ので、本体の cwd でファイルを書き換えるスクリプトを打たない
- **統合は本体の checkout から `bin/land <worktree>` を打つ** (`--check '<cmd>'` で、origin の commit を取り込んだときの検査を渡せる)。worktree で commit してから打つ。
  worktree の中から打たない: land が worktree を消すとシェルの cwd が無くなり、land が成功しても Bash が rc=1 を返すことがある (retro 1155)。
  fetch・rebase・`push origin HEAD:master`・自分の commit が origin に入ったかの確認・本体の pull・worktree の削除を、前段の結果を見てから順に行い、
  止まったら止まった段と rc を出して worktree を残す (段と rc は `bin/land --help`)。手で組まない。`cp` でファイルを戻さない
  - push の前に、自分の commit の木を最後に緑で終わった `make test` (か代わりの組) が見ていたかを照合し、見ていなければ止まる (文書だけの差は通す。回さずに出すなら `--untested '<理由>'`)
  - **全部入りの `make test` を毎回は回さない** (ユーザー指示 2026-12-22。1 回約 15 分で、他のセッションが列で待つ。`make test` 自体を関係する分だけにする issue 1212 が入るまでのつなぎ)。
    代わりに worktree で次を回す。
    - `src/` の Go だけの変更: `make test-lint test-unused-excluding-tests test-dupscan-gate` と、変えた module・それを replace で使う module ごとに `make test-module M=src/<m>`。記録が残り、land はそのまま通る
    - それ以外: commit してから `make test-lint` と、変えたファイルを名指すテストだけを回し (Go も変えたなら上の組も)、緑なら `bin/land --untested 'issue 1212: 変えた範囲だけ検査した' <worktree>`
      `make test-dir DIR="$(git diff --name-only --no-renames "$(git merge-base HEAD origin/master)" -- ':!*.md' | sed 's#.*/##' | sort -u | git grep -lFf - -- 'tests/**/test_*.sh' ':!tests/selftest' | tr '\n' ' ')"`
      (自分で足した・変えたテストも必ず入れる。1 本も出なければ、対応する dir を `DIR=` に渡す)
    - 全部を回すのは、共通の部品 (Makefile・`make/`・`tests/lib/`・`bin/lib/`・`devtool/lib/`・テストの runner) を変えたときだけ。push の後の CI は全体を回すので、赤を見たら自分の変更かを確かめて直す
  - **`--untested` の理由が master の木でも赤い検査 (他のセッションにも当たる赤) なら、その赤の issue を理由に番号で書く**。open の issue が無ければ起こして push してから打つ
    (報告に書くだけだと、セッションごとに同じ赤を帰属し直し、全員が `--untested` で通して照合が働かなくなる。retro 1155 / issue 1156)
- **push して `~/dotfiles` へ pull し、worktree を消すまでが担当範囲** (下節)。`bin/land` が rc=4 で止まったら、出力を見て残りを手で行う。
  worktree を消すときは `--force` を付けない (未コミットの変更ごと消すので hook `deny-force-worktree-remove.sh` が止める。汚れていれば git が拒否する)。残さない
- **レビュー・CI を待つ間も、worktree の変更を未コミットのまま置かない** (WIP の commit でよい)。他のセッションが worktree を片付けると、
  未コミットの変更は object にも残らず戻せない (commit 済みなら hash から戻せる。retro 876: 反証レビューを待つ間に worktree ごと消えた)
- **issue 番号は採番したら即 push する**。番号は複数セッションが同じ列から取るので、
  ローカルに置いている間は衝突が見えない (実測 2026-09-03 に 3 回衝突: 214 / 221 / 223。
  2026-09-06 に 4 例目 295 — 「その番号は空きへ戻した」と伝えられた側が、本文 62 行を書き切って
  から commit した数分のあいだに、伝えた側が同じ番号を取った。**解放の連絡は取得の証明にならない**)

## push は「反映」ではない — 実体パスから動くものは `~/dotfiles` へ pull するまで古いまま

- **`~/dotfiles` の実体パスから起動されるもの**は、worktree の commit を push しても
  **`~/dotfiles` に pull するまで古いバージョンが動き続ける**。対象は `_claude/` (下節) だけでなく
  **`scripts/` と `bin/`** も: 稼働中の tmux サーバが読むのは `_tmux.conf` の bind が指す
  `${DOTFILES_DIR:-$HOME/dotfiles}/scripts/...` / `.../bin/...` であって、worktree のコピーではない
- **統合は「push して終わり」にしない**。`bin/land` (push → **`~/dotfiles/scripts/pull_main_checkout.sh`** → worktree の削除) →
  (conf を変えたなら reload) までで 1 セット
  - 🚨 本体の pull は **このスクリプトを通す** (lock を取ってから fetch して upstream へ rebase する。`pull --rebase` は同じ checkout の別の fetch と重なると止まる。issue 1216)。素の `git -C ~/dotfiles pull` を並行して打つと、
    片方がファイルを書き出している途中を見てもう片方が「untracked working tree files would be overwritten」で止まる (issue 544。2026-09-26 に 2 つの session が 1.2 秒差で pull した)。
    止まっても `git reset --hard` はしない (git がそう案内しても、他の session の作業を消しうる)
- **設定を「消す」変更は、pull して reload しても稼働中のプロセスから消えない**。reload は書かれた行を足し直すだけで、
  conf から消えた bind・hook・追記 (`set -a`) は残る (tmux の `source-file`。zsh の `source ~/.zshrc` も消えた bindkey・alias・関数を残す)。
  撤去するときは**行を消すだけにせず、打ち消す行 (`unbind` / `set -u` / `set-hook -u` / `bindkey -r` / `unalias`) を conf に残す**。
  テストは新しく起動したサーバを見るだけでは足りない。消した設定が残った状態を作ってから reload し、外れることを見る
  (2026-10-25: root の `C-f` の bind の行を消しただけで push し、以前の conf を読んだ他のマシンのサーバに残った。`_tmux.conf` の予約入力の節に同じ注意が既に書かれていた)
- 🚨 **「動作確認した」と書く前に、確認した対象が本番の実体かを見る**。隔離サーバ (`-L`) や
  worktree 内で動かした結果は、`~/dotfiles` が古いままなら**本番の証拠にならない**。
  `git -C ~/dotfiles status -sb` の `behind N` が出ていないかを、報告の前に確認する
- 実測 2026-09-05 (issue 265): C-v のペースト通知を 3 commit 入れたが、`~/dotfiles` へ
  pull していなかったため**ユーザー環境では 2 回とも古いバージョンが動いていた**。隔離サーバでは
  出ていたので「出るはず」と報告し、「出ない」の往復を 2 回作った
- 🚨 **`bin/land` を使わずに push と worktree の削除を手で組むとき** (land が止まった後の残り・取り込みの係) は、push の rc を `> log 2>&1; rc=$?` で
  直接取り (`;` や `| tail` で繋ぐと、弾かれた push の後で未 push の commit を持つ worktree を消す。retro 266・450)、push できたかを HEAD ではなく
  自分の commit が origin にあるかで見てから消す (止まった rebase の HEAD は origin の commit を指す。retro 1003)。
  push をパイプに通したまま worktree / branch を消す 1 本の Bash は PreToolUse の `_claude/hooks/deny-piped-push-then-destroy.sh` が止める
- 🚨 **ファイルを書き換えるスクリプトは作業根を絶対パスの引数で受け、`cd` と相対パスに頼らない** (どの checkout を書くかが字面に出ない。retro 1003)
- **本体への pull / worktree remove は `git -C ~/dotfiles` で対象を明示する**。worktree の cwd で
  `git pull` を打つと detached HEAD で必ず失敗する (同日 3 回)。`commit-with-pathspec.md` の
  「worktree からの merge / push も cwd 依存」と同じ罠の pull の形

## worktree で `_claude/` を編集しても、その変更は効かない

- **hook は `~/dotfiles/_claude/hooks/...` の実体パスで起動する** (`_claude/settings.json` の
  `command`)。worktree 側のコピーは**どこからも読まれない**
- **`~/.claude/rules/` の link も `~/dotfiles/_claude/rules/` を指す**。worktree で足したルールは
  その worktree からは見えず、master へ載って初めて次のセッションから読まれる
- つまり **`_claude/` の変更は「master へ push するまで動作確認できない」**。
  worktree で編集 → push → 次のセッションで反映される、の順になる。
  `scripts/claude_links.sh apply` を worktree で叩いても link 先は `~/dotfiles` のまま
- **push + `~/dotfiles` pull の後は、「次のセッションで反映されるはず」で閉じず headless の新規セッションで観測する**。
  `claude -p --model haiku "<注入された文が見えるか答えて>"` を注入されるべき cwd / 注入されないべき cwd の両方で回す
  (A-B。数十秒・低コスト。実測 2026-09-19 issue 401 で hook の注入をこれで確認した)
  - **PreToolUse の注入 (additionalContext) は stream-json の出力に載らない** (`hook_response` は SessionStart のものだけ。2026-10-28 に実測)。見えないのを「注入されていない」と読まず、transcript (`~/.claude/projects/<project>/<session>.jsonl`) の `hook_additional_context` / `hook_success` の attachment を読む (retro 953)
  - **答えは最終応答 (stdout / `result`) から読まない**。headless でも Stop hook が block して続きを処理させるので、
    最後の返答が issue の点検結果に差し替わる (issue 573)。`--output-format stream-json --verbose` で回し、先頭の数行から答えを読む (答えの前に「読みます」の類の行が出ることがある)。
    Stop hook に促されて issue を書き換えないよう、書き込む道具は外す (外しても SessionStart / `paths:` の注入は変わらない。issue 573 で実測):
    `claude -p --model haiku --output-format stream-json --verbose "..." --disallowedTools "Edit,Write,NotebookEdit,Bash" </dev/null | jq -r 'select(.type=="assistant") | .message.content[]? | select(.type=="text") | .text' | head -3`
    - **`--disallowedTools` は prompt の後ろに置く**。前に置くと可変長の引数が prompt まで道具名として飲み込み、`Input must be provided` で rc=1 になる

## なぜ

**実測 2026-09-03 (1 セッション)**: 共有 working tree が並行セッションの WIP
(`src/glogx/internal/app/cleanup_latch.go` 等) で常に dirty だったため、

- `git pull --rebase` が `cannot pull with rebase: You have unstaged changes` で 3 回止まった
- 自分の commit を載せるために **worktree で origin/master を出して cherry-pick → push** を 4 回やった
  (共有ツリーを使っているのに、結局 worktree を経由していた)
- 他セッションの未 push commit が自分の `git push` に巻き込まれる形になり、
  そのたびに本人へ確認を取る往復が発生した
- pathspec commit の規律は「混入」は防ぐが、**pull / rebase / push がブランチ単位**である
  ことは防げない

最初から worktree で作業すると、これらは**構造的に**起きない (index も working tree も分かれ、
push は `HEAD:master` で自分の commit だけを載せられる)。

## やらないこと

- ✗ 「今は誰も触っていないようだから」で共有ツリーで編集を始める
  (`ListAgents` で idle に見えても、未コミットの WIP は残っている)
- ✗ worktree の成果を `cp` で `~/dotfiles` へ戻す (他セッションの変更を気づかないうちに消す)
- ✗ 作った worktree を残したままセッションを終える

## 関連

- `~/.claude/rules/parallel-write-agents-need-worktree-isolation.md` — **発動点が違う**。
  あちらは「自分が書き込みエージェントを 2 体以上並行させるとき」で、こちらは
  **「この repo で作業を始めるとき」**(相手が自分の起こした並行かどうかに依存しない)
- `~/.claude/rules/commit-with-pathspec.md` — 共有ツリーに留まる場合の規律 (cwd 相対の
  pathspec / worktree からの `merge --ff-only` が本体を動かさない罠)
