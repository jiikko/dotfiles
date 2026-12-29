# tmpclean

溜まった一時ファイルなどを数え、**ユーザーが承認した plan の範囲だけ**、**生きているもの・使用中のものを避けて**、**ゴミ箱へ移す** CLI `bin/tmpclean`。種類は 5 つ:

- `session`: Claude Code の scratchpad (`/private/tmp/claude-<uid>/<project>/<session-id>/`)
- `tmpdir`: `$TMPDIR` の直下
- `derived-data`: Xcode の DerivedData のうち、持ち主の消えたもの
- `prefs`: `~/Library/Preferences` の UUID 入りの plist のうち、選んだ形のもの
- `gone-source`: 元のファイルが消えたキャッシュと履歴 (nvim の luac・undo・swap、Python の pyc など)

手順 (数える → 候補を見せる → 承認 → 移す) は skill `cleanup-tmp-dir`。dotfiles の `tmp/` は消さない (`make clean-tmp`。数えるだけなら下の `CountDir`)。

```
tmpclean count [-json]
tmpclean prefs-shapes [-days 7] [-json]
tmpclean gone-sources [-days 7] [-json]
tmpclean plan  -kinds session,tmpdir,derived-data,prefs,gone-source -out <dir> [-session-days 7] [-tmpdir-days 3]
               [-prefs-shape <形> ...] [-prefs-days 7] [-prefs-nonempty]
               [-gone-dir <置き場> ...] [-gone-days 7] [-gone-history] [-json]
tmpclean apply -plan <dir>/plan-<ID>.json -approve <ID> [-json]
tmpclean sweep [-days 3] [-json]
tmpclean worktrees [-root <dir>]... [-days 7] [-json]
```

- `plan` は何も動かさず、候補を `<dir>/plan-<ID>.json` に書く。ID は中身 (作成時刻・選ぶ条件・候補) の hash
- `apply` は plan の ID を計算し直して `-approve` と照合し (1 時間を超えた plan は断る)、**plan に載っていて今も候補であるもの**だけを、
  1 件ずつ判定し直してから `~/.Trash/tmpclean-<日時>-<ID>/<kind>/[<project>/]<名前>` へ移す (gone-source だけは、置き場の並びを保つ)。何をどこへ移したかは `<dir>/moved-<ID>.jsonl` (1 件ごとに fsync)
- 終了コード (doctor の exitcode とは別の語彙): 0 = 走り切った / 1 = 移せなかったものがある / 2 = 前提の検査で止めた (1 件も移していない) /
  3 = 実行環境の失敗 / 4 = 途中で止めた (一部は移した)。`worktrees` では 1 = 列挙か判定に失敗した枝がある (出力は書く) / 2 = 根を 1 つも読めない

## worktrees (issue 1192)

根 (`-root` を渡さないと `~/src` と `~/dotfiles`) の下の repo と submodule の git worktree を数えて 4 つに分ける。**何も動かさない**
(消すのは skill `cleanup-tmp-dir` が承認を取ってから)。分け方の正本は `worktrees.go` の `classify`。

- 列挙: 根 (symlink なら解いてから) の下を歩いて (`.git` が深さ 8 まで。repo の dir は深さ 7 まで)、`.git` の dir (か git dir への symlink) を持つ repo と名前が `*.git` の bare repo を探し (刈るのは git dir だけなので入れ子の repo も見つかる)、各 repo の
  `<common-dir>`・`<common-dir>/modules/**`・`<common-dir>/worktrees/*/modules/**` (linked worktree の中の submodule) の git dir ごとに `git worktree list --porcelain -z` を打つ。submodule の checkout から辿らないので、
  checkout の `.git` が消えた・壊れた submodule の worktree も見える。`worktrees/` を持たない git dir は打たない。
  根の下の `.git` のファイル (linked worktree・`--separate-git-dir` の repo・submodule の checkout) からも、まだ打っていない git dir の repo を辿る (repo が根の外にある worktree も見える)
- 測るもの: 未コミットの変更と無視されたファイル (`status --ignored=matching`)、assume-unchanged / skip-worktree のファイル (`ls-files -v`。status に出ない)、
  参照の無くなる commit (`rev-list HEAD --glob=refs/worktree/* --not --branches --remotes`)、
  途中の操作 (rebase・merge・cherry-pick・revert・bisect、連続の cherry-pick / revert の `sequencer/`)、lock、最後に触った時刻 (`<git-dir>/index` の mtime)、中で動くプロセス (`lsof -d cwd`。
  path と一致するか path + `/` で始まるもの。大文字小文字は区別しない)、大きさ。参照の無くなる commit があれば origin/HEAD (無ければ origin/master・origin/main) と比べる
- status・ls-files・rev-list は `--git-dir` と `--work-tree` を明示する (worktree の `config.worktree` の `core.worktree` が別の木を指しても、その worktree の木を読む)。
- git は全部 `subproc.GitArgs` を通す (`--no-optional-locks` で、status が index を書き戻して最後に触った時刻を今にするのと、他人の worktree に index.lock を作るのを止める。
  数える repo の設定の `core.fsmonitor` なども走らせない)。status はさらに `GitRepoArgs` で repo のローカルの filter を止め、`--ignore-submodules=dirty` で
  submodule の中の git を起こさない。その分 submodule の中の変更は数えないので、submodule を初期化した worktree (`has_submodules`) は `keep`。初期化していない submodule の dir に中身がある worktree (`submodule_dirs`。中のファイルは status に出ない) も `keep`。実体の無い登録は `registration` に登録の dir を出す (HEAD を引くため)。親の dir が読めず在るかを確かめられない登録は prunable にせず「判定できない」
- 区分: `keep` (変更・assume-unchanged / skip-worktree・途中の操作・submodule・lock・プロセス・N 日未満・判定できない) → `ask` (参照の無くなる commit か、無視されたファイルがある。
  `git worktree remove` は無視されたファイルを `--force` なしでも消す) → `candidate`。実体の無い登録は、登録だけが持つ commit (登録の HEAD・`refs/worktree/*` から辿れて branch / remote に無いもの) があれば `ask`、無ければ `prunable`。
  `.git` のファイルと登録は、登録の dir (`<git dir>/worktrees/<名前>`) を鍵に突き合わせる。`git worktree repair` で戻る形は `keep`: 生きた登録を指すのにその path で一覧に出ない
  (dir を mv した・登録の `gitdir` のファイルが壊れた)・repo ごと mv して、登録の無い `.git` と名前が同じ実体の無い登録が対になる・dir は在って `.git` だけが無い登録。
  生きた worktree の写し (同じ登録を指す別の dir) も `keep`。根の下の全部の `.git` のファイルから repo を辿り終えてから対を作る (歩く順で結果を変えない)。
  中に別の worktree・repo・残骸を持つ worktree も `keep` (`git worktree remove` は中ごと消す。中が外側の無視された dir にあると、外側の status には `!!` の 1 行しか出ない)。
  これは candidate / ask の中を深さの上限なしで歩き直して決める (自分のもの以外の `.git` (大小を問わない) か bare repo の形があれば残す。読めない所があっても残す)。根の走査が列挙しない repo (深さ 7 より下・外の git dir を持つ・名前が `*.git` でない bare) も見つける。
  同じ走査が出した行のうち dir が在るもの (`.git` だけが消えた worktree・残骸) が中にあっても残す。worktree の path そのものが symlink なら残す (`git worktree remove` は先の中身を消してから失敗する)。中に別の volume の mount point があっても残す (mount の中身を消してから mount point の rmdir で失敗する)。登録の `gitdir` が相対 (`--relative-paths`) なら登録の dir から解く。同一性は symlink を解いて大小をそろえた path で組にし、組の中を実体 (`os.SameFile`) で比べる (大小を区別する volume の、大小だけが違う 2 つの dir を別に数える)
- `orphans`: 根の下 (深さ 8) の `.git` ファイルのうち、gitdir が `<git dir>/worktrees/<名前>` を指し、その dir が無い (path に使えない文字を含むものも) か持ち主が git dir でないもの。名前が同じ実体の無い登録があれば対にして `keep` にし、残骸にしない (相対の gitdir は `.git` の dir から解決する)。
  git dir でないものを指す `.git` のファイル (テストの fixture によくある壊れたもの) は repo でも worktree でもないので数えない
- `complete` が false なら `failures` に失敗した枝 (読めない dir・git の失敗・lsof の失敗) がある。0 件と未完了を分けて読む。無い根は `skipped_roots` に出し、失敗に数えない (根が全部無いときは rc=2 で止める)

## derived-data (issue 1017)

`~/Library/Developer/Xcode/DerivedData` の直下の `<名前>-<英小文字 28 字>` の dir のうち、持ち主 (info.plist の `WorkspacePath`。`plutil` で読む) が
無いと言い切れるものだけを候補にする。古さ (mtime) では選ばない (1 つで数十万ファイルあり全部を歩くと重い。持ち主が在るものは古くても次のビルドで使う)。
`count` は数えない (skill は `du -sh` で見せる)。

- 持ち主が「無いと言い切れる」: 絶対パスで正規化済み、`Lstat` で無い (切れた symlink は在る扱い)、存在する最も近い祖先が 2 階層以上の深さにある
  (`/Volumes/<名前>` が外れているだけのものは残す)
- SwiftPM の package を xcodebuild でビルドすると、info.plist を持つ `<package 名>-<hash>` と別に、Build・SourcePackages を持ち info.plist の無い
  `<ディレクトリ名>-<hash>` ができる (2026-11-03 に実測。容量の大半はこちら)。info.plist の無い dir は、同じ hash で info.plist を持つ entry が 1 つ以上あり、
  その全部の持ち主が消えているときだけ候補にする
- 持ち主が分からないとして残すもの: `/Volumes/` の下 (外付けの volume は外れているだけかもしれない)・存在する最も近い祖先が symlink (その先の volume が
  外れていると、中の持ち主は無いように見える)・info.plist が symlink / dir / 読めない (その hash の info.plist の無い兄弟も残す)
- 残す: 形の違う dir (`ModuleCache.noindex` など)・symlink・持ち主が在る・持ち主が分からない・開かれている。残した理由は持ち主の状態で分けて出す
  (`持ち主が在る` / `持ち主が分からない`、info.plist の無い dir は同じ hash の持ち主が在る / 分からない / 同じ hash の info.plist も無い)。
  理由ごとの容量と大きい順のパスは `plan -kept-detail` で出す (残したものを全部歩くので、指定したときだけ)。
  apply の移す直前の読み直しで根を読めなければ、移せなかったもの (rc=1) に数える。根が読めても、その entry の info.plist を読めない・plutil が失敗したときは
  持ち主が分からないとして残す (rc=0。plan の判定と同じ扱い)。読み直しの途中で根そのものが消えたときも rc=1 になる (移しすぎはしない)。
  1 件ずつ、移す直前に `lsof +D` と持ち主を取り直す
  (同じ apply の中で先に移した info.plist の hash は、持ち主が消えていたものとして数える。`lsof +D` は 2.5 万ファイルの DerivedData で 0.5 秒。2026-11-03 実測)。
  apply は plan の種類も今の候補の種類と照合する。移し先は `~/.Trash/tmpclean-<日時>-<ID>/derived-data/<名前>`
- 検出しないもの: Xcode の設定で DerivedData の場所を変えている (既定の場所だけを見る) / 同じ hash で info.plist を持つ entry が 1 つも無い dir
  (持ち主が分からないので残す) / `/Volumes` 以外に置いた mount point (`~/mnt/nas` など) が外れて空の dir として残っているときの、その下の持ち主 /
  持ち主の確認から移すまでの窓 (1 件ぶん) / 数十万ファイルの DerivedData で `lsof +D` が 60 秒の上限を超えると「判定できない」で移せない (rc=1。大きいものでは未実測) /
  検査点は根の和で見る (種類ごとに根を分けない。session・tmpdir と同じ)

## prefs (issue 1101)

`~/Library/Preferences` の直下の、名前が `.plist` で終わり、UUID を含み、`com.apple.` で始まらない通常のファイル。テストが `UserDefaults(suiteName:)` で作った
suite の plist が溜まる (2026-11-20 にこの機械で 30 形・11,469 件)。本物の設定が同じ dir に並び、名前に UUID を含む本物の設定もあるので、
「UUID を含めば候補」にはしない。`.plist` を除いた名前の UUID を `<UUID>` に置き換えた形ごとに `prefs-shapes` で数え、`plan` は `-prefs-shape` で選んだ形だけを見る
(形がテストの残骸かを決めるのは、ソースを読む skill の手順)。

- 候補: 選んだ形・通常のファイル・`-prefs-days` (1〜3650) より古い・全体の lsof の写しに出ない・空の dict (binary は trailer と offset table の範囲を確かめてから top の object の marker、
  XML は `<plist>` の下の dict が子を持たないか)。中身があるもの・空かを判定できないもの (形式が違う・壊れている・1 MiB 超) は `-prefs-nonempty` を付けたときだけ候補
- plan の項目は選んだ時点の mtime を持つ。apply は作り直した候補と、移す直前の `Lstat` の両方で、通常のファイル・mtime が plan と同じかを確かめる
  (dev/ino だけでは、同じ inode のまま書かれたものを見分けられない)。1 件ずつの lsof は取らない (plist は cfprefsd が読み書きし、開いたままにしない。
  1 件 0.3 秒の lsof は 1 万件で 1 時間かかり、何も検出しない)
- 検査点は、prefs を選んだ plan でだけ Preferences の根を受け付け、根の直下・選んだ形の名前・通常のファイルのものだけを通す。移し先は `~/.Trash/tmpclean-<日時>-<ID>/prefs/<名前>`
- 根を読めなければ止める (2。0 件に丸めない)。根が無ければ 0 件
- 検出しないもの: 形をユーザーが選ぶので、本物の設定の形を選べば移す (ゴミ箱から戻せる) / 古さの閾値の内側で使われている suite / 移した suite を開いたままの process が
  書けば cfprefsd が plist を作り直す / 最後の `Lstat` から rename までの窓 (1 件ぶん) / container の中の Preferences と `ByHost/` の下 /
  根は `os.UserHomeDir()` (`$HOME`) から決める (DerivedData と同じ) / prefs だけを選んでも全体の lsof を前提にする (他の種類と同じ)

## gone-source

`~/.cache`・`~/Library/Caches`・`~/.local/state` の下の、元のファイルのパスを名前に持つもののうち、元のファイルが消えたもの。
nvim の luac (`vim.loader` のキャッシュ)・undo・swap・backup や、`PYTHONPYCACHEPREFIX` で 1 か所に集めた Python の pyc が当たる。
作る道具は元のファイル 1 つにつき 1 つ書き、元のファイルが消えても片付けない。消した worktree やテストの一時ファイルの分が溜まり続ける
(2026-12-28 にこの機械の `~/.cache/nvim/luac` は、27,459 個のうち 26,467 個の元のファイルが無かった)。
道具の一覧は持たず、名前の付け方で探す (知らない道具のものも見つかる)。`gone-sources` が置き場ごとに数え、`plan` は `-gone-dir` で選んだ置き場だけを見る。

- 読める名前 (`gone.go` の `sourceOf`): パスを URL の形で書いたもの (`%2fUsers%2fme%2fa.luac`) / `/` を `%` に置き換えたもの (`%Users%me%a.txt`) /
  元のパスの並びを写した置き場 (`<置き場>/Users/me/a.cpython-39.pyc`)。どれも、最初の要素が `/` の直下の dir のときだけパスと読む
- 「消えた」と言い切る条件 (`sourceState`) は derived-data の持ち主の判定に、名前の読み方の分を足したもの。1 つでも外れたら残す
  - 元のパスが `Lstat` で無く、在る一番近い祖先が 2 階層以上の深さにあって symlink でなく、`/Volumes/` の下でない
  - 名前を末尾から 1 字ずつ短くしたパスも、全部無い (道具が末尾に足す `.swp`・`~`・`.vim` などの一覧を持たないため)
  - `/` を `%` に置き換えた名前では、`%` を元の名前の字と読んだパスも、全部無い
- 履歴 (消すと作り直せない undo・swap・backup) は `-gone-history` を付けたときだけ候補。`/` を `%` に置き換えた名前のものと、`~/.local/state` の下のものを履歴とする
  (undo を `~/.cache` に置く vim の設定があるので、場所だけでは決めない)
- 候補: 通常のファイル・`-gone-days` (1〜3650) より古い・全体の lsof の写しに出ない (編集中のファイルの swap は写しに出る)。キャッシュと undo は読み書きの間しか
  開かれないので、1 件ずつの lsof は取らない。apply は移す直前に、mtime が plan と同じか・元のファイルが今も無いかを取り直す
- 検査点が通すのは、選んだ置き場にあって、名前から元の場所を読み取れる、通常のファイルだけ
- 移し先は `~/.Trash/tmpclean-<日時>-<ID>/gone-source/<根の名前>/<根から下の並び>/<名前>`。根の名前は先頭の点を落とした `cache`・`Caches`・`state`
  (点が付いたままだと、Finder でゴミ箱を開いても見えない)
- 選んだ置き場を読めない・元の場所を読み取れるものが 1 つも無いときは止める (2)。`gone-sources` は、読めなかった dir を `unreadable` に挙げて続ける
  (macOS が保護しているアプリのキャッシュがある)
- symlink の先へは降りない。根の中を指すものは実体のほうで数える。根の外を指すもの (`~/.cache/nvim` を別の場所へ向けたものなど) は件数に入らず、`unreadable` にも出ない
- 検出しないもの: git のブランチの切り替えで今だけ無いファイル (消えたと読む。履歴を移しても、ゴミ箱から戻せる) / `/Volumes` 以外に置いた mount point が外れて
  空の dir として残っているときの、その下のファイル (derived-data と同じ) / 元のファイルは消えたが、名前の始めが同じ別のファイルが在るもの (在ると読んで残す) /
  道具が `usr` や `opt` という名前の dir の下に、`__pycache__` を作らずに置いた `a.cpython-39.pyc` (`/usr` や `/opt` のものと読む) /
  名前が hash のキャッシュ (元のパスを読み取れない) / 移した後に残る空の dir (移すのはファイルだけ) / 最後に確かめてから rename するまでの間 (1 件ぶん)

## sweep (承認なしで消す唯一の経路。issue 851)

`$TMPDIR` の直下に Swift のツールチェーン (swift-driver の `ArgsResolver`。sourcekit-lsp・SwiftPM・`swiftc -c`・`swift -e`) が残す
空の `TemporaryDirectory.XXXXXX` だけを、承認なし・ゴミ箱を経由せずに消す。SessionStart hook (`_claude/hooks/tmpdir-swift-sweep.sh`) が
1 日 1 回、lockman で 1 本にして裏で走らせる。結果は `~/.cache/dotfiles-tmpdir-sweep/` の `sweep.log` / `last.json`。

- 消すのは「空」か「空の `.keep-directory` だけ」のもので、`safefs.RemoveEmptyDir` が fd で実体を照合し、最後の rmdir は kernel が
  空でなければ断る。失うのは空のフォルダと長さ 0 のファイルだけ
- 残す: 名前が違う・フォルダでない (symlink を含む)・開かれている・自身か中が N 日 (既定 3) 以内・socket / FIFO を含む・
  **動いている Swift のツールのうち一番古いものの起動より後に作られた** (そのツールが後で応答ファイルを書きうる。Xcode を開いたままだと消えない)。
  Xcode.app・Toolchains・CommandLineTools の中にあっても、make・git は Swift のツールに数えない (dev ループの make が何日も範囲を止めていた。issue 854)
- ps・lsof が読めなければ何も消さずに止める (2)

## 守り (層を重ねる。どれも回帰テストと変異で固定してある)

生きているセッションは外から完全には見分けられない (claude 本体は `CLAUDE_CODE_SESSION_ID` を環境変数に持たず、Desktop から起動したものは
`PWD` も持たず、会話の記録も scratchpad も開いたままにしない。2026-10-21 実測)。なので層を重ね、最後の層をゴミ箱 (戻せる) にしている。

| 層 | 中身 |
|---|---|
| プロジェクト単位 | 生きている claude (`pgrep -a -x claude` ∪ command に `claude-code` / `/claude/versions/` / `/claude` ∪ claude の子孫でなく UCOMM がバージョン番号) の cwd から本体と同じ規則で project 名を導き、その project のセッションは移さない。200 字を超える名前は先頭 200 字の前方一致 |
| ID | 子孫のシェルの環境変数の `CLAUDE_CODE_SESSION_ID`・argv の `--resume` / `-r` / `--session-id`・自分の ID |
| 判定不能で止める | cwd を読めない・ASCII 以外や `\` (lsof のエスケープ) を含む・導いた project が無い・起動時の `PWD` と違う・自分の claude の導出が自分の scratchpad と合わない → `session` を止める (2)。親が先に終わった claude の内蔵の検索 (`( find … & )` など) も claude に数えるので、その cwd に当たる project が無いと、検索が終わるまで止まる |
| 使用中 | lsof の全体の写し (100 件未満なら失敗とみなす) と、移す直前の 1 件の取り直し (stdout・stderr・rc の 3 つで判定。判定不能は残す) |
| 古さ | 自身と中の全部 (ファイルも dir も) が N 日より前。走査に失敗したら残す。`$TMPDIR` では socket / FIFO を含むもの・`com.apple.*`・rename を拒む属性 (immutable・append・SIP の restricted / nounlink) が付いたもの・symlink も残す |
| plan を信用しない | apply は候補を作り直して plan との交わりだけを移す。dev/ino が変わったものは残す |
| 根を読めなければ止める | 種類の根 (scratchpad・`$TMPDIR`・DerivedData・Preferences) と、gone-source で選んだ置き場の一覧を読めなければ、0 件にせず止める (2)。根の中の 1 つの project の dir を読めないときは、その dir を「読めない」で残して続ける。session・tmpdir を選ばなければ、その根は見ない・検査点に入れない (r.session・r.tmpdir が空なので、検査点はその深さを通さない)。count は `/private/tmp` (他の dir の数) を読めなくても止める |
| 検査点 | `safefs.TrashMove` に渡す Guard が、根の配下の決まった深さ (session = 根/project/セッション、tmpdir・derived-data = 根の直下、prefs = 根の直下の選んだ形の通常のファイル、gone-source = 選んだ置き場の、元の場所を読み取れる名前の通常のファイル) 以外と今回の移し先の外を拒否する。ゴミ箱の経路の symlink は何も作る前に断る |

## 検出しないもの

- session: `/private/tmp/claude-<uid>/s/<12 桁>/scratchpad` の形の scratchpad (project の名前が `-` で始まらない dir は見ない。`count` の session には `s` として数えるが、
  候補にも残した理由にも出ない。2026-12-23 にこの機械で 38 個・168 KB)
- session: claude の子孫で、argv[0] を claude 以外に変えて起動した claude (claude の中の Bash から起動したもの・引数に claude の path を渡した
  tmux のサーバの下のものも)。claude が内蔵の検索を動かすプロセスと見分けられない
- tmpdir: 動いているプロセスと同じ名前の dir を残す判定で、ps から名前を取れないプロセス。
  - 見落とすもの: `#!` で始まるスクリプト (ps が返す名前はインタプリタのもの)・名前に改行を含むもの
  - ucomm の列から取れるときだけ拾うもの: argv[0] を書き換えて動くもの (comm の列に名前が出ない)・見えない字か制御文字か新しい絵文字を含むもの (ps が comm の列で書き換える)。
    名前が 16 バイトを超えて ucomm が切れるときと、名前の端が空白のとき (ps が埋めた空白と見分けられない) は見落とす
- 移す直前の確認から移動までの窓 (1 件ぶん)
- パスだけ覚えて、まだ何も開いておらず socket も置いていないプロセス (N 日の閾値で守る)
- Desktop から起動し、起動後に cwd が移り、子のプロセスも走っていない生きたセッション (session の既定を 7 日にしてある。移されてもゴミ箱から戻せる)
- 承認の結び付けは暗号的ではない (書き換えた plan の ID を計算し直せば通る。ただし今の候補との交わりしか移さないので、移すものは増やせない)
- 見落とした生きたセッションは、移した後も開いた fd でゴミ箱の中へ書き続ける
- sweep: 全体の lsof を取ってから消すまでに、そのフォルダを開いたプロセス (1 件ずつの lsof は取り直さない。開く理由があるのは作った
  ツールだけで、それは起動時刻で守る)。Swift のツールの拾い方 (`swiftToolCommand`) に無い名前で同じ形のフォルダを作るプロセス
  (swift-tools-support-core の `TemporaryDirectory` を使う tuist・xcodegen など。実在の確認はしていない。3 日と lsof だけが守る)。
  `.keep-directory` を確かめてから消すまでに、その名前を中身のあるファイルへ差し替えられたとき (macOS は名前でしか unlink できない。
  `.keep-directory` を書く書き手は ArgsResolver の作成時の 1 回だけ)。由来の印 (`com.apple.provenance`) は名前だけで許し、値は見ない
  (利用者が任意の値を書ける。そこに中身を置く書き手はいない)
- worktrees: 根の外にある登録の無い残骸 (`~/<repo>-wt-*`・`~/wt-*` など。登録のある worktree は repo から辿るので場所を問わず見える)。
  根から深さ 7 より下の repo・根の下の symlink の dir の先の repo (降りない)・名前が `*.git` でない bare repo (どれも、消す候補の worktree の中にあれば外側を残す)。
  cwd が worktree の外にあり、中のファイルを開いているだけのプロセス (`lsof -d cwd` だけを見る)。
  repo を根の外へ移した worktree (`.git` の指す登録が無く、移った repo も見つからないので残骸に出る。`git -C <移った repo> worktree repair <path>` で戻る)。
  worktree を根の外・深さ 8 より下・symlink の dir の先へ移したときの登録 (対が見つからないので `prunable` に出る。消すと repair で戻せない)。
  path に lsof が書き換える文字 (ASCII 以外・制御文字・`\`) を含む worktree の中のプロセス (照合できないので「判定できない」で残す)。
  HEAD の reflog にだけ残る commit (commit してから reset した等。worktree を消すと reflog ごと消える)。
  lsof を取ってから結果を読むまでに入ったプロセス
- まだ知らない起動の形の claude (拾い方に足す)。本体の「200 字 + -hash」は実装を読んだだけで、実物の長い名前では未確認

## 構成

公開は `Run` と、数えるだけの `Count` / `CountDir` (glogx の doctor の「一時領域」タブが使う。`CountDir` は指定した dir を数え、doctor が repo の `tmp/` に使う。消す部分は公開しない)。`cmd/tmpclean/main.go` は `Run` を呼ぶ 1 行。外部コマンドは `internal/runner` だけが起こす (depguard)。
テストは `deps` に fake の ps / pgrep / lsof と使い捨ての根を入れ、`safefs/sandbox` で根の外への操作を実行前に拒否する (TestMain で違反を見る)。

- `make -C src/tmpclean lint` / `test`
