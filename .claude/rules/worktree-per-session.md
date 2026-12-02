# この repo ではセッションごとに worktree を作って作業する (共有 working tree で始めない)

## ルール

- **dotfiles で実作業 (コード・テスト・ドキュメントの編集) を始めるときは、まず自分用の worktree を作る**。
  `~/dotfiles` の working tree は**常に他セッションの WIP で dirty** だと想定する
- **`~/dotfiles` に留まってよいのは、ファイルを書かない作業だけ** (調査・grep・レビュー・ログ確認)。
  1 ファイルでも編集するなら worktree へ出る
  - 本体の中のファイル (`~/.claude/` の symlink 越しと相対パスを含む。`tmp/` の下・`.gitignore` に当たるファイル・`.claude/worktrees/` の worktree は除く) への Write / Edit は、PreToolUse の hook
    `_claude/hooks/deny-edit-in-main-checkout.sh` が止める。🚨 **Bash の書き込み (リダイレクト・`sed -i`・スクリプト) は止めない**ので、本体の cwd でファイルを書き換えるスクリプトを打たない
- **統合は `git push origin HEAD:master`**。worktree で commit してから push する
  (`cp` でファイルを戻さない。`git pull --rebase` は他セッションの未コミット変更で止まる)
- **push して `~/dotfiles` へ pull するまでが担当範囲** (下節)。worktree は push の成功を確かめてから消す
  (`git worktree remove`。`--force` は付けない: 未コミットの変更ごと消すので hook `deny-force-worktree-remove.sh` が止める。汚れていれば git が拒否する)。残さない
- **レビュー・CI を待つ間も、worktree の変更を未コミットのまま置かない** (WIP の commit でよい)。他のセッションが worktree を片付けると、
  未コミットの変更は object にも残らず戻せない (commit 済みなら hash から戻せる。retro 876: 反証レビューを待つ間に worktree ごと消えた)
- **issue 番号は採番したら即 push する**。番号は複数セッションが同じ列から取るので、
  ローカルに置いている間は衝突が見えない (実測 2026-09-03 に 3 回衝突: 214 / 221 / 223。
  2026-09-06 に 4 例目 295 — 「その番号は空きへ戻した」と伝えられた側が、本文 62 行を書き切って
  から commit した数分のあいだに、伝えた側が同じ番号を取った。**解放の連絡は取得の証明にならない**)

## 🚨 push は「反映」ではない — 実体パスから動くものは `~/dotfiles` へ pull するまで古いまま

- **`~/dotfiles` の実体パスから起動されるもの**は、worktree の commit を push しても
  **`~/dotfiles` に pull するまで古いバージョンが動き続ける**。対象は `_claude/` (下節) だけでなく
  **`scripts/` と `bin/`** も: 稼働中の tmux サーバが読むのは `_tmux.conf` の bind が指す
  `${DOTFILES_DIR:-$HOME/dotfiles}/scripts/...` / `.../bin/...` であって、worktree のコピーではない
- **統合は「push して終わり」にしない**。`git push origin HEAD:master` →
  **`~/dotfiles/scripts/pull_main_checkout.sh`** → (conf を変えたなら reload) までで 1 セット
  - 🚨 本体の pull は **このスクリプトを通す** (lock を取ってから `git -C ~/dotfiles pull --rebase` する)。素の `git -C ~/dotfiles pull` を並行して打つと、
    片方がファイルを書き出している途中を見てもう片方が「untracked working tree files would be overwritten」で止まる (issue 544。2026-09-26 に 2 つの session が 1.2 秒差で pull した)。
    止まっても `git reset --hard` はしない (git がそう案内しても、他の session の作業を消しうる)
- 🚨 **設定を「消す」変更は、pull して reload しても稼働中のプロセスから消えない**。reload は書かれた行を足し直すだけで、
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
- 🚨 **push が成功したことを確認するまで worktree を消さない**。`push; pull; worktree remove` を `;` で
  繋ぐと、push が non-fast-forward で弾かれても後続が走り、**未 push の commit を持つ worktree を消す**
  (実測 2026-09-05 retro 266: 4 commit が一時的に参照なしになり、hash から復元した)。`&&` で繋ぐ
  - 🚨 `&&` でも、push の出力を `| tail` に通すと rc は tail のもので、同じ事故になる (retro 450)。push の rc は `> log 2>&1; rc=$?` で直接取る。
    この形 (push をパイプに通したまま worktree / branch を消す 1 本の Bash) は PreToolUse の `_claude/hooks/deny-piped-push-then-destroy.sh` が止める
    (字面で見る粗い判定。検出しない形と、分かっていて受ける偽陽性は hook の冒頭)
  - 🚨 **push できたかは HEAD ではなく、自分の commit (subject か patch-id) が origin にあるかで見る**。最初の commit で止まった rebase の
    HEAD は origin の commit を指す (retro 1003)。rebase の rc は `commit-with-pathspec.md` の push の再試行の項
- 🚨 **ファイルを書き換えるスクリプトは作業根を絶対パスの引数で受け、`cd` と相対パスに頼らない** (どの checkout を書くかが字面に出ない。retro 1003)
- 🚨 **本体への pull / worktree remove は `git -C ~/dotfiles` で対象を明示する**。worktree の cwd で
  `git pull` を打つと detached HEAD で必ず失敗する (同日 3 回)。`commit-with-pathspec.md` の
  「worktree からの merge / push も cwd 依存」と同じ罠の pull の形

## 🚨 worktree で `_claude/` を編集しても、その変更は効かない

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
  - 🚨 **PreToolUse の注入 (additionalContext) は stream-json の出力に載らない** (`hook_response` は SessionStart のものだけ。2026-10-28 に実測)。見えないのを「注入されていない」と読まず、transcript (`~/.claude/projects/<project>/<session>.jsonl`) の `hook_additional_context` / `hook_success` の attachment を読む (retro 953)
  - 🚨 **答えは最終応答 (stdout / `result`) から読まない**。headless でも Stop hook が block して続きを処理させるので、
    最後の返答が issue の点検結果に差し替わる (issue 573)。`--output-format stream-json --verbose` で回し、先頭の数行から答えを読む (答えの前に「読みます」の類の行が出ることがある)。
    Stop hook に促されて issue を書き換えないよう、書き込む道具は外す (外しても SessionStart / `paths:` の注入は変わらない。issue 573 で実測):
    `claude -p --model haiku --output-format stream-json --verbose "..." --disallowedTools "Edit,Write,NotebookEdit,Bash" </dev/null | jq -r 'select(.type=="assistant") | .message.content[]? | select(.type=="text") | .text' | head -3`
    - 🚨 **`--disallowedTools` は prompt の後ろに置く**。前に置くと可変長の引数が prompt まで道具名として飲み込み、`Input must be provided` で rc=1 になる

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
