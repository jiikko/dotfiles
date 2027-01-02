# 1278 (feat): dir ごと `.gitignore` を移す・消す commit で、各 checkout に現れる管理外のファイルを知らせる

起票日: 2027-01-02

## 概要

dir を移す・消す commit はその dir の `.gitignore` も一緒に動かす。元の dir で ignore されていたファイル (ビルドの成果物など) は git の管理外なので、commit を取り込んだ各 checkout に残り、untracked として現れる。
作業する worktree には成果物が無いので、worktree の検査では見えない (retro 1274 の「踏んだこと」の 4 と提案 4。ユーザーの承認 2027-01-02)。
commit の差に `.gitignore` の移動・削除があれば、本体の checkout で今 ignore されているファイルを数えて知らせる hook を足す。止めない。

## 詳細

### 起きたこと (1263)

- slack-bbs を `src/archive/` へ移した commit は 79 本の変更の 1 本として、`src/slack-bbs/.gitignore` を `src/archive/slack-bbs/.gitignore` へ移した (rename)。
  中身は launcher (`bin/lib/go_autobuild.zsh`) の成果物を ignore する 2 行 (`/slack-bbs`・`/.autobuild.*`)
- 統合の後、本体の checkout の `src/slack-bbs/` には成果物の 4 ファイルだけが残り、`git status` に untracked で出た
- 移す commit を作った後に気づき、commit を 2 本足した: `src/archive/README.md` に残ることを書くものと、`./setup.sh` が最後に知らせる段 (`scripts/warn_archived_module_leftovers.sh`) を足すもの
- worktree の検査では見えなかった。worktree には launcher の成果物が無い

### どのくらい当てはまるか (2027-01-02 に数えた)

- dir ごとの `.gitignore` は 24 個 (`src/` の下の 20・`vendor/` の下の 3・root の 1)
- 本体の checkout の `src/` の下には ignore されて在るファイルが 88 個ある (`git status --porcelain --ignored -- src` の `!!` の行。launcher の成果物)。
  88 個は 17 の module に分かれている (`src/` の go.mod は 34 個)。これらの module を移す・消すと、同じことが起きる

### 同じ提案・決定が既に無いか

`issues/` の全体 (done・pending・epic を含む) を、`.gitignore` と untracked・管理外の語で探した。当たったのは 1263 (この出来事) と、`tmp/` の ignore が `~/.gitignore_global` 由来だという別の話 (132・195) で、同じ提案は無い。
`scripts/warn_archived_module_leftovers.sh` は、`src/archive/` へ移した module だけを、`./setup.sh` を打ったときに知らせる。この issue の hook は移す・消す commit を作った時点で、移し先を問わずに知らせる。

## 対応方針

| 決めること | 中身 |
|---|---|
| いつ出すか | commit の直後 (PostToolUse(Bash)。`inject-dupscan-candidates-on-commit.sh` と同じ入口で、いま作った commit を見る) |
| 何を見るか | commit の差 (`git show --name-status -M`) の中の、名前が `.gitignore` のファイルの削除 (D) と移動 (R の元のパス) |
| 何を数えるか | 元の dir について、本体の checkout (`main-checkout`) で `git status --porcelain --ignored -- <元の dir>` に `!!` で出るファイル。そのうち、`git check-ignore -v` の答える出どころが動かす `.gitignore` であるものだけを数える (親の dir の `.gitignore` などで ignore されているものは、移した後も ignore されたまま)。worktree で commit したときは、取り込む前の本体に元の `.gitignore` がまだ在り、ここで数えたファイルが取り込んだ後に untracked へ変わる。本体の checkout で直に commit したときは、元の `.gitignore` がもう無く、同じファイルは `??` で出る (下の「実装のときに決めること」) |
| 何を出すか | 元の dir・ファイルの数・名前 (上限つき) と、ほかのマシンの checkout にも在りうること。扱いの候補 (元の場所の ignore を残す・各マシンで消す手順と知らせを足す) を 1 行添える |
| 止めるか | 止めない。additionalContext で知らせるだけにし、どんな失敗でも無音で rc=0 にする。数えた結果が 0 個なら出さない |

### 実装のときに決めること

- `.gitignore` の中の行を消しただけの commit も見るか。見るなら、消した pattern に当たるファイルを数える
- 本体の checkout を決められないとき (`main-checkout` が rc=1) に、cwd の checkout を数えるか、出さないか
- commit した checkout が本体そのもののときの数え方 (worktree を使わない repo では、これがふつうの形)。元の `.gitignore` はもう無いので、`!!` では 0 個になる。元の dir の下の `??` を、commit の前の `.gitignore` の中身 (`git show <commit>^:<元のパス>`) に照らして数える形が候補
- 数の出し方。`git status --porcelain --ignored` は、丸ごと ignore された dir を 1 行にまとめる (`!! build/`)。今の `src/` の 88 行に dir の行は無いが、`build/` を持つ repo ではファイルの数より少なく出る。行の数として出し、dir の行は dir と分かるように出す

### 検出しない形

- ほかのマシンの checkout (この hook からは見えない。知らせの文に書くだけ)
- commit を経ない時点 (`git mv` を打った直後)。commit の時点で拾う
- `inject-dupscan-candidates-on-commit.sh` の冒頭の「検出しない形」(merge の commit・cherry-pick と rebase・字句で commit と読めない起動)。同じ入口を使うので、同じ形を検出しない

## 受け入れ条件

- [ ] `.gitignore` を移す・消す commit で、本体の checkout に、その `.gitignore` が ignore しているファイルが在れば、dir と数が出る (fixture: 本体と worktree を持つ repo)
- [ ] 本体の checkout で直に commit したときも、同じファイルが出る (fixture: worktree の無い repo)
- [ ] そのファイルが無い commit と、`.gitignore` が差に無い commit では出ない。親の dir の `.gitignore` が ignore しているファイルは数えない
- [ ] 止めない (rc=0・deny なし)。repo の外・本体を決められない、のどれでも無音
- [ ] 検出しない形をスクリプトの冒頭に書く
- [ ] 入口: `src/archive/README.md` の「module をここへ移すとき」からの 1 行

## 関連ファイル

- `_claude/settings.json` (PostToolUse の `Bash`)・`_claude/hooks/inject-dupscan-candidates-on-commit.sh`・`_claude/hooks/lib/fresh_commit.sh` (いま作った commit を決める入口)
- `scripts/warn_archived_module_leftovers.sh`・`setup.sh`・`src/archive/README.md`
- `bin/main-checkout`
- 1274 (この提案の出どころ。2027-01-02 に決着して done へ移した。この issue は継続)・1263

## 反証レビューの結果 (2027-01-02)

1279 と同じレビュー (opus の読み取りだけのサブエージェント 1 体) に通した。この issue への指摘は 3 件 (P2 が 2・P3 が 1)。どれも裏を取って反映した。却下は無い。

| 重さ | 指摘 | 反映 |
|---|---|---|
| P2 | 「取り込む前の本体には元の `.gitignore` がまだ在る」は、本体の checkout で直に commit すると成り立たない (`??` で出て、0 個と数える) | 「何を数えるか」を条件つきにし、「実装のときに決めること」と受け入れ条件に足した |
| P2 | 丸ごと ignore された dir は 1 行にまとまるので、数がファイルの数にならない場合がある | 「実装のときに決めること」に足した |
| P3 | 「`src/` の module を移す・消すたびに」は言い過ぎ (88 個は 17 の module の分) | 直した |

反証できなかった主張: `.gitignore` の数 (24・20・3・1)・88 個・commit の差 (79 本の変更と rename)・同じ提案が既に無いこと。

## 進捗

- [x] 反証レビューと、指摘の反映 (2027-01-02)
- [ ] 実装
