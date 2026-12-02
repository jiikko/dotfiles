# 1135 (feat): 本体の checkout (~/dotfiles) への書き込みを PreToolUse の hook で止め、worktree へ誘導する

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

`.claude/rules/worktree-per-session.md` は「`~/dotfiles` に留まってよいのはファイルを書かない作業だけ。1 ファイルでも編集するなら worktree へ出る」と書く。
これは文で守っているだけで、本体の checkout を書き換えても何も止めない。

破った例として確かめられたのは retro 1003 の 1 件で、これは Bash 経由の書き込み: 相対パスで書く書き換えスクリプトを
`cd /Users/koji/dotfiles && …` の行に続けて打ち、本体の 6 ファイルを書き換えた。Edit / Write で本体を書き換えた例は、この起票の時点では探していない。
`worktree-per-session.md` の「なぜ」節 (2026-09-03) は、共有 working tree で作業して他のセッションの WIP で `pull --rebase` が止まった話で、何の道具で書いたかは書かれていない。

したがって Edit / Write だけを止める hook では、確かめた事故を止められない。Bash の書き込みも対象に含めるかを含めて設計する。

## 対応方針 (案)

- 対象: 書き込み先の実パスが本体の checkout の中。ただし次は通す:
  - 本体の中に置かれた worktree (`.claude/worktrees/` の下。`.gitignore` にあり、`claude -w <name>` の pro-con の PG / PM / 取り込みの係の worktree がここにある。ハーネスの `EnterWorktree` も同じ置き場を使うかは未確認)。
    判定はパスの包含ではなく、そのパスが属する worktree (`git -C <dir> rev-parse --show-toplevel`) が本体かどうかで行う
  - `tmp/` の下 (作業ファイルの置き場。`~/.claude/CLAUDE.md`「一時ファイルの配置」)
  - 環境変数で外したとき
- Edit / Write: 書き込み先のパスで判定する
- Bash: `_claude/hooks/deny-tmp-root-write.sh` は先頭の `cd X &&` を cwd に反映してリダイレクトの宛先を拾っている。同じ作りで、本体の cwd で打つ書き込み (リダイレクト・`sed -i`・既知の書き換えスクリプト) を
  どこまで拾うかを決め、拾わない形を冒頭に「検出しない形」として書く (`adversarial-review-own-safeguards.md` §8)
- 止めたときの案内: worktree を作るコマンド (ハーネスの `EnterWorktree` か `git worktree add --detach`) と、作った後に同じ編集をやり直すこと

## 受け入れ条件

- [ ] 本体の中 → deny / `~/dotfiles-wt-*` の兄弟の worktree → 通す / `~/dotfiles/.claude/worktrees/<name>/` の入れ子の worktree → 通す /
  前方一致するだけの兄弟 (`/Users/koji/dotfiles-x/`) → 通す / `tmp/` の下 → 通す / 他の repo → 通す、をテストで確かめる
- [ ] Bash の場面: retro 1003 の形 (`cd ~/dotfiles && <相対パスで書く>`) を止めるか、止めないなら検出しない形に書いてあることを確かめる
- [ ] hook が判定できないとき (git が無い・パスが解決できない) にどちらへ倒すかを決めて冒頭に書く
- [ ] 実装をわざと壊して確かめる: 本体の判定を外すとテストが落ちる / 入れ子の worktree の判定をパスの包含に戻すとテストが落ちる
- [ ] `worktree-per-session.md` の「やらないこと」の該当項を、hook が止める旨に書き換える

## 決めること

- **`~/.claude/settings.json`・`~/.claude/CLAUDE.md` などは `~/dotfiles/_claude/` への symlink**。実パスで判定すると、別の repo のセッションがこれらを Edit したとき
  (update-config の skill・memory の運用) にも止まる。symlink 越しの書き込みを止めるか通すか
- ユーザーがその場で本体の小さな編集を頼んだときの逃げ道 (環境変数・1 回だけ許す印) を用意するか
- issue の claim は `scripts/issue_claim.sh` が一時 worktree で行うので対象に入らない。glogx の `n` など人の操作は Claude の hook を通らないので影響しない

## 関連ファイル

- `.claude/rules/worktree-per-session.md` / `.gitignore` (`.claude/worktrees/`)
- `_claude/hooks/deny-tmp-root-write.sh` (Bash の `cd X &&` を cwd に反映する前例。冒頭は PreToolUse(Bash / Write) で、Edit は検出しないものに挙がっている)
- `_claude/settings.json` (hook の登録)

## 進捗

- 起票のみ
