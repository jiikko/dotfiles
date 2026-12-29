---
name: cleanup-tmp-dir
version: 2.7.0
description: 一時領域 (/private/tmp の Claude Code の作業場所・$TMPDIR・dotfiles の tmp/・ユーザーが名指しした repo の tmp/) と、Xcode の DerivedData・~/Library/Preferences の UUID 入りの plist (テストの残骸)・Apple container・使っていない git worktree・元のファイルが消えたキャッシュと編集の履歴 (nvim の luac・undo・swap、Python の pyc など) を数え、どれを対象にするかを聞いてから、消す候補を種類ごとに見せる。ユーザーが承認した plan の古くて使用中でないもの (DerivedData は持ち主の消えたもの、Preferences は選んだ名前の形のもの、キャッシュと履歴は元のファイルが消えたもの) だけを bin/tmpclean でゴミ箱へ移す (dotfiles の tmp/ は make clean-tmp、Apple container は container prune、worktree は bin/wt remove か git worktree remove で、それぞれ別の承認を取って消す)。ゴミ箱・開発のキャッシュ (Go・SwiftPM・npm など。bin/diskdoctor が数える)・使えない simulator・SPM の .build・Claude Code と codex のセッションの記録は数えて片付け方を見せるだけで、頼まれても消さない。「/tmp を掃除して」「一時ファイルを片付けて」「TMPDIR が溜まっていないか見て」「DerivedData を片付けて」「Preferences に溜まったテストの plist を片付けて」「container を掃除して」「使っていない worktree を片付けて」「nvim のキャッシュや undo が溜まっていないか見て」「開発のキャッシュが溜まっていないか見て」「ゴミ箱が大きい」「cleanup-tmp-dir」で発火。消す前に必ず承認を取る。
---

# cleanup-tmp-dir — 一時領域・DerivedData・Preferences の残骸・元のファイルが消えたキャッシュと履歴・Apple container・worktree の掃除

一時領域に件数が溜まると、起動時の削除が長引いて再起動が遅くなるとされる (`_claude/rules-rationale/global-claude-md.md` の「本文から移した実例」)。
判定と移動は **`bin/tmpclean` だけが行う** (本体と守りの一覧・検出しないものは `src/tmpclean/README.md`)。
`src/`・`bin/`・`_claude/` で始まるパスは `~/dotfiles` の中 (`bin/wt` だけは対象の repo の中)。

🚨 **一時領域を自分で `rm` / `mv` / `find -delete` しない**。生きているセッションの scratchpad を消すとそのセッションが壊れ、
見分けは tmpclean が層を重ねて行う。浅い場所を直接消す形は PreToolUse の hook (`_claude/hooks/deny-tmp-area-rm.sh`) が止める。

| 種類 | 場所 | 扱い |
|---|---|---|
| `session` | Claude Code の scratchpad (`/private/tmp/claude-<uid>/<project>/<session-id>/`) | tmpclean。日数を渡さなければ 7 日より古いもの |
| `tmpdir` | `$TMPDIR` の直下 | tmpclean。日数を渡さなければ 3 日より古いもの |
| `repo-tmp` | dotfiles の本体 checkout の `tmp/` | `make clean-tmp` (日数を渡さなければ 30 日)。dotfiles は名指しされてもこの行で扱う。それ以外で名指しされていない repo の `tmp/` は容量を見せるだけ |
| `named-repo-tmp` | ユーザーが名指しした repo の `tmp/` (「〜の tmp も見て」) | 直下のエントリを 1 つずつ役目が終わったかで分け、承認されたものをゴミ箱へ移す (下の「名指しされた repo の tmp/ の分け方」) |
| `derived-data` | Xcode の DerivedData (`~/Library/Developer/Xcode/DerivedData/<名前>-<hash>/`) | tmpclean。持ち主 (info.plist の WorkspacePath) が消えたものだけ。古さでは選ばない (判定は `src/tmpclean/README.md`) |
| `prefs` | `~/Library/Preferences` の直下の、名前に UUID を含む plist (`com.apple.` を除く) | tmpclean。名前の形 (UUID を `<UUID>` に置き換えた名前) ごとに数え、テストの残骸と確かめた形の 7 日より古いものだけ。空のものと中身のあるものは別の plan と承認 (手順 4・5、下の「Preferences の形の分け方」) |
| `gone-source` | `~/.cache`・`~/Library/Caches`・`~/.local/state` の下の、元のファイルのパスを名前に持つもの (nvim の luac・undo・swap、Python の pyc など) | tmpclean。元のファイルが消えた 7 日より古いものだけ。作り直せるキャッシュと、作り直せない履歴 (undo・swap・backup) は別の plan と承認 (下の「元のファイルが消えたものの分け方」) |
| `container` | Apple container (`container` CLI) の停止中の container と使われていない image | `container prune` / `container image prune`。**volume は消さない** (手順 5) |
| `worktree` | `~/src` と `~/dotfiles` の下の repo (言われればその dir) の使っていない git worktree。worktree 自体は根の外にもある | repo の道具で消す (`bin/wt remove` / `git worktree remove`)。数え方と分け方は下の「worktree の数え方と分け方」 |

🚨 **DerivedData を手で消さない・container の volume を一括で消さない**。DerivedData は持ち主の在るものを消すと次のビルドが全部やり直しになり、
見分けは tmpclean が持つ。container の volume は cache ではなくデータ (DB の中身など) のことがある (2026-11-03 にこの機械で
`monolink-mysql-data` を確認。`container volume prune` は container から参照されていない volume を全部消す)。

🚨 **Preferences の plist を手で消さない・`defaults delete` を打たない**。同じ dir に本物の設定が並び、名前に UUID を含む本物の設定もある
(アプリの profile の suite など)。形を選ぶのはユーザーで、移すのは tmpclean (検査点が選んだ形の外を移さない)。

🚨 **undo・swap・キャッシュの dir を手で消さない**。同じ dir に、今も在るファイルの履歴と、編集中のファイルの swap が並ぶ。一度も保存していない新しいファイルの中身は、
swap にしか無いことがある。元のファイルが消えたかの見分けは tmpclean が持つ。

🚨 **worktree のディレクトリを `rm -rf` で消さない・`--force` を付けない**。登録が残るうえ、未コミットの変更と、どの branch / remote にも無い
commit を確かめずに消す。消すのは repo の道具に任せ、判定は下の「worktree の数え方と分け方」で行う。

`$TMPDIR` の直下の空の `TemporaryDirectory.*` (Swift のツールチェーンが残す。issue 851) は、この skill を通さずに SessionStart hook
(`_claude/hooks/tmpdir-swift-sweep.sh`) が 1 日 1 回 `tmpclean sweep` で消す。手順 2 の数で `TemporaryDirectory.` が多いときは、
先に `~/.cache/dotfiles-tmpdir-sweep/sweep.log` で sweep が走っているか (`rc=` と `removed=`) と、`last.json` に `limit` があれば
それ (消すのを止めている一番古い Swift のツール) を見せる。

## 手順

1. **置き場を決める**: `skill-tmpdir cleanup-tmp-dir` が返す絶対パスを `<D>` とし、以降はリテラルで書く
2. **数える**: `tmpclean count > <D>/count-before.txt 2>&1` (読み取りのみ。手順 7 で前後を並べるので残す)。あわせて `du -sh <本体>/tmp`
   (`<本体>` は `<D>` の 3 つ上の dir)。dotfiles (`<本体>/scripts/clean_tmp.sh` が在る) なら `make -C <本体> clean-tmp DRY_RUN=1 > <D>/clean-tmp-before.txt 2>&1` も取る。
   それ以外の repo では `make clean-tmp` を打たず、容量を見せるだけにする (同名の target が `DRY_RUN` を解釈するとは限らない)。
   ユーザーが repo を名指ししていたら、その `tmp/` を下の「名指しされた repo の tmp/ の分け方」の 1〜3 で数えて分ける。
   DerivedData は `du -sh ~/Library/Developer/Xcode/DerivedData` (`tmpclean count` は数えない。dir が無ければ「無い」と書く)。
   Preferences は `tmpclean prefs-shapes -json > <D>/prefs-shapes-before.json 2> <D>/prefs-shapes-before.err` (読み取りのみ。stderr を JSON に混ぜない。形ごとの件数・7 日より古い件数・空 / 中身あり / 判定できない の件数。
   `tmpclean count` は数えない。手順 7 で前後を並べるので残す)。`total` が 0 なら「無い」と書く。
   Apple container は `command -v container` が在るときだけ、`container system status` が running なら `container system df`・`container ls -a`・
   `container image ls`・`container image ls -v` (容量)・`container volume ls` を `<D>/container-before.txt` に取る (どれも読み取りのみ)。running でなければ
   「container の service が止まっている」と書いて数えない (数えるために `container system start` を打たない)。
   worktree は下の「worktree の数え方と分け方」で数え、`<D>/worktrees-before.json` に残す。
   元のファイルが消えたキャッシュと履歴は、下の「元のファイルが消えたものの分け方」の 1 で数え、`<D>/gone-sources-before.json` に残す。
   tmpclean の種類の外に溜まるもの (開発のキャッシュ・ゴミ箱など) は、下の「数えて見せるだけの置き場」の 2 本のコマンドで `<D>/diskdoctor.json` と `<D>/others-before.txt` に測る
3. **何を対象にするかを聞く**: AskUserQuestion (`multiSelect: true`) で、手順 2 の数と容量を添えて対象を選ばせる。在る対象を次の順に 3 つずつの問いに分け、
   どの問いにも「この中からは対象にしない」を足して、1 回の呼び出しで一緒に聞く (選択肢は 1 問に 2〜4 つ、問いは 1 回の呼び出しで 4 つまで):
   - 一時領域 (scratchpad・`$TMPDIR`)
   - Xcode の DerivedData (持ち主の消えたもの)
   - Apple container (停止中の container・使われていない image)
   - 使っていない git worktree (件数と容量)
   - Preferences の UUID 入りの plist (件数と形の数)
   - 元のファイルが消えたキャッシュと履歴 (件数と大きさ)
   - dotfiles の `tmp/` (dotfiles のときだけ)
   - 名指しされた repo の `tmp/` (件数と容量。2 つ以上でも 1 つの選択肢にまとめ、説明に repo ごとの件数と容量を並べる)

   次のものは「無い」として選択肢に出さない: DerivedData の dir が無い・container が無いか service が止まっている・worktree が 0 件・Preferences の `total` が 0・
   元のファイルが消えたものの `old` が全部 0。
   ここで選ばれたものだけを以降で扱う。何も選ばれない・回答が無いなら、何も消さずに、数えた結果と「数えて見せるだけの置き場」の表を報告して終える。
   「数えて見せるだけの置き場」は選択肢に入れず、表で見せるだけにする
4. **候補を作る**: plan は作ってから 1 時間で使えなくなるので、時間のかかる分類 (Preferences の形・worktree) を先に済ませ、plan は手順 5 の質問の直前に作る。
   一時領域か DerivedData が選ばれていたら `tmpclean plan -kinds <種類> -out <D> > <D>/plan-out.txt 2>&1; echo rc=$?` (何も動かさない)。
   種類は一時領域なら `session,tmpdir`、DerivedData なら `derived-data` (両方なら `session,tmpdir,derived-data`)。どちらも選ばれていなければ plan は作らない。候補は 1 件 1 行で出るので
   ファイルに落とし、`id:` と `plan:` の行、`candidates.<種類>:` の件数、`kept (<理由>): <件数>` を読む。`lsof` の全体を取るので 30〜60 秒かかる。
   DerivedData の候補が少ない (0 件を含む) ときは、`-kinds derived-data -kept-detail -out <D>` で別の plan を作り `<D>/plan-kept-detail-out.txt` に取ると (ほかの種類と一緒だと、残した理由が種類をまたいで混ざる)、残した理由ごとの容量と大きい順のパス (`kept_detail` の行) が出る
   (持ち主が「在る」か「分からない」かも理由で分かれる)。残したものを全部歩くので、DerivedData が大きいと数分かかり (Bash の `timeout` を 10 分にして打つ)、その間も plan の 1 時間の期限は進む。
   質問の直前に、apply 用の plan を元の `-kinds` で作り直す。
   DerivedData の候補が 0 件なら、その分は「移す / 移さない」を聞かず (手順 5)、`kept_detail` の bytes の大きい理由と件数・上位のパスを、手順 5 のほかの質問か、
   質問が無ければ手順 7 の報告に書いて、tmpclean は移さないと添える。`DerivedData の entry の形でない` は `<名前>-<28 字の hash>` の形でない dir 全部に付く
   (Xcode のキャッシュの `CompilationCache.noindex`・`ModuleCache.noindex` のほか、人が置いた dir も入る)。持ち主が分からないものは、info.plist の有無で
   理由が分かれるので、`kept_detail (` で始まり `持ち主が分からない` を含む行をまとめて数える (`kept (` の行と足すと重なる)。
   `kept_detail` の bytes はファイルの大きさの合計で、空く容量ではない (ハードリンク・圧縮・sparse のファイルで `du` と違い、理由ごとに足すと du の合計を超える)。
   理由ごとの値は「ファイルの大きさの合計」と書いて容量と呼ばず、上位のパスは見せる前に `du -sh <path>` で測り、その値を出す (2026-12-19: du で 51 GB の DerivedData で候補 0 件、`kept_detail` の bytes では
   `CompilationCache.noindex` が約 40 GB、持ち主が分からない分が約 29 GB だった)。
   ユーザーが消したいと言っても Claude は消さない (冒頭の 🚨)。どの dir かと、消したときの代償 (Xcode のキャッシュなら作り直す間ビルドが遅くなる。人が置いた dir は中身による) を伝えてユーザーに渡す。
   rc≠0 なら止まった理由が出力の `止めた:` の行にある (rc=2 = 生きている claude を見分けられない等、rc=3 = 実行環境の失敗)。理由を伝えて先へ進まない。
   ただし `止めた:` が claude の cwd・project の行 (`session` を止める判定。`src/tmpclean/README.md` の「判定不能で止める」) なら、
   止まるのは `session` だけなので、`-kinds` から `session` を外して作り直してよい。手順 5 の質問に、`session` を外した理由 (止めた claude の pid と cwd) を書く。
   `止めた: session の種類は止める: 自分の scratchpad (<ID>) が根 (…) の下に 1 つだけ見つからない (<数> 個。見つかったパス: …)` も `session` だけを止める判定で、
   同じように `session` を外して作り直してよい (同じ session id の dir が 2 つの project の下に在る。デスクトップアプリのセッションで起きた。2026-11-27)。
   質問には、その行の見つかったパスを書く。
   `CLAUDE_CODE_SESSION_ID が空`・`祖先に claude が見つからない`・`scratchpad の根を使えない` も、`session` を選んだときだけの判定なので同じ扱いにし、質問には止まった理由を書く。
   `session` を外した plan は scratchpad の根を見ない。
   worktree が選ばれていたら、下の「worktree の数え方と分け方」の区分 (`class`) で、候補 (`candidate`)・別に聞くもの (`ask`)・実体の無い登録 (`prunable`)・残すもの (`keep` と `orphans`) に分ける。
   Preferences が選ばれていたら、下の「Preferences の形の分け方」で形を「根拠あり」「根拠なし」に分け、根拠ありの形を `-prefs-shape '<形>'` で全部並べて
   `tmpclean plan -kinds prefs -prefs-shape '<形>' … -out <D> > <D>/plan-prefs-out.txt 2>&1; echo rc=$?` を打つ (形の中の `<UUID>` は置き換えずそのまま渡す。shell が `<` `>` をリダイレクトと読むので引用符で囲む。空のものだけが候補になる)。
   その出力の `kept (中身がある・空かを判定できない)` が 0 件でなければ (`prefs-shapes` の `non_empty`・`unknown` は、移さない新しいものも数えるので使わない)、`-prefs-nonempty` を足した plan を別に作る (`<D>/plan-prefs-nonempty-out.txt`。空のものも含む)。
   根拠ありの形が 1 つも無ければ plan を作らない (手順 5 では、空のものも中身ありも 0 件として扱う)。
   prefs は他の種類と同じ plan に混ぜない (承認の単位を分けるため)。全体の `lsof` を取るので 30〜60 秒かかる。
   元のファイルが消えたものが選ばれていたら、下の「元のファイルが消えたものの分け方」の 2 で plan を作る (これも他の種類と混ぜない)
5. **見せて承認を取る**: AskUserQuestion で「この plan (ID と種類ごとの件数) を移してよいか」を聞く。選択肢は「移す」と「移さない」。
   AskUserQuestion は 1 回に 4 問までなので、下の別の質問と合わせて 4 問を超えるなら、後ろの問い (worktree・Preferences の中身ありの plan・元のファイルが消えた履歴・名指しされた repo の `tmp/`) を次の呼び出しに分ける。
   一時領域・DerivedData の plan を作っていない (手順 3 でどちらも選ばれていない) か、作った plan の候補が全部 0 件なら、この最初の質問は飛ばし、下の別の質問だけを聞く。
   承認された plan が 1 つも無ければ手順 6 の apply も飛ばす。
   「移す」の説明に **ID・種類ごとの件数・失うもの・移し先** を書く:
   - 失うもの: 終わったセッションの scratchpad (`--resume` で再開したときの作業ファイル)、`$TMPDIR` の古いテストの残骸とアプリの一時ファイル。
     `derived-data` を含むなら、消えた worktree・checkout のビルド成果物と索引 (持ち主が無いので、それを使うビルドはもう無い)。
     候補の dir 名と `du -sh` の合計を添える (DerivedData は 1 つ数 GB になる)
   - 移し先: `~/.Trash/tmpclean-<日時>-<ID>/` (Finder から戻せる。容量はゴミ箱を空にするまで減らない)
   - 所要: 件数 × 0.3 秒 (1 件ごとに `lsof` を取り直す)。🚨 数万件なら数時間かかる (12 万件で約 8 時間。2026-10-21 実測)。
     `$TMPDIR` と scratchpad だけなら、再起動 (起動時に macOS が消す) の方が早いと添える
   - 手順 3 で Preferences が選ばれていたら**別の質問**にする。形ごとの表 (形・件数・空・中身あり・判定できない・一番新しい日付・根拠の出典) と、その下に根拠なしの形の件数を、
     Preferences の最初の問いの質問文に出し、根拠なしの形には「候補にしていない。移すなら Other に形を書く」と添える。空のものの選択肢は「根拠ありの形の空の plist を移す (plan の ID・件数)」と「移さない」
     (Other に形が書かれたら、その形の根拠を確かめ直して手順 4 から plan を作り直し、承認を取り直す。production のコードがその形の名前を組み立てている・組み立てていたなら、
     本物の設定なので plan を作らず、その箇所を見せて断る。それ以外の根拠なしの形は、
     その形だけの plan (`-prefs-nonempty` を付けず、空のものだけ) を別に作って別の問いにし、「作った元が分からない。ほかのアプリの本物の設定かもしれない」と書く。中身のあるものは移さない)。
     空のものの plan が 0 件なら、空のものの問いは出さない (中身ありの plan があれば、その問いが最初の問いになり、表もそこに出す)。どちらも 0 件なら質問を出さず、同じ表と「移したい形があれば形を書いてほしい」を手順 7 の報告に書く。
     中身ありの plan を作ったなら、それを**さらに別の問い**にし、「空のものに加えて、中身のある plist (テストの値) も移す (plan の ID・件数)」と「移さない」から選ばせる (空のものが 0 件なら「空のものに加えて、」を外す)。
     この plan の件数は空のものを含む。空かを判定できないもの (`unknown`。壊れている・大きすぎる・読めない) も一緒に候補になるので、`prefs-shapes` の `unknown` が 0 件でなければ、その件数を「最大 N 件 (新しくて移さないものも含む)」と質問に書く。
     失うもの: テストが残した suite の値 (中身ありの plan だけ)。移し先は同じ `~/.Trash/tmpclean-<日時>-<ID>/prefs/`。
     所要: 1 件ずつの `lsof` を取らない (1 件ごとに移した記録を fsync する。1 万件での所要は未実測なので、数百件を超えるなら手順 6 のとおり背景で走らせる)
   - 手順 3 で元のファイルが消えたものが選ばれていたら**別の質問**にする。形は下の「元のファイルが消えたものの分け方」の 3
   - 手順 3 で dotfiles の `tmp/` (`repo-tmp`) が選ばれていたら**別の質問**にする。🚨 こちらはゴミ箱を経由せず**消す** (戻せない) と説明に書く。`<D>/clean-tmp-before.txt` の `消す:` の件数・大きいもの (`du -sh` で測る)・全件のパスの在り処と、
     `grep -rn 'tmp/' <本体>/issues <本体>/_claude` で issue や doc が指しているパスを見せる。
     どこからも指されていないレポートは、結論と却下の理由が issue かコードへ移っているかを中身で確かめ、移っていないもの・確かめていないものを質問に書く。plan の ID に結び付かないので、承認の直後に打つ
   - 手順 3 で名指しされた repo の `tmp/` が選ばれていたら**別の質問**にする (repo が複数でも 1 問にまとめ、質問文を repo ごとに分ける)。形は下の「名指しされた repo の tmp/ の分け方」の 4
   - 手順 3 で Apple container が選ばれていたら**別の質問**にする。🚨 こちらもゴミ箱を経由せず**消す** (戻せない)。`<D>/container-before.txt` から
     停止中の container の名前と、使われていない image の名前・容量を見せる。使われていない image は、`container ls -a` の IMAGE の列に出てこないもの (`image ls` の `NAME:TAG` と照らす)、
     タグの無い image は TAG が `<none>` のもの、容量は `image ls -v` の FULL SIZE。停止中の container が使う image も分けて並べ、「container も消すと、使われていない image に変わる」と書く。
     停止中の container が在るなら、`--all` の選択肢にも「停止中の container が使う image も消えることがある (使用中に数えるかは未確認)」と書く。
     問いは `multiSelect: true` にし、対象が 0 件の選択肢は出さない。全部 0 件なら質問を出さず、下の volume のことだけを手順 7 の報告に書く:
     「停止中の container を消す (`container prune`。volume に置いていない、container の中に書いたものも消える)」「タグの無い image を消す (`container image prune`)」
     「使われていない image を全部消す (`container image prune --all`。次に使うときに pull し直す。手元でビルドした image は build し直す)」「消さない」(いつも出す。ほかと一緒に選ばれたら、消さずに聞き直す)。
     image の 2 つが両方選ばれたら `--all` だけを打つ。動いている container は対象にならない。
     🚨 `container image ls` はシステムの image (container を起動する `vminit`。名前は `container system property ls` の `[vminit]`) を出さないが、
     `system df` の image の数には入り、`prune --all` はそれも消す (2026-11-05 に 1.5.0 で実測)。数が合わないときは、表に出ていない image として `vminit` を名指しする
     **volume は選択肢に出さない**。`container volume ls` の名前と `container system df` の容量を見せ、「データを持つことがあるのでこの skill では消さない。
     要らないと確かめたものは `container volume rm <名前>` で 1 つずつ消す」と書く
   - 手順 3 で worktree が選ばれていたら**別の質問**にする。🚨 こちらもゴミ箱を経由せず**消す**。`candidate`・`prunable`・`ask` が全部 0 件なら質問を出さず、手順 7 に
     残したものを書く。`complete` が false なら、`failures` の枝は数に入っていないか `keep` の「判定できない」になっていると質問文に書く。問いは `multiSelect: true` にし、消す選択肢を次の 2 つに分ける (0 件のほうは出さない。
     両方 0 件ならこの問いを出さず、下の `unique` の問いだけを聞く)。候補を 1 件ずつ選択肢に並べない (4 つまでなので)。一部だけ消したいときは Other に path を書いてもらう:
     - 「表の worktree を全部消す」: `candidate` と `unique` が 0 の `ask` を、repo・path・最後に触った日・容量の表にして質問文に出す
     - 「実体の無い登録を全部消す」: `prunable` の件数と path を質問文に並べ、「外付けの volume を外しているだけ・根の外へ移した worktree の登録も入りうる。消すと `git worktree repair` で戻せない」と書く
     - 「消さない」: いつも出す (選択肢は 2 つ以上要る)。ほかと一緒に選ばれたら、消さずに聞き直す (Other の path と「全部消す」が一緒に来たときも、どちらかを聞き直す)

     どちらも 20 件を超えるなら 20 件 (表は容量の大きい順) と残りの件数 (表は容量の合計も) を出し、全件は `<D>/worktrees-before.json` にあり、「全部消す」は出していない行にも及ぶと書く (出していない行の `.env` のような作り直せないものも、下のとおり名指しする)。
     無視されたファイル (`ignored`) だけを持つ `ask` (`unique` が 0) も表に入れ、
     `ignored` の件数と中身の列を足す (中身は下の「worktree の数え方と分け方」の `git status --ignored` の行。件数は dir を 1 件に数えるので、大きいものは `du -sh` で測る。`.env` のような作り直せないものは名指しする)。失うものは「ディレクトリと worktree の登録。`bin/wt` の repo では、その worktree の
     Xcode の DerivedData も。`ignored` のある行は無視されたファイルの中身も (`git worktree remove` は `--force` なしでも消す)。中身の commit は branch か remote に在る」と書く。残すものは理由ごとの件数を添える。
     どの branch / remote にも無い commit を持つもの (`unique` が 0 でない `ask`) は上の 2 つに含めず、**1 件ずつさらに別の問い**にし (4 件を超えるなら呼び出しを分ける)、`ignored` があればその件数・中身 (上の表と同じ見せ方) と「無視されたファイルの中身も消える」を、commit の数と subject、origin で同じ題目が別の commit で取り込まれているかを
     添えて、「`attic/<ディレクトリ名>` の branch に残して消す」と「残す」から選ばせる。branch を作らずに消す選択肢は出さない (branch は容量を取らず、
     `bin/wt remove` は参照の無くなる commit を持つ worktree を `--discard-commits` 無しでは消さない)

   **回答が無い・取れない・「移さない」「消さない」「残す」なら、その質問の分は何もしない**。種類を絞りたいと言われたら、`-kinds` を変えて手順 4 からやり直す (plan を手で書き換えない)
6. **移す**: 承認された plan だけを `tmpclean apply -plan <plan のパス> -approve <ID> -json > <D>/apply-<ID>.json 2> <D>/apply-<ID>.err; echo rc=$? > <D>/apply-<ID>.rc`。
   候補が数百件を超えるなら Bash ツールの `run_in_background` で走らせ、完了の通知の後に `.rc` と `.json` を読む (1 件ごとに `lsof` を取り直すので
   1 件 0.3 秒ほど。通知そのものは rc を保証しない)。plan は作ってから 1 時間で使えなくなる: rc=2 で「plan が古い」と出たら手順 4 から作り直し、
   新しい ID で承認を取り直す (古い ID の承認を流用しない)。
   Preferences の plan は、承認されたもの (空の plan・中身ありの plan) ごとに上と同じ apply のコマンドで打つ (中身ありの plan は空のものも含むので、両方が承認されたら中身ありの plan だけを打つ。空の plan が「移さない」なら、中身ありの plan も打たない)。
   元のファイルが消えたものの plan も、承認されたものだけを同じ apply のコマンドで打つ。
   `repo-tmp` は別の質問で承認されたときだけ、打つ直前に `make -C <本体> clean-tmp DRY_RUN=1` を `<D>/clean-tmp-recheck.txt` に取り直し、`消す:` の行が `clean-tmp-before.txt` から増えていないかを diff で確かめ、
   `make -C <本体> clean-tmp DAYS=30` を打つ (増えていたら、増えた分を見せて承認を取り直す)。
   名指しされた repo の `tmp/` は、下の「名指しされた repo の tmp/ の分け方」の 5 で移す。
   Apple container は別の質問で承認された操作だけを、`container prune`、image の順に、1 つ打つたびに直前に `container ls -a` と `container image ls` を取り直して、見せた一覧から
   消える対象が増えていないかを確かめてから打つ (増えていたら、増えた分を見せて承認を取り直す)。出力は `<D>/container-prune.txt` に取り、rc を見る。
   worktree は消す直前に `tmpclean worktrees -json > <D>/worktrees-before-remove.json` を取り直し、承認されたもののうち区分が承認したときと
   同じもの (`candidate`・承認された `ask`・`prunable`) だけを 1 件ずつ消す (区分が変わった・`complete` が false になった枝のものは消さずに報告する)。
   区分が同じでも、失うものの量 (`dirty`・`ignored`・`hidden`・`unique`・`bytes`) が承認したときと違っていたら (減っていても。無視された dir の中身を入れ替えると `ignored` は同じまま `bytes` だけが変わる) 消さずに、違いを見せて承認を取り直す。
   「branch に残して消す」が承認されたものは、消す前に `git --git-dir=<git_dir> branch attic/<ディレクトリ名> <HEAD の SHA>` を作る
   (HEAD の SHA は `git -C <path> rev-parse HEAD`。実体の無い登録は `git --git-dir=<registration> rev-parse HEAD` (`registration` は JSON の値)。
   同じ名前の branch が既に在って作れなければ、消さずに報告する)。作った後に `tmpclean worktrees -json > <D>/worktrees-after-attic.json` を取り直し、
   その行の `unique` が 0 になり、ほかの量 (`dirty`・`ignored`・`hidden`・`bytes`) が承認したときと同じものだけを消す (区分は見ない。
   `unique` は HEAD のほか `refs/worktree/*` からも数える。HEAD の branch だけでは残らない commit があれば 0 にならないので、消さずに残った件数を報告する)。
   消すときは `--force` と `--discard-commits` を付けない。
   実体の無い登録 (`registration` が在る行) は、`wt_tool` が在っても次の文の git で消す。それ以外で `wt_tool` が在るものは `<wt_tool> -C <repo> remove <path>` (repo 固有の後片付けの `.wt-teardown` と DerivedData の削除もする)、それ以外は
   `git --git-dir=<git_dir> worktree remove <path>` (`repo`・`git_dir`・`path` は JSON の値。submodule の worktree も `git_dir` で名指しできる)。
   実体の無い登録も `git --git-dir=<git_dir> worktree remove <path>` で 1 件ずつ消す (`path` はその行の値で、dir が無くても登録の path。`worktree prune` は承認していない登録まで、その git dir の実体の無いものを全部消す。外付けの volume が外れているだけの登録も含む)。rc≠0 (submodule の中身がある・途中の rebase・書き込めない dir 等) なら理由を報告する (`git worktree remove` は作業木の削除が途中で失敗しても登録を消すことがあり、残った dir は次の走査で `orphans` に出る。消していないとは書かない)。出力は `<D>/worktree-remove-<名前>.log`
7. **報告する**: (plan を移したときは) apply の終了コードで読む。0 = 走り切った / 1 = 移せなかったものがある (JSON の `failed`) / 2 = 前提の検査で止めた (何も移していない) /
   3 = 実行環境の失敗 / 4 = 途中で止めた (一部は移した。止まった理由は JSON の `stopped`)。3 と 4 は何を移したかを `moved-<ID>.jsonl` で確かめる。
   plan を読む段で止まったとき (古い plan・ID の不一致) は `.json` が空で、理由は `apply-<ID>.err` の `止めた:` の行にある。
   移した件数 (`moved`)・残した理由ごとの件数 (`kept`)・移し先を出し、`tmpclean count` を取り直して `count-before.txt` と前後を並べる。
   何をどこへ移したかは `<D>/moved-<ID>.jsonl`。手で消すのが続くようなら、溜めている元 (テストの後始末の漏れ) を 1 行で添える。
   DerivedData を移したなら、容量はゴミ箱を空にするまで減らないと添える。DerivedData の候補が 0 件で、手順 4 の残した大きいものを手順 5 の質問に書けなかったなら、ここに書く。
   Preferences を選んだのに質問を出さなかったなら、手順 5 の形の表をここに書く。
   Preferences を移したなら、`tmpclean prefs-shapes -json > <D>/prefs-shapes-after.json 2> <D>/prefs-shapes-after.err` を取り直して `prefs-shapes-before.json` と形ごとに前後を並べ、次の 2 つを添える:
   その suite を開いたままの process が居れば、メモリに残った値を書いて plist を元の場所に作り直すことがある (UserDefaults は先にメモリを書き、ディスクへは後で書く)。
   戻すときは `moved-<ID>.jsonl` で元の場所を見て、同じ名前が作り直されていたら上書きせずに比べる (tmpclean は Finder の「戻す」の情報を付けない)。
   溜めている元 (テストの helper) が分かっていれば、その repo と helper を 1 行で添える。
   元のファイルが消えたものを選んだなら、下の「元のファイルが消えたものの分け方」の 4 のとおり、前後と、溜めている元を書く。
   Apple container を消したなら `container system df` を取り直して前後を並べる。
   worktree を消したなら、`tmpclean worktrees -json > <D>/worktrees-after.json` を取り直して消した path が無いことと、作った `attic/` の branch を確かめ、消した件数と
   容量の合計、残した branch を出す (`attic/` の branch は push していない。要らなくなったら消すと添える)。消したかによらず、worktree を選んだら残したもの (`keep` の理由ごとの件数と `orphans` の path・容量) を出す。
   最後に「数えて見せるだけの置き場」を表にする。tmpclean で移したなら、ゴミ箱の全体と tmpclean の分を測り直して前後を並べる。
   diskdoctor の DerivedData の行は手順 2 の値のままなので、移す前の値だと添える。
   測るのは `bash -c 'du -sh ~/.Trash; du -shc ~/.Trash/tmpclean-* | tail -1' > <D>/others-after.txt 2> <D>/others-after.err`。
   ゴミ箱へ移しても、容量はゴミ箱を空にするまで減らない

## Preferences の形の分け方

形がテストの残骸かは、その形を作るソースを読んで決める (tmpclean は決めない)。`<D>/prefs-shapes-before.json` の形ごとに、
`<UUID>` の前の部分 (接頭辞) で `~/src` と `~/dotfiles` を探す (`rg -n --fixed-strings '<接頭辞>'`。`.git` と `tmp/` の下は除く)。

- **根拠あり**: テストのコード (`*Tests*`・`*_test.go`・`test/`・`tests/` の下) に、その形の完全な名前を UUID と連結して suite・domain を作る箇所がある
  (`"test.favorites.\(UUID().uuidString)"`・`"SyncLogStoreTests-" + UUID().uuidString` の形)。今のコードに無くても、repo の issue か git の履歴
  (下の `git log -S`) に、その形を作っていたテストの helper の記録があれば根拠にしてよい。どちらも出典 (repo・パス・行か issue 番号) を表に書く。
  今のコードで 0 件の形は多い (テストが共通の helper に寄せ直されると、型名の接頭辞が消える。2026-12-19 は根拠ありの 18 形のうち 14 形が履歴でだけ見つかった)。
  今のコードに名前を組み立てる箇所が無い形 (出てくるのが文書・helper の記録でない issue・コメント・assert だけのものを含む) は、根拠なしと決める前に履歴を引く。履歴を引く repo は、`rg` がヒットした repo と、接頭辞の型名・bundle id が
  属する repo。決まらなければ根の下の全 repo (`bash -c 'find <根> -maxdepth 8 -name .git -prune'`。深さは `tmpclean worktrees` の列挙と同じ。`.git` がファイルの submodule の checkout も拾う) で引く (submodule の履歴は親からは引けないので、その checkout で打つ)。
  repo ごとに `git -C <repo> log -S'<接頭辞>' --reverse --format='%h %ad %s' --date=short origin/HEAD` (無ければ `origin/master` か `origin/main`。手元の HEAD と
  submodule の pin は古いことがある) で接頭辞が増減した commit を古い順に出し、`git show <commit>` の `+` の行を全部見る。テストのパスで UUID と連結する箇所があれば
  根拠ありの候補、production のパスでその名前を組み立てていた commit があれば根拠なし (下の根拠なしの定義を履歴にも当てる)。履歴で見つけた形の出典には repo・commit の SHA・パスを書く
- **根拠なし**: 接頭辞が出てくるだけのもの (掃除の対象から断る assert・コメント・文書)・production のコードが同じ接頭辞の名前を組み立てているもの (履歴を引いて、組み立てていた commit を見つけたものを含む。どの repo の production でも同じ)
  (アプリの profile の suite など。テストも同じ接頭辞を使っていても根拠なしにする)・どこにも出てこないもの
- helper が名前を組み立てる形 (`<接頭辞>.<テストの関数名>.<UUID>` など。完全な名前はどこにも書かれていない) は、次の 2 つが揃えば根拠ありにしてよい:
  helper の生成規則がコードか issue に記録されている / その接頭辞を production のコードが 1 か所も使っていない (テスト以外を `rg --fixed-strings` で引いて 0 件)。
  表の出典に両方を書く。接頭辞が一致するだけ (生成規則の記録が無い) の形は根拠なしのまま。履歴を引いて production が組み立てていた commit を見つけたら、上の根拠なしの定義を優先する
- 形が数十を超えるなら、形ごとの検索を 1 本のスクリプトにまとめ、形・区分・出典を `<D>/prefs-evidence.tsv` に残す (質問の表と、後から区分を確かめ直すときの出典になる)
- 1 つの形を両方の repo が作っていてもよい (根拠はどちらか 1 つで足りる。ただし、どれかの repo の production が組み立てている・組み立てていたなら根拠なし)。根拠なしの形は候補にしない (ユーザーが Other で指定したときの扱いは手順 5)

## 元のファイルが消えたものの分け方

nvim や Python は開いた・読んだファイル 1 つにつき 1 つずつ、キャッシュや履歴を別の場所に書く。その名前には元のファイルのパスが入っている。
元のファイルが消えても片付けないので、消した worktree やテストの一時ファイルの分が残る。どの名前を読めるか・「消えた」と言い切る条件・検出しないものの正本は `src/tmpclean/README.md` の「gone-source」で、ここに写さない。

1. **数える**: `tmpclean gone-sources -json > <D>/gone-sources-before.json 2> <D>/gone-sources-before.err; echo rc=$?` (読み取りのみ。77 万ファイルで 6 秒。2026-12-28 実測)。`places` の行が置き場で、
   `history` が false ならキャッシュ (道具が作り直す)、true なら履歴 (undo・swap・backup。作り直せない)。
   `old` が移せる件数 (元のファイルが消えていて 7 日より古い)、`gone` との差が 7 日以内のもの、`unknown` は元のファイルが在るか分からないもの (外付けの volume が外れているなど。移さない)。
   `origins` は `old` の元の場所の内訳 (今も在る一番近い dir ごと)。`bytes` は `old` のファイルの大きさの合計で、空く容量ではない。
   `unreadable` は読めなかった場所の一覧で、中は数に入っていない。`~/Library/Caches` の `com.apple.…`・`CloudKit`・`FamilyCircle`・`familycircled` は macOS が保護していて、いつも入る。ほかのものがあれば、そのパスを報告に添える。
   頼まれた道具の置き場が `places` に無ければ、「溜まっていない」と報告する前に `ls -ld` で symlink かを見る (symlink の先は数えず、`unreadable` にも出ない)。
   rc=2 なら `.err` の `止めた:` の理由を伝え、この対象は扱わない
2. **plan を作る**: キャッシュと履歴を別の plan にする (承認の単位を分けるため)。`old` が 0 でない置き場を `-gone-dir '<place>'` で全部並べる
   (「nvim の分だけ」のように道具や場所を名指しされていれば、その置き場だけ)。全体の `lsof` を取るので、1 本 30〜60 秒かかる
   - キャッシュ (`history` が false の置き場): `tmpclean plan -kinds gone-source -gone-dir '<place>' … -out <D> > <D>/plan-gone-cache-out.txt 2>&1; echo rc=$?`
   - 履歴 (`history` が true の置き場): 同じ形に `-gone-history` を足し、`<D>/plan-gone-history-out.txt` に取る

   片方の置き場が 1 つも無ければ、その plan は作らない。候補が 0 件の plan の問いは出さない
3. **質問する**: キャッシュと履歴を**別の問い**にし、どちらも「移す (plan の ID・件数)」と「移さない」から選ばせる。質問文に、置き場ごとの `old`・`bytes` と、`origins` の上位 3 つを書く。
   plan の件数が `old` の合計より少なければ、その差 (編集中の swap など) は残すもの。理由ごとの件数は plan の出力の `kept` の行にある
   - キャッシュの失うもの: 元のファイルが無いので、もう読まれない。同じパスにファイルを作り直せば、道具がキャッシュも作り直す
   - 履歴の失うもの (3 つとも質問に書く):
     - undo は同じパスにファイルを戻したときに、前の編集まで戻る手段
     - swap はエディタが落ちたときに編集を取り戻す手段。**一度も保存していない新しいファイルの中身は、swap にしか無いことがある**
     - git のブランチを切り替えたために今だけ無いファイルの分も入る。ブランチを戻しても、移した undo は使えない (ゴミ箱から戻せば使える)
   - 移し先: `~/.Trash/tmpclean-<日時>-<ID>/gone-source/<cache か Caches か state>/<元の並び>`。戻すときは `<D>/moved-<ID>.jsonl` の元の場所へ戻す
   - 所要: 1,500 個で 40 秒 (1 件ずつの `lsof` を取らないので、ほとんどが始めの全体の `lsof`。2026-12-28 実測)
4. **移した後**: `tmpclean gone-sources -json > <D>/gone-sources-after.json 2> <D>/gone-sources-after.err` を取り直し、置き場ごとに前後を並べる。
   溜めている元を `origins` から 1 行で添える (元の場所が一時領域や消した worktree に偏っていれば、本物の `~/.cache`・`~/.local/state` に書いているテストや道具がある。直すのは別の作業)

## 名指しされた repo の tmp/ の分け方

直下のエントリを**全部**分け、残すものも理由を付けて見せる。大きいものだけを選んで聞くと、ユーザーには残りが「消せなかった」ように見える。
日数だけでも決めない。数日前のものでも役目が終わっていることがあり、古くても未完の作業や道具が指していることがある。

1. repo の checkout を探す (`~/src/<repo>` のほか、umbrella の submodule)。同じ repo の checkout が複数あれば、`tmp/` の在るものを全部対象にし、見た checkout のパスを質問と報告に書く。
   dotfiles が名指しされたら、この節ではなく `repo-tmp` (`make clean-tmp`) で扱う。
   `git -C <repo> ls-files tmp` が 0 件で、`tmp/` が symlink でないことを確かめる (commit されたものは対象外)
2. 直下のエントリごとに、容量・中のファイルの一番新しい更新日時・`tmp/<名前>` を指すファイル (その repo の `issues/`・`docs/`・`bin/`・`scripts/`・`.claude/` と
   `~/dotfiles/_claude`) を 1 本のスクリプトで `<D>/repo-tmp-<repo>.tsv` に取る
3. 分ける。次のどれかに当たるものは**残す**:
   - 使用中 (`lsof` に出る) か、中が 2 日以内に更新された
   - 道具・文書が、今も中のファイルを使う (`tmp/bin` に入れた実行ファイルなど)。終わった issue の記録に名前があるだけなら、残す理由にしない。
     skill の出力の dir (`.skill-tmpdir` の印のある `tmp/<skill 名>/`) と、道具が次の実行で作り直す出力先は、名前だけで残さない。中の `<session-id>/` や出力を 1 つずつ、この一覧のほかの条件で分ける
     (残す中身があれば親の dir は残し、終わった中身だけを移す。全部が終わっていれば dir ごと移してよい。`skill-tmpdir` が次の回に作り直す)
   - 関わる issue / PR が open。名前の番号を `issues/` と、`(cd <repo> && gh pr list --state all --limit 1000 --json number,state,title)` で引く (cwd の repo の PR が出るので、対象の repo へ移って打つ)。
     `issues/` の番号と PR の番号は別の列なので、名前 (`issue-…`・`pr…`) と中の文書でどちらかを決める。番号の無いものも中のログと文書から探す
   - レビュー・調査の結論が issue・PR・コードに移ったと確かめられない。中の `.md` を読み、指摘の語で `issues/` を探す。patch は、足した行が origin の本流の branch に在るかを見る
   - 中に `.git` がある (clone・worktree)
   - 中に何かがマウントされている (`mount` の出力に、そのエントリの実体の path か、その下の path が出る。移すとマウントごと動き、ゴミ箱を空にできなくなる)
   - ほかのセッションが 2 日以内に使った。`~/.claude/projects` の会話を、名前を並べた 1 つのパターンで 1 回だけ走査し (名前ごとに走査すると数分かかる)、
     道具の入力 (`tool_use`) に出た時刻で見る。道具の出力に名前が出ただけのものは数えない

   どれにも当たらないものを**役目が終わった**とする。ビルドのキャッシュ (`gocache` など) と検証用に作った動画・アプリは、使用中でなければ、残すエントリの中のものでもそれだけを候補にしてよい
4. 承認の質問には、移すものの件数・合計・大きい順の名前と、残すものの理由ごとの件数・名前を書き、全件の一覧 (`<D>/repo-tmp-<repo>.tsv`) のパスを添える。
   「古いもの・役目が終わったものを消して」のように、ユーザーが基準を示して消すよう指示していたら、手順 3 でこの対象を聞かず、役目が終わったものは承認済みとして移す。
   日数を言われていない「古い」だけでは、手順 3 の残す条件を外さない。判断の付かないものは残して報告する
5. 移す直前に、使用中・新しい更新・`.git`・マウントを取り直す (当たったら残す)。`~/.Trash/<repo>-tmp-<日時>/` を checkout ごとに新しく作って `mv -n` で移し、元のパスが無くなったことを
   確かめてから (残っていたら移していないと報告する)、元のパスと移した先を `<D>/moved-<repo>.tsv` に残す。ゴミ箱を経由せずに消すのは、作り直せるキャッシュを、質問に「ゴミ箱を経由せずに消す」と書いて承認されたときだけ
6. 手順 7 の報告に、移した件数と容量・`tmp/` の前後の容量・残したものと理由を書く。結論が移ったかを中身まで確かめずに移したものがあれば、そう書く

## worktree の数え方と分け方

数えるのも分けるのも `tmpclean worktrees` が行う (読み取りのみ。何も消さない)。列挙のしかた・測るもの・区分の決め方の正本は `src/tmpclean/README.md` の
「worktrees」と `worktrees.go` の `classify` で、ここに写さない。

```sh
tmpclean worktrees -json > <D>/worktrees-before.json 2> <D>/worktrees-before.err; echo rc=$?
```

- 根は `~/src` と `~/dotfiles` (言われた dir があれば `-root <絶対パス>` を繰り返す)。根の下の repo と submodule に登録された worktree は、
  根の外にあっても数える (`bin/wt` が `<main の親>/<repo 名>-wt-…` に作るものも)
- **rc と `complete` を先に読む**。rc=1 / `complete` が false なら `failures` (path・失敗したコマンド・エラー) に、列挙か判定に失敗した枝がある。
  その枝の worktree は数に入っていないか、`keep` の「判定できない」になっている。0 件と書く前に `failures` が空かを見る。質問と報告には `repos`・`submodules` の数と
  `failures` の件数を添える。rc=2 は根を 1 つも読めなかった (何も数えていない)。無い根は `skipped_roots` に出て、失敗には数えない
- **`class` で分ける**:
  - `candidate` (候補): 変更・assume-unchanged / skip-worktree のファイル・無視されたファイル・参照の無くなる commit・途中の操作・初期化した submodule・lock・中で動くプロセスが無く、最後に触ってから `days` 日以上
  - `ask` (別に聞く): ほかは候補の条件を満たし、参照の無くなる commit (`unique`) か無視されたファイル (`ignored`) を持つ。`git worktree remove` は
    無視されたファイルを `--force` なしでも消すので、`ignored` だけのものも消す前に聞く (中身を見せる: `git -C <path> status --ignored=matching --untracked-files=normal --short`)。
    `unique` (HEAD と `refs/worktree/*` から辿れて、どの branch / remote にも無い commit) が 0 でないものは `target` (取り込む先)・`in_target` (HEAD がその祖先)・`cherry_plus` (`git cherry` で同じ patch が無い commit の数) を見せる (`target` が在るのに `in_target`・`cherry_plus` のキーが無ければ false・0)。
    衝突を解いて取り込み直した commit は `+` に数えられるので、issue 番号で `git -C <path> log <target> --grep=<番号>` も引いて添える。`target` が空なら origin が無い。
    実体の無い登録でも、登録だけが持つ commit (登録の HEAD・`refs/worktree/*` から辿れるもの) があれば `ask` に入る (`reason` が「実体の無い登録。…」。登録を消すと commit は参照を失う。外付けの volume が外れているだけかもしれない)。
    この行の `target`・`in_target`・`cherry_plus` は測らないので出ない (origin が無いとは読まない)。`path` の dir も無いので、取り込み済みかは `git --git-dir=<registration> log origin/HEAD --grep=<番号>` で引く
  - `prunable` (実体の無い登録): 登録の path に dir が無く、登録だけが持つ commit も無く、根の中に対になる worktree (移された先・名前が同じ登録を指す `.git`) も無い。消えるのは登録 (HEAD・index・reflog) だけ。
    外付けの volume が外れた・worktree を根の外へ移したときの登録もここに出る (消すと `git worktree repair` で戻せなくなる)。そのため手順 5 では、worktree の実体があるものと選択肢を分ける
  - `keep` (残す): `reason` に理由がある (変更・assume-unchanged / skip-worktree のファイル (`hidden`。中身を変えても status に出ない)・途中の操作・初期化した submodule (`has_submodules`。中の変更を数えておらず、`git worktree remove` も消さない)・中身のある未初期化の submodule の dir (`submodule_dirs`。中のファイルは status に出ず、`git worktree remove` は消す)・lock・プロセス・`days` 日未満・判定できない)。`git worktree repair` で戻る形も `keep` に入る: dir か repo ごと mv した worktree (移った先の行と元の登録の行の両方)・登録の `gitdir` のファイルが壊れた worktree・dir は在って `.git` だけが無い登録。`reason` に repair の打ち方が出る。消さずに repair を勧める。生きた worktree を写した dir (`コピー`) も `keep`。中に別の worktree・repo・残骸を持つ worktree と、path そのものが symlink の worktree も `keep` (`git worktree remove` は中ごと・link の先の中身ごと消す)
- **`orphans`** (登録の無い残骸): `.git` のファイルが指す登録が無く (名前が同じ実体の無い登録もどこにも無い)、または持ち主の repo が git dir でない worktree の実体。git の道具では消せない。「残す」に入れて path と容量 (`bytes`) を
  報告する (消すかはユーザーが決める。repo を根の外へ移した worktree もここに出るので、`git -C <移った repo> worktree repair <path>` で戻らないかを先に聞く)。根の外の残骸と、根から深さ 8 より下・symlink の dir の先は見つからない (`src/tmpclean/README.md` の「検出しないもの」)
- 消すときに使う値: `repo` (根の下で見つけた repo。submodule ならその superproject)・`git_dir` (登録を持つ git dir)・`wt_tool` (repo の直下の `bin/wt`。在れば
  これで消す)・`registration` (実体の無い登録の dir。attic の HEAD を引く)。`dirty` は変更のファイルの数。`last_touched` は `<git-dir>/index` の mtime、`bytes` は容量、`procs` は中で動くプロセス (`<pid> <command>`。見えるのは自分のユーザーのものだけ)
- Claude のアプリが作った worktree (`<repo>/.claude/worktrees/<名前>`。branch は `claude/<名前>`) も同じ判定で扱う。消しても branch は残り、
  セッションを再開するとアプリが取り出し直す。30 日以上使っていないセッションのものは、アプリの「Clean up inactive sessions」でも消せる

## 数えて見せるだけの置き場

tmpclean の種類の外に溜まるもの。手順 2 で測り、表にして片付け方を添える (手順 3 で終える回はそこで、それ以外は手順 7 で)。
**Claude は消さない** (手順 3 の選択肢にも出さず、頼まれても片付け方を見せてユーザーに任せる。mac-healthcheck の手順 7 と同じ扱い)。
表は 2 つに分ける: diskdoctor の表 (大きさが 0 でない行だけ) と、下の 5 つの置き場の表。
キャッシュは消しても次に使うときに作り直すだけだが、作り直す間はビルドが遅い。ゴミ箱は空にすると戻せない。

**開発のキャッシュは `diskdoctor` が数える** (読み取りのみ)。Go・SwiftPM・npm・Playwright・Homebrew・simulator の runtime・今の go 以外の Go の module cache (入っていないバージョンの世代と、ほかの go が使う世代) などを持つ。
置き場・リスク・片付け方の正本は `src/doctor/disk/catalog.go` で、ここに写さない:

```sh
diskdoctor -json > <D>/diskdoctor.json 2> <D>/diskdoctor.err; echo rc=$?
```

rc 1 は候補あり。rc 2 でも結果は出るので表は作り、診断しきれなかった理由を表の下に書く。理由は次の 5 つのどれかで、決め方は `src/doctor/cmd/diskdoctor/exit.go` の `diskExitCode`:

- `partial`
- `status` が `failed` の entry
- `failures` のある entry
- `entry.Unverified` があって `items` が 0 件の entry。これは検出の条件が未実測で、0 件でも「無い」と言えない。
- `diskdoctor.err` の `diskdoctor: <entry の ID>: <理由>` の行 (名前に制御文字を含む対象など。JSON の `failures` には現れない)

`status` が `blocked` の entry は rc に関わらない。`reason` を添えて「今は対象外」と書く。rc 3 は JSON が出ていないので、`diskdoctor.err` を見せて表を作らない。
`results` のうち `size` が 0 でない entry を大きい順に並べ、各 entry の `Label`・大きさ・`Risk`・`Recover`・`DeleteVia` を見せる。
片付け方は、glogx の doctor 画面 (`D`) で行を選んで消す (確認を挟み、消した記録を残す。`src/glogx/README.md` の doctor)。
`DeleteVia` が `propose` の行は、画面でもコマンドを表示するだけで消せない。
`DeleteVia` が `cli:<コマンド>` の行は、そのコマンドを見せてもよい。「go のキャッシュ」のように 1 語で複数の行に当たるときは、どの行かを並べて見せる。
DerivedData の行は手順 4 の tmpclean の判定と重なるので、大きさを並べるだけにする (手で消さない。消すなら手順 3 で DerivedData を選ぶ)。

**diskdoctor が持たない置き場はこちらで測る** (catalog.go の「意図的に載せていないもの」のゴミ箱と `~/src` のビルド成果物、カタログの外の 3 つ):

```sh
bash -c '
cd ~ || exit 2
size() { if [ -e "$1" ]; then printf "%s\t%s\n" "$(du -sh "$1" | cut -f1)" "$1"; else printf "無い\t%s\n" "$1"; fi; }
for p in .Trash .claude/projects .codex/sessions Library/Developer/CoreSimulator/Devices; do size "$p"; done
set -- .Trash/tmpclean-*; if [ -e "$1" ]; then printf "%s\tうち tmpclean が移した分 (%d 個)\n" "$(du -shc "$@" | tail -1 | cut -f1)" "$#"; else printf "無い\tうち tmpclean が移した分\n"; fi
if command -v xcrun >/dev/null; then
  runtimeout 30 xcrun simctl list devices unavailable > <D>/simctl-unavailable.txt; rc=$?
  case $rc in
    0) printf "%s 台\t使えない simulator の device (一覧を読むだけ)\n" "$(grep -cE "\([0-9A-F-]{36}\)" <D>/simctl-unavailable.txt)" ;;
    124) printf "測れない\t使えない simulator の device (simctl が 30 秒で返らない)\n" ;;
    *) printf "測れない\t使えない simulator の device (simctl を呼べない rc=%s)\n" "$rc" ;;
  esac
else printf "測れない\t使えない simulator の device (xcrun が無い)\n"; fi
if [ -d src ]; then find src -maxdepth 10 \( -name node_modules -o -name .git \) -prune -o -name .build -type d -prune -exec du -sk {} + | sort -rn | awk "{s+=\$1} NR<=5{printf \"%d MB\t%s\n\",\$1/1024,\$2} END{printf \"%d MB\t~/src の下の .build の合計 (%d 個)\n\",s/1024,NR}"; else printf "無い\t~/src\n"; fi
' > <D>/others-before.txt 2> <D>/others-before.err
```

- 1 分ほどかかる (simctl が返らないと 30 秒延びる)。Bash の `timeout` を 5 分にして打つ。下の表に「大きさ」の列を足し、`others-before.txt` の行から埋める。
  simulator の行の「大きさ」には、`Devices` 全体の大きさと使えない台数の 2 つを並べる
- `others-before.err` に `Permission denied` があれば、その置き場は読めた分だけを数えていて小さく出る (端末にフルディスクアクセスが無いとゴミ箱が読めない)。表にそう書く。
  測っている間に消えた worktree の `No such file or directory` は無視してよい
- 使えない simulator の行が「測れない」なら、台数の代わりに「測れない」と括弧の中の理由を表に書く (0 台と書かない)。`rc=` のときの原因は `others-before.err` にある。
  30 秒は diskdoctor の上限 (`src/doctor/disk/run.go` の `cmdTimeout`) に合わせた値で、共有はしていない。
  そのときは片付け方の `xcrun simctl delete unavailable` も同じ理由で失敗するので、「simctl が動くようになってから」と添える。
  diskdoctor の simulator の entry が `failed` (`reason` が `context deadline exceeded` など) でも、この行は集計の結果のまま書く
- ゴミ箱は全体と tmpclean の分を分けて表に出す

| 置き場 | 自分で減るか | 片付け方 (ユーザーが打つ) | 消すと失うもの |
|---|---|---|---|
| ゴミ箱 (`~/.Trash`) | 減らない。tmpclean と diskdoctor の `trash` の移し先なので、この skill を回すたびに増える | Finder で空にする。tmpclean の分だけなら、ゴミ箱で `tmpclean-*` を選んで「すぐに削除」 | 中身。戻せない |
| SPM の `.build` (`~/src` の下) | worktree の中のものは worktree を消すと一緒に消える | その package で `swift package clean` (ビルドの成果物を消す。依存の checkout まで消すなら `swift package reset`) | 次のビルドがやり直し。本体の checkout のものは今のビルドが使っている |
| 使えない simulator の device (`~/Library/Developer/CoreSimulator/Devices`。大きさは使えるものを含む全体で、測るのは使えない台数) | 減らない。今の Xcode が対応しない device が残る | `xcrun simctl delete unavailable` | 使えない device の中身 |
| Claude Code の transcript (`~/.claude/projects`) | CLI のセッションは `cleanupPeriodDays` (指定しなければ 30 日) より古いものが消える。デスクトップアプリのセッションは `desktopSessionCleanupPeriodDays` を設定しない限り残る | `claude purge <project の path> --dry-run` で中身を見てから、要らない project だけ。古さでは絞れない | その project のセッションの全部・auto memory・`history.jsonl` の行・`~/.claude.json` の project の設定 (trust・MCP server) |
| codex の session (`~/.codex/sessions`) | 未確認 | 未確認 | 古いセッションの再開 |

2026-12-20 にこの機械で測った値:

- ゴミ箱 130 GB。うち tmpclean の分は 2.2 GB で、残りは人が捨てた動画
- `~/src` の下の `.build` 28 GB (44 個)。うち 2 つの worktree の中に 6.9 GB
- simulator の device 9.8 GB。うち使えない 9 台 (別に `du` で測って 6 GB)
- Claude Code の transcript 4.2 GB。35 日より古い `.jsonl` が約 1,800 本残っている (デスクトップアプリのセッションは消えない)
- diskdoctor の合計 93 GB。大きい順に DerivedData 53 GB・Go の build cache 15 GB・simulator の runtime 8.5 GB
- 続いて Go の module cache 3.7 GB・今の go 以外の Go の module cache 3.2 GB・Playwright 2.6 GB・SwiftPM 2.5 GB
- 今の go 以外の 3.2 GB のうち、goenv から消したバージョン (1.23.4・1.23.12) の分は 1.4 GB。残りは goenv に入っている 1.27.5 と、GOPATH を設定しない go が前日に書いた `~/go/pkg/mod` の分で、diskdoctor は別の行 (今の go 以外が使う世代) に出す
