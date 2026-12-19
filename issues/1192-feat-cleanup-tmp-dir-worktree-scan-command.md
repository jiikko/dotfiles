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
- [x] 実装の敵対的レビュー (opus) 1 周目 (下の表)
- [x] 直した差分へのもう 1 周 (2 周目。下の表)
- [x] 2 周目の直しへの 3 周目 (下の表)
- [x] 3 周目の直しへの 4 周目 (下の表)
- [x] 4 周目の直しへの 5 周目 (下の表)
- [x] 5 周目の直しへの 6 周目 (下の表)
- [x] 6 周目の直しへの 7 周目 (下の表)
- [x] 7 周目の直しへの 8 周目 (下の表)
- [x] 8 周目の直しへの 9 周目 (下の表。P1・P2 0 件で、敵対的レビューの周はここで閉じた)
- [x] skill の整合チェック 3 観点と `bin/skill-eval cleanup-tmp-dir` (整合チェックは下の節。直した後に 1 本で再確認し、unique のある ask の問いに無視されたファイルを書き足した。skill-eval は `COST-CAP cleanup-tmp-dir score=1 delta=1 cases=3/3` で rc=2: 3 ケースとも通ったが費用の上限の印が付いた)
- [x] root の `make test` (2026-12-20): 落ちたのは dupscan gate の 1 件 (`isRegistration` と pro-con の `isShim` が同じ形)。別の規約なので `dupscan:allow intentional` で除外し、gate を単独で回して rc=0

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

### 敵対的レビュー 1 周目 (opus、2026-12-19。P1 5・P2 4・P3 6、全部を直したか記録した)

自分で見つけた 1 件 (git を `subproc.GitArgs` を通さずに起こしていた。`test_git_calls_hardened.sh` は「コマンド名を受け取る helper に "git" を渡す形」を検出しない) と合わせて直した。

| 指摘 | 対応 |
|---|---|
| P1 assume-unchanged / skip-worktree の変更が status に出ず候補になる (remove で消えるのを再現) | `ls-files -v` で数えて残す (`hidden`) |
| P1 `refs/worktree/*` だけが指す commit が数えられず候補になる | rev-list の起点に `--glob=refs/worktree/*` を足す |
| P1 大小の違う path で登録した worktree の中のプロセスを見落とす | `safefs.WithinFold` で比べる |
| P1 symlink の根で、失敗を出さずに 0 件 (rc=0) | 根の symlink を解いてから歩く |
| P1 深さ 7〜8 の repo・bare repo を失敗に数えずに落とす | 深さの上限を 8 にそろえ、名前が `*.git` の bare repo を数える。それより深い・symlink の先・別名の bare は README の「検出しないもの」 |
| P2 repo の `core.fsmonitor` が走る | 上の GitArgs で止める。status は `GitRepoArgs` (filter) と `--ignore-submodules=dirty`。submodule を初期化した worktree は中を数えないので残す |
| P2 lsof が書き換える文字 (タブ・`\`) で照合できない | 制御文字・`\`・ASCII 以外を含む path は「判定できない」で残す |
| P2 skill の `worktree prune` が承認外の登録も消す | 実体の無い登録も `worktree remove <path>` で 1 件ずつ消す |
| P2 分け方の条件の半分にテストが無い | 途中の操作・lock・7 日未満・書き換える文字・入れ子の submodule・linked worktree の中の submodule・`wt_tool` のテストを足した |
| P3 根が全部無いと rc=0 の 0 件 | rc=2 で止める |
| P3 `status.showUntrackedFiles=no` で status が rc=128 | `--untracked-files=normal` を明示する |
| P3 orphan の stat の権限のエラーを捨てる | failures に積む |
| P3 linked worktree の中の submodule の git dir を辿らない | `<common>/worktrees/*/modules` も辿る |
| P3 submodule の worktree にも `bin/wt` を使わせる | `wt_tool` は repo 自身の worktree にだけ出す |
| P3 repo が根の外で worktree だけが根の中 | 直さない。登録はあるので残骸でもない。README の「検出しないもの」に書いた |

壊せなかった (レビュアーの記録): `--no-optional-locks` で index の mtime は変わらない / 無視されたファイルだけの worktree は ask / `Within` は隣の worktree を巻き込まない /
stash は worktree をまたいで共有なので remove で失われない / 壊れた submodule が後ろを隠す形 / lsof の失敗で全件 keep / rc・JSON と文書の食い違い。

直した後に、変えた判定ごとに実装を壊して確かめた (18 本。全部狙ったテストが落ちた)。1 本 (`GitRepoArgs` を素の `GitArgs` に戻す) は最初は緑のまま通った:
テストがファイルの大きさを変えていたので、git は中身を読まずに「変わった」と決め、clean filter を通さなかった。大きさを変えず mtime だけ変える形に直して落ちるのを確かめた。

### 敵対的レビュー 2 周目 (opus、2026-12-20。1 周目の直しを攻めさせた。P1 1・P2 3・P3 6、全部を直したか記録した)

| 指摘 | 対応 |
|---|---|
| P1 実体の無い登録 (`prunable`) を「登録だけが消える」として消すと、登録の HEAD・`refs/worktree` だけにある commit が参照を失う。dir を mv しただけの worktree も同じ (再現: mv 後に remove → `fsck --unreachable` に出た) | 登録 (`<git dir>/worktrees/<名前>`) を `--git-dir` にして commit を数え、あれば `ask`。根の中の `.git` のファイルが生きた登録を指し、登録の path と違うなら mv された worktree として `keep` (`git worktree repair` を案内)。skill の「消えるのは登録だけ」を直した |
| P2 連続の cherry-pick / revert で衝突を解いて commit した後 (`sequencer/` だけが残る) が候補になる | 途中の操作に `sequencer` を足した |
| P2 `--separate-git-dir` の repo・`.git` が symlink の repo を、失敗を出さずに数えない | `.git` のファイルが git dir を指すなら repo として辿り、`.git` の symlink も repo として数える。repo が根の外で worktree だけが根の中にあるものも、生きた登録から repo を辿るので数える (1 周目で「検出しないもの」にした項は消した) |
| P2 worktree の `config.worktree` の `core.worktree` が別の木を指すと、status が別の木を読み、無視されたファイルを見落として候補にする | status・ls-files・rev-list に `--git-dir` と `--work-tree` を明示した |
| P3 中のファイルを開いているだけ (cwd は外) のプロセスを見ない | 直さない。`lsof -d cwd` だけを見る。README の「検出しないもの」に書いた (全体の open を引く `collectOpen` は 30〜60 秒かかる) |
| P3 skill の `candidate` の定義に hidden・submodule が無い | 足した |
| P3 `--ignore-submodules=dirty` を外しても緑 | submodule の git dir のローカルの filter が走らないことを見るテストを足した |
| P3 途中の操作のテストが BISECT_LOG だけ | 7 種 (rebase-merge・rebase-apply・MERGE_HEAD・CHERRY_PICK_HEAD・REVERT_HEAD・BISECT_LOG・sequencer) を見る |
| P3 `projectKey` に lsof の書き換える文字の判定の写しが残る | `lsofEscapes` を呼ぶ |
| P3 README の「深さ 8」が曖昧 | 「`.git` が深さ 8 まで (repo の dir は深さ 7 まで)」と書いた |

壊せなかった (レビュアーの記録): pro-con wtclean の within を `safefs.WithinFold` に寄せた変更は旧の式と同じ / 共通の config の `core.worktree` は linked worktree に効かない /
初期化した submodule の filter は走らない / 1 周目の直し (在る worktree の `refs/worktree`・`showUntrackedFiles=no`・assume-unchanged・大小の違う path) /
fsmonitor・local filter・hook などの設定からコマンドを走らせる経路。未確認: `bin/wt remove` の挙動 (実物が見つからなかった)。

直した後に、変えた判定ごとに実装を壊して確かめた (9 本。全部狙ったテストが落ちた)。

本物の根で回すと、`.git` のファイルから辿る経路がテストの fixture の壊れた `.git` (`~/dotfiles/tmp` の下) を repo として打ち、failures が 1326 件になった。
git dir でないものを指す `.git` のファイルは辿らず、登録の形でないもの (`gitdir` のファイルが無い・持ち主が git dir でない・path に使えない文字) は orphan に出すようにした
(テストを足し、5 本の変異で確かめた)。あわせて、`.git` のファイルから辿り直すと同じ repo の submodule を数え直していた (submodules が 2567 になった) ので、打った git dir は二度数えないようにした。

### 敵対的レビュー 3 周目 (opus、2026-12-20。2 周目の直しを攻めさせた。P1 2・P2 2・P3 4、全部を直した)

2 周目で足した「`.git` のファイルと登録の突き合わせ」が、path の文字列で照合していたのが元だった。登録の dir (`<git dir>/worktrees/<名前>`) を鍵にして組み直した。

| 指摘 | 対応 |
|---|---|
| P1 repo ごと mv すると、dirty な worktree が「実体の無い登録 (prunable)」と「残骸 (orphan)」に分かれる。prunable を消すと repair できなくなり、残骸を手で消すと変更を失う (この repo の `.claude/worktrees/` の置き場では repo を mv すると必ずこの形) | 登録の無い `.git` と、名前が同じ prunable の登録を対にして両方 `keep` (repair を案内) |
| P1 登録の `gitdir` のファイルが無いだけの worktree (中の git は動く) を残骸にする | 生きた登録を指すのにその path で一覧に出ないものは `keep` (repair を案内)。残骸は「登録が無い・持ち主が git dir でない」だけ |
| P2 生きた worktree を cp すると、元の worktree を「移された」として誤った repair を勧める | 元の登録の worktree が生きていれば、写した dir を「コピー」として `keep`。元は触らない |
| P2 `--relative-paths` の prunable で登録を引けず、毎回 failure | 登録の相対の gitdir を登録の dir から解く |
| P3 大小の違う path を「移された」と出す | worktree の同一性を、symlink を解いて大小をそろえた path で見る (`wtKey`) |
| P3 dir は在って `.git` だけが無いものを「実体の無い登録」と出す | `keep` (git worktree remove は拒み、中のファイルは残っている) |
| P3 skill / README の orphans と prunable の定義が実装より広い | 直した |
| P3 登録を名前 (basename) で引く退行を見るテストが無い・コピーと repo の mv のテストが無い | 名前のぶつかる 2 つの worktree・コピー・repo の mv・相対の登録・大小のテストを足した |

壊せなかった (レビュアーの記録): bare repo の linked worktree に `--work-tree` を渡しても数えは変わらない / `.git` だけ無い dir の remove は git が拒む /
`--relative-paths` の生きた worktree は候補のまま / `lsofEscapes` への置き換えは旧の判定と同じ集合。試さなかった: 非 cone の sparse・symlink の根の下の移された判定。

直した後に、変えた判定ごとに実装を壊して確かめた (7 本。全部狙ったテストが落ちた)。本物の根: repos 942・submodules 7、candidate 19・ask 2・keep 15・orphan 498、failures 1 件 (読めない dir)。
候補は全部 `~/dotfiles/tmp` の下の実験の残骸。

### 敵対的レビュー 4 周目 (opus、2026-12-20。3 周目の直しを攻めさせた。P1 3・P2 1・P3 2)

| 指摘 | 対応 |
|---|---|
| P1 repo だけを mv した worktree (登録はまだ worktree を指す) を、一覧の行 (判定できない) と残骸の 2 回に出す | 一覧で数えた path は残骸にしない |
| P1 repo と worktree を両方 mv したとき、`.git` のファイルを歩く順で、対になるか (keep) 分かれるか (prunable と残骸) が変わる | 全部の `.git` のファイルから repo を辿り終えてから対を作る (2 段)。歩く順の両方をテストで見る |
| P1 外側の worktree の無視された dir (`.claude/worktrees/`) の中に生きた worktree があると、外側の ask を承認すると中ごと消える (外側の status には `!!` の 1 行しか出ない) | 中に別の worktree・repo・残骸を持つ worktree は `keep` |
| P2 大小を区別する volume で、大小だけが違う 2 つの worktree の片方を、失敗にも数えずに落とす | 片方しか数えないのは同じだが、`failures` に積む (complete が false)。大小を区別する volume を作っての実測はしていない |
| P3 対やコピーで足す keep の行の reason に `git -C <repo>` の仮置きが残る・repo が空 | 対の行は登録の repo を出す。根の外へ移した repo の残骸・根の外へ移した worktree の登録 (prunable に出る) は README の「検出しないもの」と skill の注意に書いた |

壊せなかった (レビュアーの記録): 別の repo の同じ名前の登録との対は keep に寄せるだけで候補は作らない / 移した worktree のコピー・生きた worktree のコピー /
大小違いの別の登録を取る (一致を先に探す) / `/var` と `/private/var` / 無視されていない入れ子 (外側が dirty になる) / 内側で動くプロセス (外側にも数える)。

直した後に、変えた判定ごとに実装を壊して確かめた (3 本。全部狙ったテストが落ちた)。変異の baseline で `TestWorktreesBrokenGitFilesAreNotFailures` が 20 回に 2 回落ちた:
失敗した回では、テストで作った「gitdir のファイルが無い登録」が走査の途中で消えていた (一時の出力で `stat` が no such file を返すのを見た)。fixture の `git commit` が背景で起こす自動メンテナンスが prune したと読む。
テストの git で `maintenance.auto=false` にすると 60 回とも緑 (前は 50 回に 4 回が赤)。消したのが自動メンテナンスであることは直接は見ていない (止めると消えなくなる、まで)。

### 敵対的レビュー 5 周目 (opus、2026-12-20。4 周目の直しを攻めさせた。P1 3・P2 1・P3 0)

| 指摘 | 対応 |
|---|---|
| P1 外側の worktree の無視された dir に、`.git` がファイルの repo (`--separate-git-dir`) を置くと、入れ子の判定に入らず、外側の ask を承認すると中の未コミットの変更ごと消える (再現) | 入れ子の判定を、根の走査の一覧から引くのをやめ、candidate / ask の worktree の中を深さの上限なしで歩き直す形にした (自分のもの以外の `.git` か bare repo の形 (HEAD と objects) があれば keep。読めない所があっても keep) |
| P1 深さ 8 より下の repo を「中に無い」と読み、外側を消させる (再現) | 同上。根の走査の深さの上限は列挙の欠落で、「中に無い」根拠にしない |
| P1 名前が `*.git` でない bare repo が中にあっても外側を消させる (出力まで再現) | 同上 |
| P2 大小を区別する volume で、生きた worktree と大小だけが違う残骸・コピーが出力から消える (dmg で再現) | 同じ dir かを、大小をそろえた鍵で組にしてから実体 (`os.SameFile`) で比べる。レビュアーの dmg で、残骸 `w` とコピー `x` が出ることを確かめた |

壊せなかった (レビュアーの記録): 外側の index に gitlink がある入れ子 (`git worktree remove` が submodule を理由に拒む) / 大小だけが違う生きた 2 つの worktree (別に数える)。
直した後に、変えた判定ごとに実装を壊して確かめた (4 本: 自分の `.git` のファイルに SkipDir を返す・bare の形を見ない・歩く深さに上限を戻す・同じ dir かを文字列で比べる。全部狙ったテストが落ちた)。
本物の根 (`~/src`・`~/dotfiles`) で 23 秒 (前の周と同じ)。入れ子で新しく keep になったのは、レビュアーが再現に置いた 2 つだけ。

### 敵対的レビュー 6 周目 (opus、2026-12-20。5 周目の直しを攻めさせた。P1 1・P2 1・P3 1)

| 指摘 | 対応 |
|---|---|
| P1 worktree の path そのものが symlink (手で mv して `ln -s` で残した形) だと、WalkDir が根の link に降りず、中の repo を見ないまま ask にする。`git worktree remove` は先の中身を消してから link の rmdir で失敗する (再現) | path が symlink の worktree は keep |
| P2 外側の中に `.git` だけが消えた worktree (同じ走査が「中のファイルを確かめる」で keep にした行) があっても、外側の ask の承認で中の未コミットのファイルが消える (再現。4 周目までの一覧の判定も prunable を除いていたので、前からある穴) | 同じ走査が出した行のうち dir が在るもの (prunable の登録の行を含む) と残骸が中にあれば、外側を keep |
| P3 大小を区別しない volume で `.GIT` という名前の gitlink ファイルを見落とす (再現。作為的な形) | `.git` の名前を大小を区別せずに比べる |

壊せなかった (レビュアーの記録): 中の symlink の dir の先にある repo (remove は link だけを消す) / 中の読めない dir (この再現では measure が先に keep にしたので、nestedRepo の読めない所の扱いはコードから読んだだけ) / WalkDir の SkipDir・SkipAll の誤用 / counted・sameDir (コードから読んだだけ)。
所要 (レビュアーの実測): 無視された dir に 90,301 個の dir を置いた worktree で、5 周目の前 4.3〜4.5 秒・後 6.5 秒 (交互に 2 回ずつ)。dir の数に比例して増え、止まる形は無かった。
直した後に、変えた判定ごとに実装を壊して確かめた (4 本: symlink の判定を外す・行の判定を外す・prunable の行を除く・`.git` を完全一致で比べる。全部狙ったテストが落ちた)。

### 敵対的レビュー 7 周目 (opus、2026-12-20。6 周目の直しを攻めさせた。P1 1・P2 1・P3 4)

| 指摘 | 対応 |
|---|---|
| P1 linked worktree では submodule を初期化せず空の dir を作る。そこに置いたファイルは `git status` (`--ignored` でも) に出ず、`git worktree remove` は rc=0 で消す (再現。前からある穴) | index の gitlink (mode 160000) の dir に中身があれば keep (`submodule_dirs`) |
| P2 ask の「branch に残して消す」で、`refs/worktree/*` にだけある commit を失う (attic は HEAD の 1 点で作り、作った後に数え直さない。再現) | skill の手順 6: attic を作った後に取り直し、その行の `unique` が 0 になったものだけを消す |
| P3 6 周目の `.git` の大小の比べ方が、直下の `.GIT` (大小を区別する volume の上の別の repo) も自分の `.git` と読む退行を入れた (再現) | 自分のものと読むのは直下のちょうど `.git` だけ。repo は大小を区別しない volume・worktree は dmg の上、の形で keep を確かめた |
| P3 親の dir が読めない (EACCES) worktree を、dir が在るのに prunable にする (登録を消すと index・reflog を失う。再現) | Lstat が「無い」以外で失敗したら「判定できない」(keep・failures) |
| P3 prunable の ask では attic の HEAD を引けない (`git -C <無い path>` が落ちる。branch を作れずに止まるので失うものは無い) | JSON に `registration` (登録の dir) を出し、skill は `git --git-dir=<registration> rev-parse HEAD` で引く |
| P3 消す直前の取り直しが区分しか比べない (ask の `ignored`・`unique` が承認の後に増えても消える。コードから読んだだけ) | skill の手順 6: 区分が同じでも、`dirty`・`ignored`・`hidden`・`unique` が承認したときより増えていたら消さずに承認を取り直す |

壊せなかった (レビュアーの記録): `refs/worktree/a/b` の入れ子の名前 (unique に数える) / dir が無く lock された登録 (keep) / 別の登録を指す `.git` (git の validate_worktree が拒む) / 大小を区別しない volume の `.GIT` / sparse-checkout (hidden で keep)。
未確認リスク (レビュアーが試していない・コードから読んだだけ。再現してから直す): worktree の中の無視された mount point を ask で承認すると、mount した volume の中身まで消えるか /
`NOTES_MERGE_WORKTREE` (notes の merge の途中) が `wtOps` に無い / 中に書き込めない (0555) dir があると、remove は作業木の削除が途中で失敗しても登録を消すか (skill の「rc≠0 なら消さずに報告」と食い違う)。
直した後に、実装を壊して確かめた (2 本: 中身のある gitlink を見ない・Lstat の失敗を全部「無い」と読む。2 本目は最初の当て方が同じ字面の別の行に当たって緑のまま通ったので、狙いの行に絞って当て直して赤を見た)。

### 敵対的レビュー 8 周目 (opus、2026-12-20。7 周目の直しを攻めさせた。P1 0・P2 1・P3 3。7 周目で直した 4 点そのものは壊せなかった)

| 指摘 | 対応 |
|---|---|
| P2 無視された dir が別の volume の mount point だと、ask を承認すると mount の中身まで消える (`git worktree remove` は中身を消してから mount point の rmdir で EBUSY、rc=255。登録も消える。dmg で再現。7 周目の未確認リスク 1) | 中を歩くときに dev が変わる dir があれば keep。自分で dmg を mount して、前の周のバイナリは ask・直したものは keep を確かめた |
| P3 notes の merge の途中 (`NOTES_MERGE_WORKTREE`・`NOTES_MERGE_PARTIAL` は登録の dir の下) が candidate になり、解決の途中の notes が rc=0 で消える (再現。未確認リスク 2) | `wtOps` に 2 つを足した |
| P3 書き込めない dir があると、remove は rc≠0 でも登録を消す (再現。未確認リスク 3。candidate なので commit は失わない) | skill: rc≠0 でも登録が消えうること・残った dir は次の走査で `orphans` に出ることを書き、「消していない」と書かせない |
| P3 消す直前の量の比較が、無視された dir の中身の増加を見ない (`--ignored=matching` は dir を 1 行で出すので `ignored` が増えない。再現) | skill: 比べる量に `bytes` を足した |

壊せなかった (レビュアーの記録): 同じ path を 2 つの登録が指す形 (`worktree add -f` は古い登録を置き換える) / filledGitlinks の変種 (dotfile だけ・読めない・ファイルに差し替え・symlink・衝突中) / ENOTDIR の Lstat / 自分の `.git` が `.GIT` の名前 (keep に倒れる)。
直した後に notes の 2 つを `wtOps` から外す変異で赤を見た。mount は Go のテストで dmg を起こさず、手で確かめた (上)。

### 敵対的レビュー 9 周目 (opus、2026-12-20。8 周目の直しを攻めさせた。P1 0・P2 0・P3 2。8 周目の 3 点は壊せなかった)

| 指摘 | 対応 |
|---|---|
| P3 消す直前の取り直しは量が「増えていたら」しか見ない。承認の後に無視された dir の中身を入れ替えると (`build/cache.bin` を消して `build/precious-notes.txt` を置く)、`ignored` は 1 のまま・`bytes` は減り、承認していないファイルが消える (再現。確度は低い) | skill 手順 6: 量が承認したときと「違っていたら」(減っていても) 承認を取り直す。1 語の直しなのでもう 1 周は回していない |
| P3 `git worktree remove` は登録の dir (`<git dir>/worktrees/<名前>`) も再帰で消すので、そこに mount した volume の中身が消える (再現。作為的) | 直さない。登録の dir に mount する理由が無く、実害の見込みがほぼ無い。再提起するなら、登録の dir に mount が置かれる実際の経路を添える |

壊せなかった (レビュアーの記録): 無視された dir の深い所の mount point (keep) / worktree の path そのものが mount point (git が空でない dir に作れない) / dev の比較の所要 (60,300 dir で 8 周目の前後とも 4.3〜4.8 秒、差は揺れの内) /
symlink の先の mount・APFS の同じコンテナの別の volume・firmlink (コードから読んだだけ) / `wtOps` の漏れ (AUTO_MERGE・REBASE_HEAD・BISECT_START は既にある印と同時に在る。読んだだけ) / rc≠0 の remove で承認していないものを失う形。

### skill の整合チェック (2026-12-20、観点を変えて 1 本ずつ。sonnet)

- 1 本目 (skill の中): 4 件。ignored だけの `ask` を載せる質問が無かった / 手順 6 の文の順が打つ順と逆だった / 区分名・欄名 (`dirty`・`registration`・`orphans`) の呼び方 / repo を引く `find` の深さが 6 で列挙 (8) と違った。全部直した
- 2 本目 (skill の外): 3 件。checklist の片付けの案内に worktree が無かった (直した) / 実体の無い登録を `--force` なしの `git --git-dir=<git_dir> worktree remove <path>` で消せるか未確認 (git 2.55.0 で rc=0・登録が消えるのを確かめた) / `bin/wt` はこの機械のどの repo にも無く、`-C <repo> remove`・`--discard-commits`・`.wt-teardown` は未確認のまま (`bin/wt` を持つ repo で初めて使うときに確かめる)
- 3 本目 (使う人の目で辿る): worktree の手順に 5 件。最初の表の範囲 (`unique` のある `ask` を入れない) / branch を作った後の照合で `unique` 以外の量も比べる / 実体の無い登録の `path` の意味 / 消せるものが 0 件・`complete` が false・20 件を超えるときの質問の出し方。直した。今回変えていない一時領域の手順への 4 件 (質問の数の切り方・`<本体>` の導き方・2 問目の選択肢が 1 つになる形・作り直したときの出力の上書き) は扱っていない

### 本物の根で回した結果 (2026-12-19、`~/src`・`~/dotfiles`)

repos 2528・submodules 1763、candidate 10・keep 3・orphan 81、47 秒。failures 1 件は `~/dotfiles/tmp` の下の読めない dir (他の作業の残骸)。
最初の run では checkout の消えた submodule の git dir (`worktrees/` を持たない) で `worktree list` が失敗して failures に出たので、
`worktrees/` の無い git dir は打たないようにした。

2 周目の直しの後 (2026-12-20、`tmp/issue-1192-2026-12-19/real4.json`): repos 933・submodules 7、candidate 16・ask 1・keep 11・orphan 496、23 秒、failures 1 件 (同じ読めない dir)。
前の repos 2528・submodules 1763 は数えすぎだった: `rev-parse` に失敗した repo も repos に数え、同じ submodule を repo ごとに数え直していた
(`find ~/src ~/dotfiles -maxdepth 9 -path '*/.git/modules/*' -name HEAD` で数えた submodule の git dir は 6 個)。orphan の増加は `~/dotfiles/tmp/yomiyasu-gap-*` の fixture (登録の形でない `.git`)。
