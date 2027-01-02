# 検証は「exit code」ではなく「実行された証拠」で判定する — なぜ・実例

ルール本文: `~/dotfiles/_claude/rules/verify-execution-not-just-exit-code.md`（`~/.claude/rules/` に link され、毎セッション起動時に読まれる）。
この文書は起動時には読まれない。ルールの根拠・起源・実例を保存し、ルールを疑う・改訂する・却下するときに読む。

## なぜ (2026-08-23 obaket、同一セッションで 3 回踏んだ)

`mutation-verify-new-tests.md` は「green は正しいではない」を扱うが、その **手前** に
「そもそも走ったのか」という段がある。ここが抜けると変異検証すら空振りする
(壊す変更を当てても、走っていない検査は元から red にならない)。

実際に踏んだ 3 形態:

| 症状の出方 | 誤読 | 実態 |
|---|---|---|
| **緑** | 「gate 通過」 | 新設 gate が集約 target に未配線で **1 度も走っていない** |
| 赤 (generic message) | 「どれかの gate が落ちた」 | gate は 1 つも走らず、`make` が target 不在で即死 |
| 赤 (別 exit code) | 「パス解決を直せば通る」 | その実行環境に検査対象のソースが存在しない |

**最も危険なのは 1 つ目 (緑)**。赤なら調査が始まるが、緑は指摘されるまで気づけない。
しかも「検査を足す」= 安全側の作業ほどこの穴を踏む (足した本人は守ったと思い、実際は守られない)。

同型の先例として obaket issue 556 がある: 検査を `make lint` の gate へ移したが、
CI は `make lint` を呼んでいなかったため **移した先で 1 度も走らなくなっていた**。
症状 (テストが落ちる) だけが消えて、回帰検出は失われていた。

## ルール本文から移した実例

本文には規範だけを残し、その根拠になった実例をここへ移した（元の文脈のまま）。

**入力を変えるなら修正の前も赤になることを先に見る、の理由**: 直した機構を通らない入力は、修正の有無に関係なく緑になる (retro 1172)。

**実害は「待ち直し」では済まない** (2026-08-25 obaket 581): 早すぎた判定が
「相手 (codex) が空振りした」という**誤った因果**を作り、(1) 代替作業へ切り替え、
(2) 遅れて完了した出力が同じパスを上書きし、(3) **commit された成果物の出所を取り違えた**
(自分が書いたバージョンのつもりで別主体のバージョンを commit した)。
「まだ走っている」を「壊れている」と読むと、後続の判断が全部その誤診の上に建つ


## 2026-08-28: 実行環境を変えたら、安全機構のテストが 2 本消えていた (dotfiles issue 133)

CI の runner を ubuntu から macOS へ移した。全 workflow が green になり、テストファイル数も
**96 → 96 で同数**だったので完了と読みかけたが、敵対的レビューが両 run の出力を全行 A-B して
`✓` 行が **68 件消えている**ことを見つけた。内訳は 2 本:

- `tests/claude/test_deny_bare_tmux_kill.sh` — macOS に `timeout(1)` が無く**丸ごと skip**。
  60 件の assert が消えたのに runner の集計は `[ok]` を出す。守っていたのは本番 tmux サーバ
  誤 kill の再発防止ゲートで、消えた中には「入力長で hook が timeout に殺されて deny が消える」
  回帰テストも含まれていた
- `tests/tmux/test_fork_scratch.sh` — `uname == Darwin` で skip する設計だったため CI から消えた

自分でも後者は「skip しそうなガードを grep する」で見つけたが、それは**自分が思いつく形しか
見つけられない**。前者 (依存コマンドの不在で skip) は全行 diff でしか出なかった。

## 2026-09-01 obaket 688 C7 — 「増えていない」が証拠にならなかった

E2E の credential を実 Keychain に書かなくする変更 (in-memory 実装への差し替え) の証拠として、
**実行後に keychain の item が増えていないこと**を挙げかけた。しかし E2E は最後に接続を削除するため、
**差し替えの有無に関わらず増えない**。対立仮説を棄却できない観測だった。

取り直したのは**実行中**の 10 秒間隔サンプリング。差し替えが無ければ、接続の作成〜削除の間だけ
一時的に増えるので区別できる。結果は全サンプルで baseline (過去の残骸 3) のまま。

同日、前後比較で抽出方法を変えてしまい 30 と 49 という比較不能な数字を出す失敗もした
(`grep -oE '"svce"<blob>=...'` と素の `grep -c`)。**比較は同じ方法で採る**。

## 出力を `tail` で削って失敗の原因を消した実例 (2026-09-02〜03, dotfiles / retro 195 項目 1)

同じセッションで 2 回踏んだ。どちらも「status を取り違えた」のではなく「**読むべき出力を自分で捨てた**」形。

**1 回目**: `make test 2>&1 | tail -25` で回したら `test-lint` が落ちた。しかし `tail -25` に残ったのは
集約 target が最後に出す `✗ 失敗したターゲット: test-lint` の 1 行だけで、**どの検査が何で落ちたかは
スクロールの上で捨てられていた**。全ログを取り直して再実行すると rc=0 (緑) で、
**1 回目の失敗は原因不明のまま閉じるしかなかった**。`make test-lint` 単独でも rc=0 だった。

集約 target は「全部走らせてから失敗をまとめて返す」設計 (dotfiles の `run_all_targets` がそう) なので、
**結論行は必ず末尾に来る**。`| tail -n` はその結論だけを残し、理由を落とす。最も捨ててはいけない側が消える。

**2 回目**: 変異検証で `bash step.sh 2>&1 | tail -7; echo "step rc=$?"` と書き、`$?` が `tail` のものになって
「変異を当てたのに rc=0 = 検査が素通りした」と読んだ。`bash step.sh > out 2> err; echo $?` に分けて
測り直したら rc=1 で、検査は正しく red だった。🚨 **この 2 回目は、同じ日に自分が doctor の CI へ
入れた gate (「テストが 1 本も走らなくても go test は rc=0」) が守ろうとしている罠そのもの**で、
ルールを書いた直後に同じ形を踏んだことになる。

教訓は「pipefail を使え」ではない (1 回目は status の問題ではない)。
**検証は出力をファイルへ落としてから読む**。削るのは読んだ後でいい。

## 「抽出が空 = 違反 0 件 = 緑」の実例 (2026-09-03, dotfiles issue 203)

予防的 lint 2 本 (`scripts/check_go_project_lanes.sh` / 公開ラッパーのガード静的検査) を
書いた 1 セッションで、**同じ形の false green を 4 回作った**。いずれも検査は走り、出力も出て、
「違反 0 件」と報告した。

1. **`set -euo pipefail` 下の無マッチ grep**: `refs=$(... | grep -oE ... | sort -u)` は
   無マッチ (rc=1) で**代入ごとスクリプトを殺す**。直後に置いた「抽出できなければ FAIL」の
   ガードには到達せず、1 本目の関数で静かに終わって rc=1 になった。`|| true` を落とすたびに
   再発し、このセッションで 3 回踏んだ
2. **フィルタがパス名を前提にしていた**: 関数の定義元を `[[ "$src" == *"/dotfiles/"* ]]` で
   絞ったところ、**worktree (`/private/tmp/.../wt-a2`) では 1 件も一致せず**、走査 0 件のまま
   緑になった。変異 9 本が全部素通りして初めて気づいた (変異検証がこの穴の発見器になった)
3. **sed の式の破損**: 括弧の対応を崩した sed がエラーを出しつつ空を返し、refs が空 = 違反 0 件
   として緑になった
4. **`comm` の locale**: `sort` だけ `LC_ALL=C` にして `comm` を既定 locale のままにしたため、
   comm から見て入力が未ソートになり**引き算が気づかないうちに崩れた** (`local _l` の除外が適用されず、
   逆に誤検出した)

塞いだ形: 抽出を 1 関数 (`sk_refs_of`) に集約し、**canary 3 本が同じ関数を通る**ようにした
(参照の抽出 / 文字列リテラルの除外 / `local` の引き算)。さらに「この repo なら必ず居る関数
(`concat` / `av1ify`) が列挙に入っているか」を確かめる canary を足し、2 の形を塞いだ。

出典: issue 203 /
issue 208 項目 2。


## 確認を求める外部コマンドは、非対話だと「何もせず rc=0」で返る

起源: dotfiles, 2026-09-04 (glogx doctor の Docker タブに実行の導線を足したとき)。

`docker ... prune` を画面から実行する配線を書き、確認画面まで作った段階で、実際に
何が起きるかを対象 0 件の filter で試した:

```
$ docker builder prune --filter unused-for=876000h </dev/null
rc=0
--stdout
WARNING! This will remove all dangling build cache. Are you sure you want to continue? [y/N]
--stderr
(空)
```

**rc=0 で、stdout にはそれらしい出力があり、しかし何も起きていない。** TTY が無いので
stdin が即 EOF になり、docker は「N」と解釈して中止する。この配線のまま出していたら、
確認画面で `y` を押したユーザーに「実行しました」と報告しながら 1 バイトも減らない。

`-f` を付けて解決したが、そのとき**表示・コピーするコマンドにも同じ `-f` を付ける**方を
選んだ。表示と実行で文字列を分けると「画面に出ているものと走るものが違う」を作るため。
コピーして貼る人はプロンプトを失うので、その事実を群の注記に書いた。

同じ日にもう 1 つ、**`--help` の文面を信じて範囲を誤った**例が出ている
(`measure-external-cli-streams-separately.md` の「`--help` を根拠にしない」節):

```
docker builder prune --help → "-a, --all  Include internal/frontend images"
docker builder prune        → 実行時の警告は "This will remove all **dangling** build cache."
docker builder prune -a     → 実行時の警告は "This will remove all build cache."
```

help を読んで「`-a` は要らない」と判断し、敵対レビューの指摘を**却下してコメントに理由まで
書いた**。警告文を読んで初めて誤りと分かった。破壊的操作の範囲は help ではなく、
**その CLI 自身が実行時に何と言うか**で確定させる。

## 待つと決めたら待つ (retro 259, 2026-09-05)

background で回した計測の完了を待つあいだ、`grep -c '[run]'` を数十回叩いた。`Monitor` /
`run_in_background` の until ループを張った後もポーリングを続けており、待ち方の切り替えができて
いなかった。実害はトークンと応答の水増し (ユーザーから見ると「進行中です」の繰り返し)。


## 2026-09-05 ThumbnailThumb 542 — 判定の入力が「意図したファイル」ではなかった

変異検証の worktree で SPM の解決バージョンが tracked `Package.resolved` と同一かを確かめるスクリプトが、
`find "$WT/tmp" -name Package.resolved | head -1` で**依存パッケージ内部の** `Package.resolved`
(swift-custom-dump のもの) を掴んでいた。diff 出力は「左 1 行 / 右 8 行」で一目で別物だったのに、
スクリプトはパスを echo していたのに読まず、「同一バージョンを確認した」と issue に書いた。気づいた時点で worktree は
削除済みで再確認できず、「未確認」へ訂正した。

- 「抽出・判定を書いたら canary」節の形: 抽出が**別のもの**を掴んでも判定は動き、出力も出る
- 破壊的な後始末 (worktree 削除) は、**その対象を根拠にした主張を全部書き終えてから**行う

## 「出力先は絶対パス」「待機と長寿命プロセスを同居させない」の起源 (obaket 696 / 715, 2026-09-02〜04)

- `$PWD/tmp/...` を出力先にした codex run が別 repo (SnapTrim) の tmp に成果物を出し、待機タスクは obaket 側を永遠に待った
  (696 項目 1)。715 で再発し、逆向きに誤認して `find` で探す往復が出た。codex の起動側は skill (codex-drive) のテンプレに `-C "$ROOT"` を入れた
- `(nohup driver …; echo rc > X.rc) &` で、run 単位の成果物は揃ったのに外側 `X.rc` だけ書かれず `until [ -f X.rc ]` が回り続けた
  (696 項目 10、原因未特定)。待つ対象は driver が必ず書く成果物 (`runs.tsv`) にし、上限を置く
- 待機用 background Bash の中で `nohup` した `make dev-fg` のアプリが、待機タスクの TaskStop で道連れになった (696 項目 9)

## path filter が 1 つ前の赤を隠した (dotfiles, 2026-09-06)

glogx の監査対応で 15 commit のあいだ `make lint` を回さず、`2118a458` で golangci-lint の
`prealloc` が `src/glogx` workflow を落とした。気づけなかったのは、**HEAD (`4f42832c`) が
`src/glogx/**` を触らない chore だったため workflow が起動せず**、`bin/ci-log` が
「HEAD に失敗した run はありません」を返したから。1 つ前が赤いまま HEAD が緑に見える。

同じセッションの終盤にもう一度出た: retro を足した docs のみの commit が HEAD のとき、
Lint / Tests / Bench は緑だが `src/glogx` は起動していない。そのときは
**`src/glogx` の run を run-id で名指しして待つ**ことで回避した (run `34010488115` = success、
建てた commit `57e44221`、ログに `ok glogx 47.398s`)。

この経験から `bin/ci-log` に「未検証 commit」の検出を足した (下記)。

## pathspec の警告で `&&` 連鎖が切れ、「適用ゼロ」を 1 往復見逃した (2026-09-07, ThumbnailThumb 545)

worktree の成果を本体へ取り出すため `git add -A -- . ':!tmp'` を打ったところ、gitignore された
`tmp/` を pathspec で明示したことで警告が出て **rc≠0** になり、`&&` で繋いだ後段
(`git diff --cached --binary` で patch を作る部分) が走らなかった。

「applied」の行が出ていないのに次の手順へ進み、**旧状態のまま `make lint` を回して緑を報告しかけた**。
`git status` を見て気づいた。exit code を見ていれば止まったが、見ていたのは
「後段の出力が出たか」ではなく「コマンドを打ったか」だった (本ルールの「走った証拠で判定」がそのまま該当する)。


## 「隔離環境での失敗」を実装のバグとして確定させかけた (2026-09-08, dotfiles 332/333)

Ruby の LSP が動作しない調査で、最初のプローブを `nvim -l script.lua` で書いた。
**`-l` はユーザー設定を読まない**ので `attached=false clients=` が返り、それを
「LSP が attach していない」という事実として一度手元で確定させた。次の一手
(`--headless -c "lua dofile(...)"`) で覆った。

本文が「隔離環境での成功は本番の成功ではない」しか書いていなかったのは、緑の側だけを
警戒していたため。赤は「壊れている証拠」の顔で来るので、ハーネスを疑う契機が生まれにくい。
[`verify-interactive-prompt-with-pty-driver.md`](verify-interactive-prompt-with-pty-driver.md) が
同じ趣旨 (「対話の確認が失敗したら実装を疑う前にハーネスを疑う」) を持っているが、
あちらの発動点は対話プロンプトに限定されていて、headless の検証には掛からなかった。

同じセッションでもう 1 つ: 6 分ポーリングで誤答のままだった run を根拠に
「214 秒待っても必ず誤答」と報告したが、別の run では正答が返った (索引の状態依存)。
本文の「条件を変えずに同じ HEAD で 2 回回す」は**切り分け**の手順として書いてあり、
**症状の恒常性を主張するとき**にも当てはまることが読み取れていなかった。

## 単独 green を集約経路の緑と読みかけた 2 件 (2026-09-06/07, dotfiles の監査修正)

ルール本文の「個別に直接叩いた結果を集約経路の証拠として使わない」は**守った** (どちらも
`make test` で見つけた) が、「単独 green を見た時点で報告しかけた」瞬間が 2 回あった。
どちらも単独では出ない形なので、報告していれば嘘になっていた。

- `zshlib/_av1ify.zsh` の `always` ブロック — 単独の `zsh -n` は通るが、`make test` の
  shellcheck が SC1072 を出す (集約経路にしかその lint が居ない)
- 中断テスト — 単独では緑。`make test` の**並列実行下でだけ** flaky だった
  (孤児になったスタブが `$out` を書き直す)

## 「手動棚卸し target」には退行検出の主体が居ない (2026-09-08, dotfiles 329)

`make test-assert-reaches-exit` が集約経路にも CI にも配線されていないのを見て
「配線漏れ」と書きかけたが、**`Makefile` のコメントが「`test` からは呼ばない」と明記していた**
(各テストを 3 回走らせるので所要が数倍。`test-fresh` と同じ手動棚卸し扱い)。
`test-lint` の直上も「ここが並列でよいのは互いに独立した**静的**検査だけだから」と書いており、
全テストを 3 回実行する動的検査を入れると lint が数十分になる。

つまり配線漏れではなく「**動的検査の置き場所が repo に無い**」。ただし結果として
「誰も自動では回さない = 退行検出力ゼロ」になる点は同じで、§4 (その機構が CI で実際に走るか)
の不履行にあたる。`test-fresh` も同じ形なので、1 target の問題ではなくカテゴリの問題。

🚨 この節自体が実例でもある: 私は `Makefile:478` に無いことは実測したのに、
**その 2 行上と rule 自身のコメントを読まずに**「新設したものだけが外れている」と書いた
(`verify-design-intent-before-refactor.md` の「ドキュメント / コメントに『意図的』と明記されて
いないか確認する」)。放置すれば、次の人が `test-lint` に入れて lint が数十分になっていた。

## 1 経路の観測を全経路に一般化した (2026-09-08, ThumbnailThumb 546/547)

issue 546 は「dev build と App Store 向けのビルドは**別 bundle** なので sandbox container が分かれ、flock が
共有されない」と書いていた。これを反証しようとして次の 2 つを確認した:

- `project.yml` の Debug / Release / MAS がすべて `PRODUCT_BUNDLE_IDENTIFIER: com.jiikko.thumbnailthumb`
- `~/Library/Containers/com.jiikko.thumbnailthumb/.../savelocks/` に lock file が実在する

ここから **「だから全経路が container を共有する。障害は消える」と結論**し、報告・issue・設計書に書いた。

誤りだった。敵対レビューが実測で反証した: `Makefile` の `CODE_SIGNING_ALLOWED=NO` により
`make dev` / `make test` の成果物は署名されず**非 sandbox** になり、`.cachesDirectory` が container ではなく
`~/Library/Caches` に解決される。実測すると **`~/Library/Caches/.../savelocks/` に 4005 個、
container 配下に 9 個**の lock file が**両方**実在した。経路を分けていたのは bundle id ではなく
**sandbox の on/off** だった。

失敗の形は「**X が存在する**」という観測を「**常に X になる**」の根拠に流用したこと。
観測の存在範囲と主張の対象範囲を一致させていなかった。

🚨 **この教訓から素朴に導かれる「反対側の経路が無いことを数えて確かめる」は採らなかった**
(切り出し時の敵対レビューが反証した)。成果物の件数は「その経路が一度使われた」証拠にしかならず、
**反対側に成果物が無いことは、その経路が存在しない証明にならない**。546 自身も
「4005 / 9 という件数と mtime は実測だが、どちらをどのプロセスが書いたかの帰属は推論」と
認めている。数で全経路を確認できるという規範を足すと、同じ誤りを別の形で固定することになる。

なお一般則そのものは既に 4 箇所にある (`mutation-verify-new-tests.md` の等価変異判定 /
`verify-design-intent-before-refactor.md` の効能主張 / `perf-claims-need-measurement.md` の測定経路 /
本ルールの「対立仮説を棄却できるか」)。いずれも発動点がテスト・refactor・性能・観測設計に
限定されていたため、「調査して不在・存在を反証し、それを報告する」経路をカバーしていなかった。

## 「派生どうしが違う値を出すことを確かめる」の起源 (dotfiles retro 368 項目 2, 2026-09-12)

見本スクリプト `a3.lua` / `b.lua` / `a-inline.lua` が `vim.fn.expand("%:p:h")` で兄弟ファイルを
`dofile` していた。これは**スクリプトの dir ではなく開いているバッファの dir** なので、見本を
任意のファイルに当てられるようにした瞬間に外れた。

外れ方が最悪だった: `dofile` がエラーになるとチャンクが中断し、**本体の設定がそのまま残る** →
出力は「本体の値」= 一見もっともらしい。`a3` が `a` と同じ値を出していたので気づいたが、
気づかなければ「案 A3 は案 A と見分けが付かない」と報告していた。

同じ節の canary が *観測が変化を捉えられない* 形を扱うのに対し、これは
**観測装置が知らせずに無効化され、無効化された結果が正常な出力と区別できない**形。

## A-B の「崩した片腕」が整形で打ち消され、対照が空振りした (dotfiles 410, 2026-09-21)

`_claude/settings.json` のキー順を正規化する SessionStart hook を入れた際、「hook が実際に
発火するか」を確かめるために A-B を組んだ。片腕 (崩した入力) の作り方はこう書いた:

    jq -S 'to_entries | reverse | from_entries' "$S" > tmp && cat tmp > "$S"

`-S` は**出力時にキーをソートし直す**ので `reverse` を打ち消す。ファイルは 1 バイトも変わらず、
`git status` は clean のまま。そのまま headless セッションを起こして「戻っている」を見ても、
入力が最初からソート済みなので**何も確かめていない**。

気づけたのは `git status --porcelain` が想定に反して空だったから。しかも最初の周は崩しに
**揮発キーの追加も混ぜていた**ため、「dirty → clean になった」という*別の理由*で緑が付き、
順序については何も言えていない状態で「発火を確認した」と書きかけた。

直した形: 崩した直後に `keys_unsorted` を読んで逆順になっていることを目視し、`git status` が
`M` を出すことを確認してから headless を起こす。さらに「別の config を見せた hook では直らない」
という**負の対照**を挟んだ (これが無いと「勝手に直った」と区別できない)。

教訓の一般形はルール本文へ。発動点が [`mutation-verify-new-tests.md`](../rules/mutation-verify-new-tests.md)
手順 1.6 (変異の diff を目視する) と同型だが、あちらは**コードへの変異**が対象で、live な A-B の
入力づくりでは働かなかった (このセッションは当該ルールを読んだ状態で踏んでいる)。

## ルール本文から移した実例 (2026-09-24 の整理で本文から外したもの)

- **`&&` のつなぎ** (2026-09-23 obaket 909): obaket の push が pre-push の lint gate で落ちたのに、アンブレラの submodule
  参照を bump して push し、数分間 remote に無い commit を指させた
- **stdout / stderr の両方を読む** (2026-09-04): err だけ見て shellcheck 通過と読んだが、指摘も「✗ 失敗したターゲット」も stdout に出ていた
- **`pgrep -f` の自己マッチ** (2026-08-26 実測)。`until ! pgrep -f` の永久待ち (2026-09-08 swift-smbee): 完了済みの
  background を十数ターン待ち続け、ユーザーの指摘で気づいた
- **`&&` と `;`** は retro 386
- **全行 diff**: 96 → 96 ファイルのまま `✓` 行が 68 件消えていた (dotfiles issue 133、本ファイル上部)
- **非対話 CLI** (2026-09-04): `docker builder prune --filter ... </dev/null` が rc=0 + プロンプトだけを stdout に出して終了した。
  `-f` を付けるまで 1 バイトも減らない配線だった。**設定の読み戻し** (2026-09-23 retro 411): Terminal が未導入フォントを代替フォントへ知らせずに置き換えた
- **集約テストが赤いまま** (2026-09-20): `make test` の staticcheck 行が半日赤いままで、8 issue ぶんの検証をその上で回した。
  原因はガード 1 行のバグ (`command -v` が version manager の shim を掴む) で、着手したら 30 分で直り緑に戻った
- **隔離環境での成功** (2026-09-05 dotfiles 265): 隔離サーバで toast が出るのを確認して「出る」と報告したが、本体は `behind 1` で
  古いバージョンが動いていた。2 往復した。**隔離環境での失敗** (2026-09-08 dotfiles 332): `nvim -l script.lua` はユーザー設定を読まないのに、
  その結果で「LSP が attach していない」を一度事実として確定させた
- **キャッシュされた緑** (2026-09-14, retro 374): 違反を植えても `ok (cached)` rc=0、`-count=1` で FAIL
- **切り分けの変数** (2026-09-04): `TMPDIR` の差し替えで go のビルドキャッシュも空になり、変数が 2 つ動いた。
  抽出方法の違い: `grep -oE '"svce"...'` と素の `grep -c` で件数が 30 と 49 に割れた
- **使い捨ての不在判定** (2026-09-21 obaket 888): 起動中アプリが古いかを `strings <binary> | grep '<新 route>'` の 0 件で判定しかけたが、
  既存 route で試したら全部 0 件で手法自体が無効だった。結論は偶然正しく、そのまま報告していたら正しい結論を誤った根拠で出していた
- **起動に失敗した run の残骸** (2026-09-27 obaket 831 / retro 984): 引数エラーで即終了した起動が `run.rc` (rc=1) を書き、別経路で起動し直した本物の run の
  完了待ちが同じパスでそれを拾った。本物は走っていたのに「死んだ」と判断して 2 本目を同じ worktree に起動し、18 分間 2 本が並行で書いた。
  両方止めて変更を捨て、やり直した (約 40 分のロス)

## 入力の母集合を 1 つで閉じない (2026-09-29 追記)

起源: dotfiles issue 579。glogx のパスジャンプの効果を dotfiles の issue 579 ファイルで測り「ローカルを指す markdown リンク
969 個中 966 個が解決」と spec に書いたが、ユーザーが使う別の repo (ubiregi-server) は repo root 起点でリンクを書く規約で、
主要なリンクが 1 本も光らなかった。viewer を複数の repo で使うことは測る前から分かっていた。

## 検査対象が走ったバージョンを確かめる (2026-09-29 追記)

起源: dotfiles issue 583。bin/mutate-verify-list の self-test を `bash tests/…` (5.3) と `/bin/bash tests/…` (3.2) で起動して
「両方で通った」と報告したが、テストは道具を `"$MVL"` で直接起動しており、道具は毎回 shebang の /bin/bash (3.2) で走っていた。
bash 5 でだけ起きる素通り (`( set -e ) || die`) は、敵対レビューが道具を bash 5 で直接走らせて初めて見つかった。

## 最後の編集後に検査を回し直す実例 (swift-smbee issue 075 / retro 101, 2026-10-01)

`make lint-analyze` の後にテスト配列へ固定値を 1 行追加し、CI の SwiftLint strict が trailing comma で失敗した。
analyze は strict lint を検査していなかった。

## 長時間 push の完了と、新規対象を外す全件テスト (obaket retro 1124, 2026-10-14)

WebDAV Phase 2 の push は pre-push の gate を全件通った後に rc=141 で終了し、remote へ届いていなかった。
最初から detach した再試行は通ったが、obaket 1092 の別の記録では前景のまま終了した push も rc=141 になり、
SSH keepalive を付けた試行は pack 送信まで進んだ。hook の所要等を揃えた切り分けは無く、detach を原因対策とは確定できない。
したがって一律の detach 義務ではなく、ツールが継続実行を維持するかに応じた実行方法と、push 本体・remote の確認を規範にした。

同じ作業の capability テストは `StorageServiceKind.allCases.filter(\.isSelectable)` を回しており、form をまだ持たない
新規の汎用 WebDAV が対象外だった。他の provider が通るため集約結果は緑のまま。対象 filter を確認して専用の assertion を足した。
別の endpoint policy テストは登録済み builder を回すため WebDAV を含んだ。対象の総数だけでは入れ替わりや skip を見分けられないため、
新規項目の実行結果または対象一覧との照合を要求する。

## ツールの判定値を手で移行して、検査を外した (2026-10-15、obaket retro 1144)

`bin/webdav-test-server` の spec (証明書を使い回してよいかの判定の材料) に `declare -f make_self_signed` の cksum を足した後、共有 checkout の
state dir の spec を新しい形式へ手で移そうとして、関数だけを切り出して cksum を計算した。script の中で計算した値と 2 byte ずれ、次の `up` が
証明書を作り直し、登録済みの 2 接続の pin が合わなくなった (GUI で承認し直してもらった)。旧い鍵は上書きされて戻せなかった。
spec をツール自身に書かせていれば (script の関数を呼ぶ) ずれは起きず、`up` の前に「使い回す」と判定されるかを確かめていれば作り直しの前に止まった。
retro は `adversarial-review-own-safeguards` の 0-B への追記を提案したが、0-B は検査を作るときに読む checklist で、状態を手で移行する場面では開かれないので、
「外部コマンド / アプリへ設定を書いたら読み戻す」の項に置いた。

## 既存の物に足す依存 (retro 784, 2026-10-16)

2 回とも、依存を足した本体のテストは緑で、別の場所にある検査だけが赤くなった。
- issue 775: bin/codex-run に `source lib/uint.sh` を足したら、codexevents の driver のテストが bin/codex-run を一時ディレクトリへ写し、lib を偽物で用意していたので
  「bin/lib/uint.sh: No such file or directory」で落ちた (make test で初めて出た)
- issue 777: glogx の go.mod に `replace userdirs` を足したのに、glogx 自身の「replace をすべて走査の根か除外に載せる」検査 (own_sources_test) に足さなかった。
  glogx はテストの一部しか回しておらず、敵対的レビューが見つけた (CI の src/glogx が赤になるところだった)
既存の「CI のジョブに足す依存」の行は「検査が走る鎖を辿る」向きで、こちらは「写しと一覧に足す」向きなので、別の行にした。

## 次の操作の案内が進展するか (retro 940, 2026-10-27)

dupscan の 938 で、出力が「次はこれを打て」と argv を案内する機能に 2 つの誤りがあった。参照の一覧だけが省略されているのに定義の本体を取り直させる案内と、
完全な参照の一覧から同じ argv を繰り返させる案内。どちらも argv の構文と scope は正しく、表示の文言の assert は通っていた。検査が「案内がある」
「summary から本体へ移れる」に偏り、省略の原因や候補の種類ごとに案内を打ち直して進展するかを見ていなかった。レビューの後に取得先の選択と回帰を足し直した。
「約束の操作を実機で 1 回通す」の項は、案内が正しいかを 1 回確かめるところまでで、案内を辿った連鎖が進むか・終わるかは言っていないので、その下位項にした。

## 受け手の環境で依存の解決を回す (esa-cli retro 018, 2026-11-01)

dotfiles の chromecookie (esa-cli / slack-cli / newrelic-nrql-cli が go get で取り込む) のテストが、dotfiles の中でしか解決できない testwait
(ドット無しの module 名 + v0.0.0。replace ../testwait) を使っていた。取り込む側は依存先の replace を見ないので、取り込む 3 repo の
`go mod tidy` だけが「malformed module path "testwait"」で落ちた。dotfiles の中では replace が埋めるので、lint の `go mod tidy -diff` /
`go list -m all`・build・test・CI はどれも緑だった。取り込む側の build / test / CI も緑で、go.sum の古い行を消そうとして手で tidy を
打つまで見えなかった。dotfiles では `scripts/go_module_graph.sh` が、外から import できる module について取り込む側の立場の検査を持つ。

## 背景の run を止めるのはハーネスの停止から (obaket retro 1354, 2026-11-02)

自分が背景で起こした `make test` を pid の `kill` で止めようとして、権限で拒否された。ハーネスの `TaskStop` (背景のタスクの ID) では止まった。
ハーネスが起こした run はハーネスが止め方を持っており、pid を探して kill するより手数が少なく、広いパターンの kill で他人のプロセスに届く事故も起きない。

止めた後に残るのはプロセスだけではない (obaket retro 1650, 2026-12-03)。反証レビューの指摘を直すため、`make build` → `make test` の run を TaskStop で止めた。
`ps` で子が残っていないことは確かめたが、Debug のアプリの中に未署名の `ObaketTests.xctest` が残っていた。次の `make lint` が
`code object is not signed at all ... In subcomponent: .../PlugIns/ObaketTests.xctest` で落ちた。差分と関係の無い赤で、`make test` を先に回して
bundle を作り直してから lint を回すと通った。lint の 1 周 (数分) を失った。

## 拒否も canary で較正する (obaket retro 1321, 2026-10-26)

S3 互換の server (Garage) が `x-amz-copy-source-if-match` を守るかを curl の `--aws-sigv4` で測ると、違う ETag で 403 だった。
これだけなら「守っている」と読めたが、正しい ETag でも 403 で、本文は Invalid signature だった。道具 (curl の署名) の側の失敗で、
Python で署名し直すと 412 / 200 が得られた。

## 本文から移した実例 (2026-10-30。常時読み込みの字数を減らすため、rule の本文の括弧書きから移した)

- retro 940: 省略されたのは参照の一覧なのに定義の本体を取り直させる案内と、完全な一覧から同じ argv を繰り返させる案内が、文言の assert を通っていた
- retro 872: 取り込んだ他人の変更が glogx と tuikit に及んでいたのに、検査を回さずに push した
- obaket retro 1287: push の取り合いで rebase のたびに 5 分の検証を回し直し、3 回続けて負けた
- retro 814: 手元の no-real-commands が一部のテストだけを回し、CI でだけ走るテストの赤を 4 run 見落とした
- retro 855: yamllint が無く `make test-yaml` が構文検査に落ちたまま緑を読み、line-length の赤を master に入れた
- esa-cli issue 014: codex のレビューを 40 分
- issue 617: 3 回ループの 2・3 周目が修正後の計測を汚した / obaket retro 1324: 背景の全体テストの途中で production を直し、止めて回し直した
- obaket retro 1144: spec の cksum を関数の外で計算して 2 byte ずれ、次の `up` が証明書を作り直した
- retro 730: shell の 3 本を無関係と帰属させ、一覧の `test-unused-excluding-tests` の赤を見ないまま push した
- retro 846: worktree で緑・CI で赤
- retro 709: 外部コマンドで再現した固まりを、前面を動かさないビルトインで「直った」と測った
- retro 846: テストの入力を 300 件 → 1 件にする置換が当たらず、変異が緑で通って初めて気づいた
- retro 855: この 3 つで「中断しても子は残らない」を 3 回空振りで読みかけた
- retro 875: 計測の台本の move / search はカーソルを root に置いたまま打っていて最初から空打ちだった。状態の列は `.` のままだったのに 4 回の実測で読み流した
- vlc-multi-video-player retro 442 (2026-10-31): 9 スロットの再生・停止を debug API の `key space` で切り替えて測ったら、Space はカーソルの乗った
  1 スロットだけを切り替える作りで、実際のカーソルがスロット 8 の上にあった (playing の遷移が想定 135 件に対して 15 件で気づいた)。
  背景の計測の最後の ⌘Q は、ユーザーが別のアプリを前面にした後で key window が無く届かず、終了待ちで止まった。
  全スロットを切り替える意味の口 (`playback/toggle-all`) と、bundle id を名指しした終了の要求に替えた
- esa-cli retro 007 / 017: `go get golang.org/x/term@latest` が go.mod の `go 1.25.0` を `1.26.0` へ上げた (出力に 1 行出ただけで rc=0)。CI は `go-version-file: go.mod`、Homebrew も同じ go.mod で build するので、気づかなければ両方のバージョンが変わっていた。依存グラフにある v0.44.0 を指定して避けた

## 本文から移した実例 (2026-11-08。常時読み込みの字数を減らすため、本文の括弧書きから移した)

- swift-smbee retro 109: 環境や profile が合わないと XCTSkip するテストは、名前も suite passed も出たまま何も検査しない
- retro 953: dotfiles の dupscan の `sweep` の「`dupscan:allow` で静かになる」は、`sweep` が許可印を見ておらず偽だった
- issue 1006: dotfiles の golangci-lint は、壊れた ruleguard の規則を戻した後も同じ checkout で失敗を出し続けた
- retro 690: concat のテストに Go を要する検査を足したのに、heavy のジョブは Go を入れていなかった
- retro 644: 手動専用の検査のために CI のジョブへ Go を足しかけた
- retro 784 (2 回): 本体のテストは緑のまま、写した先・一覧の検査だけが赤くなった
- retro 1029: `grep … | head` の 10 行で、古い挙動を assert するテストが出力から落ちた

## 失敗の有無で分類する実験は、失敗の理由を集計してから結論にする (obaket retro 1516, 2026-11-14)

obaket issue 1514 の段階 1b で、テストを別の test target へ移せるかを「`@testable import ObaketInfrastructure` を外して build し、
error の出たファイルにだけ import を戻す」の繰り返し (21 周) で決めた。helper を移す側の target にだけ置いていたので、その helper が
見つからない error を「import が要る」と数え、24 テストの suite を移さずに残した。codex と red team が独立に指摘して分かった。
指摘の後に全周の error (1,865 行) を集計すると、見つからなかった名前 201 個のうち目的の原因 (Infrastructure の宣言) でないものは 1 個で、
その 1 個が、移す側にだけ置いた helper だった。

実験の出力は「落ちた / 落ちなかった」の 2 値でも、落ちた理由は 1 種類とは限らない。本文の「理由ごとに集計」は、この例では error が指す
名前 (見つからない symbol) ごとの集計だった。実験の前から別の理由で落ちている入力があるなら、それも「目的の原因でない失敗」として見えるので、
分類から外すかを決めてから結論にする。

## 資源に依存するテストと CI の runner (2026-11-18, dropbox-player retro 228)

lint の並列性テストを「並列度 1 では判定できないので失敗」の作りにしたところ、手元 (並列度 14) では緑で、CI の runner (`ubuntu-slim`、CPU 1 つ) では 3 push 続けて赤になった。
CI で走るかは workflow の記述を読んで確かめたが、run の結果は見ていなかった。直し方は並列度を引数 (`--jobs N`) で注入して環境に依存しない形にすることだった。

## 本文から移した実例 (2026-11-20。claude-md-compact で、常時読み込みの本文の括弧書きから移した)

- 操作に新しい副作用を足したら承認を求める文も書き足す項: retro 1024
- rebase / merge で取り込んだら push する木で回し直す項: obaket retro 1062
- 長い検証を素の & で背景に回さない項: retro 1030
- UI の大きさをテストのホストで測る項: vlc-multi-video-player retro 527 (ホスト 481pt・本物の窓 471pt)
- 人に操作を頼んで測ったら頼んだ形で行われたかを確かめる項: screen-share-app retro 926
- 失敗の有無で入力を分類する実験の項: obaket retro 1516
- 最適化が近道を足すときの前後の比べ方の項: retro 730
- 複数のファイルを書き換えるスクリプトの項: retro 1051
- テストが実行環境の資源に依存する項: dropbox-player retro 228
- 台本の段ごとに状態が変わったことを確かめる項: vlc-multi-video-player retro 555 (E2E の消す段が別の plist を消していて、緑が前の実行の残りの設定に頼っていた)
- 台本を書く前に要素と値に届くかを確かめる項: vlc-multi-video-player retro 557 (名前で押す前提で E2E を書き、3 回とも別の理由で落ちた)

## 自己テストを人の環境と本物の checkout で確かめる (vlc-multi-video-player retro 596, 2026-11-21)

- 本物の checkout でも回す項: `bin/verify-record` は `bin/lib/verify_records.py` を import する。
  そのたびに、本物の repo に `bin/lib/__pycache__` (untracked) ができた。
  それ以後の記録は、全部この dir を「commit の外の変更」として木に含めた。
  自己テストは一時の repo で道具を呼ぶので、道具の dir (本物の checkout) に増えたファイルを検査しなかった
- global の設定と環境変数から切り離す項: 人の global の gitignore が `tmp/` を ignore していた。
  そのため「tmp/verify が ignore されていなければ止める」の確かめが、テストの一時の repo の中でも止まらなかった (`GIT_CONFIG_GLOBAL` で直した)。
  道具を `__pycache__` を書く形に戻しても、自己テストは緑のまま通った。手元に `PYTHONDONTWRITEBYTECODE=1` があり、もともと書かれないためだった
- 人の入力が残す状態を数える項: hover で乗った枠は、離れた後も「直近に操作した枠」として音を出す枠に残る。
  判定の瞬間の `hoveredIndex` では、途中で通ったカーソルを見分けられない。壊した実装を確かめる run は、3 回目まで結果を出せなかった。
  hover で枠を動かした回数 (`hoverActivations`) をアプリに数えさせ、区間で増えていたら BLOCKED にした

## 本文から移した実例 (2026-11-21。claude-md-compact で、常時読み込みの本文の括弧書きから移した)

- 入力ごとに 0 件を失敗にする項: obaket 854
- 「測れない」と「0」を別の値で持つ項: retro 813: 外接矩形 (0,0,0,0) を座標として読み、直した「矩形が無ければ測らない」が display: none をエラーを出さずに通した

## 本文から外した理由の文 (2026-12-04、issue 1145 で hook の 1 行を足すときに常時読み込みの上限へ収めるため)

- 出力先を絶対パスのリテラルで書く理由: `$PWD` / 相対パスは、ツールの cwd が呼び出しの間で戻るため別の場所に出る
- ラッパーの rc を本体の rc と読まない理由: 複合コマンドを丸ごと非同期で回すと、報告される rc は最後の `echo` のもの
- 待ち始めに待つ上限を伝える理由: 何も知らせずに待つと「スタックしていない？」と聞かれるまで何も見えない

## 本文から移した実例 (2026-12-06。claude-md-compact で、常時読み込みの本文から移した。issue 1169)

- 隔離した値が検査対象の中で使われたかを確かめる: `go test` の `t.TempDir()` は `GOTMPDIR` を使うので、`GOTMPDIR` を小さい dir にして「実 `$TMPDIR` では再現しない」と読みかけた。
- 集計は bash で書く: Bash ツールのシェルは `_claude/settings.json` の `CLAUDE_CODE_SHELL` (Homebrew の bash) なので、打つコマンドは bash で解釈される。そのパスが無いマシンでは zsh に戻るので、この注意が要る。

## 動きの変更の一覧は、前後の差を当てはめてから「全部書いた」と書く (2026-12-28, swift-smbee retro 0352)

swift-smbee issue 0351 で、`smbcli put` が送る元を確かめる処理を直した。終了コード・サーバに残るもの・待つかどうかが変わるので、
利用者向けの一覧を issue と `docs/api-stability.md` に書いた。前後の `smbcli` へ同じ入力を通した差は、最初の commit の前に機械で出してあった。
それを一覧の行に当てはめないまま「どれも書いてある」と書き、反証レビューが見つけた漏れの 1 つは、出してあった差の中にあった。
後で当てはめたのも issue だけで、文書の一覧には、続く 2 周のレビューで漏れか誤りが 4 件見つかった。
入力の足りない所もあった。share の直下へ送る形は、レビューが挙げるまで測っていなかった。
この節に置いたのは、することが「変更前後の出力を全行 diff する」と同じで、増えるのが「差を一覧の行に当てはめる」だけのため。

## 依存を上げるバージョンを選ぶ時点も発動点にした (2027-01-02, dotfiles retro 1274)

dotfiles issue 1263 (bubbletea を上げた作業) では、上げるバージョンとして、前の日に引いたリリースの一覧の最新を選び、承認を求めた。その約 4 時間前に、次のバージョンが出ていた。
checklist の「実行環境を変えたら、変更前後の出力を全行 diff する」の節へ「承認を求める直前に一覧を取り直す」を足した。ところが、依存についての発動点は「依存を足す・上げる commit を作る」だけだった。
承認は commit より前に求めるので、足した項がその場面で読まれない (反証レビューの指摘)。
発動点に「依存を上げるバージョンを選ぶ」を足したのは、承認を求める前の時点で節を開くためだ。「commit を作る」の 1 つにまとめると、足した項が読まれる時点は commit まで遅れる。
checklist の項が挙げる「比べる相手」を選ぶ場面は、発動点に入れていない。常時読み込みの残りが 106 字しか無く、実際に起きたのも上げるバージョンを選ぶ場面だった。
