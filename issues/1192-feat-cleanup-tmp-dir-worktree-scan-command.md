# 1192 (feat): cleanup-tmp-dir の worktree の数え方を 1 つのコマンドにする

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-19〜）

起票日: 2026-12-19

## 概要

skill `cleanup-tmp-dir` の「worktree の数え方と分け方」は手順を文章で持ち、走らせるたびに同じ bash を書き起こす。
issue 1119 (2026-12-02) で同じ指摘 (毎回 40 行ほどの bash を書く) を挙げ、ユーザーは「作らない。要るようになったら、この issue の詳細の節を出典に新しい issue を起こす」と決めた。
数え方は 2b143b257 (2026-11-12) で skill に入り、976091fbd (11-27) で通しで回した結果を足し、1119 (12-02) は「毎回」書くと記録している。2026-12-19 にも書き起こした (約 60 行) ので、少なくとも 3 回目以降になる。その条件に当たるとして起こす。作るかは改めてユーザーが決める。

## 詳細

### 2026-12-19 に書き起こしたもの

skill の手順をそのまま写した bash で、次を 1 件 1 行の TSV に出した。

- 根 (`~/src`・`~/dotfiles`) の下の repo を `find -maxdepth 6 -name .git -type d -prune` で挙げ、repo ごとに `submodule foreach --quiet --recursive` で submodule の checkout も足す (stderr の `fatal` を見て列挙が止まっていないかを確かめる)
- 各 checkout の `worktree list --porcelain` の先頭以外を拾い、同じ path を 2 回数えない (submodule の main と親の両方から見える)
- 1 件ごとに: 未コミットの変更 (`status --porcelain` の行数)・参照の無くなる commit (`rev-list --count HEAD --not --branches --remotes`)・途中の操作 (git-dir の下の `rebase-merge` など 6 種)・lock・`index` の mtime・中で動くプロセス (`lsof -d cwd -Fpcn` を 1 回取り、path と一致するか path + `/` で始まるもの)・`du -sh`
- skill の規則どおりに候補・別に聞く・実体の無い登録・残す (理由つき) に分ける
- 別に、根の下の `.git` ファイルで `gitdir:` が `/worktrees/` を含み実体の無いもの (登録の無い残骸) を探す

30 repo・54 checkout で、候補 3・実体の無い登録 1・残す 18 だった。

### 書き起こしで起きやすい誤り (道具にすると一度で済む)

- zsh で glob を書くと、無マッチが NOMATCH でコマンドごと落ちる (skill は `bash -c` を指示している)
- `submodule foreach --recursive` は入れ子の 1 つで失敗すると後ろを列挙しない
- プロセスの照合を前方一致だけにすると、名前の続く隣の worktree を巻き込む
- `gitdir:` が相対 path のとき、`.git` ファイルの dir から解決しないと在るものを残骸に数える

## 対応方針 (案)

- tmpclean にサブコマンド (`tmpclean worktrees -json`) を足し、上の数え方と分け方を返す。消すのは今までどおり repo の道具 (`bin/wt remove` / `git worktree remove`) に任せ、承認も skill が取る (tmpclean は数えるだけ)
- skill の「worktree の数え方と分け方」は、判定の規則の正本を道具の側に移し、skill には呼び方と読み方を残す
- 受け入れ条件: 上の「起きやすい誤り」の 4 つを、それぞれ fixture の repo で落ちる形にしたテストで固定する。1119 の 3 が求めた「列挙した repo と submodule の数・失敗した枝・走査が完了して 0 件と未完了の区別」を出力に出す
- 似た道具との分担: umbrella の `bin/wt` の `list` / `stale` が DIRTY・UNIQUE・7 日の候補の判定を持つ (1 repo ずつ・`wt create` で作った worktree だけ。SKILL.md も `bin/wt list` を参照している)。tmpclean に足すと判定が 2 か所に分かれるので、`bin/wt` の判定を呼ぶか、規則を 1 か所に寄せるかを着手時に決める
- 作らない場合の代わり: 書き起こした bash を skill の付録に置く案は採らない (判定の規則が skill の文章と付録の 2 か所になる)

## 関連

- issue 1119 (done): 同じ指摘と「作らない」の決定。この issue はその再提起の条件に当たる
- skill `cleanup-tmp-dir` の「worktree の数え方と分け方」

## 進捗

- [x] 作るかをユーザーが決める (2026-12-19、ユーザーがこの issue を「これをやって」と指示)
- [x] `tmpclean worktrees [-root <dir>]... [-days 7] [-json]` を足す (`src/tmpclean/worktrees.go`。使い方と出力の読み方は `src/tmpclean/README.md` の「worktrees」)
- [x] skill `cleanup-tmp-dir` の「worktree の数え方と分け方」を、道具の呼び方と出力の読み方に書き換える (列挙・測り方・区分の規則は道具の側が正本。2.5.0)
- [x] 受け入れ条件の 4 つと、設計レビューの指摘をテストで固定し、実装をわざと壊してテストが落ちるかを確かめる (下の表)
- [ ] 実装の敵対的レビュー (opus) と、直した差分へのもう 1 周
- [ ] skill の整合チェック 3 観点と `bin/skill-eval cleanup-tmp-dir`

### 設計で決めたこと

- **数えるのは tmpclean、消すのは repo の道具** (`wt_tool` が在れば `bin/wt remove`、無ければ `git --git-dir=<git_dir> worktree remove`)。
  `bin/wt` (umbrella の repo の道具) の判定を呼ぶ案は採らない: このマシンに umbrella は checkout されておらず、dotfiles は他の repo に依存しない。
  `bin/wt list` / `stale` は自分が `wt create` で作った 1 repo の worktree しか見ないので、submodule と他の道具が作った worktree を数える tmpclean と対象が重ならない。
  判定 (変更・参照の無くなる commit・7 日) は 2 か所に残るが、`bin/wt` 側を変えるなら umbrella の repo の issue で扱う。`src/pro-con/wtclean` は pro-con のカード専用で別の module なので使わない
- 列挙は submodule の checkout からではなく git dir (`<common-dir>/modules/**`) から辿る。`submodule foreach --recursive` の「途中で止まる」と、checkout の `.git` が消えた・壊れた submodule の取りこぼしを両方なくす
- git は全部 `--no-optional-locks` で打つ (設計レビュー P1: `git status` が index を書き戻すと、最後に触った時刻が今になり、他人の worktree に index.lock を作る)
- 無視されたファイル (`git worktree remove` が `--force` なしでも消す) を数え、1 件以上あれば候補でなく「別に聞く」に回す (設計レビューの外で足した)
- `lsof -d cwd` が 20 件未満しか返さなければ失敗とみなし、全件を「判定できない」で残す (空を「プロセスなし」と読まない)。path に ASCII 以外を含む worktree も、lsof が `\xNN` で返すので「判定できない」
- 失敗した枝は `failures` に出し、`complete=false`・rc=1 (JSON は書く)。根を 1 つも読めなければ rc=2。無い根は `skipped_roots` で、失敗に数えない

### テストと、実装をわざと壊した確かめ (2026-12-19。全部 `mutate-verify` で、狙ったテストが落ちた)

| テスト | 壊し方 | 落ちたときの出力 |
|---|---|---|
| ProcessMatchesOnlyInside | 照合を前方一致だけにする | wt-a に隣の wt-a2 のプロセスを数えた |
| DoesNotTouchIndex | `--no-optional-locks` を外す | index の mtime が 2 日前 → 今 |
| RelativeGitdirOrphan | 相対の gitdir を `.git` の dir から解決しない | 在る登録を残骸に数えた |
| BrokenSubmoduleDoesNotHideOthers | `modules/**` を辿らない | submodule の worktree が見えない |
| ZeroVersusIncomplete | 読めない dir を failures に積まない | complete=true のまま |
| Classify | 無視されたファイルの「別に聞く」を外す | ignored の worktree が candidate |
| Classify | lsof の件数の下限を外す | lsof の失敗で候補にした |

zsh の NOMATCH は、列挙を Go (`filepath.WalkDir`) で行うので起きない (shell を通らない)。

### 本物の根で回した結果 (2026-12-19、`~/src`・`~/dotfiles`)

repos 2528・submodules 1763、candidate 10・keep 3・orphan 81、47 秒。failures 1 件は `~/dotfiles/tmp` の下の読めない dir (他の作業の残骸)。
最初の run では checkout の消えた submodule の git dir (`worktrees/` を持たない) で `worktree list` が失敗して failures に出たので、
`worktrees/` の無い git dir は打たないようにした。
