# 1146 (feat): bin/land が、push する木を最後に通った検査が見ていたかを確かめる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

retro で 5 回破られた「最後の編集の後に CI と同じ検査を回す」(と、検査の rc を見ずに push した 2 回) を道具に移す (1136 の調べ)。

## 背景 (1136 の調べ)

`verify-execution-not-just-exit-code.md` の「最後の編集の後に、変更したファイルを実際に検査する gate (CI と同じ lint・テスト) を回す」は、
番号 700 以上の retro で 5 回破られた (786・822・846・872・1004)。同じ形で、検査の rc を見ずに push した retro が 2 本ある (908・947)。どれも、検査を回していないか、回した後に編集・rebase した木を push し、master の CI を赤くした。

- 786: go.mod に replace を足して `make test-lint` を回さずに push
- 822: コメントだけの変更で `make test-lint` を回さず、PACKAGES.md が古いまま push
- 846: 新しい package の doc が無く `test-go-packages-index` が赤のまま push
- 872: rebase で他人の変更を取り込んだ後、検査を回し直さずに push
- 1004: module の lint・test だけを回し、root の `test-lint` を回さずに push
- 908・947: lint を回したが、その rc を見ずに push (`make lint > log; …; git push`)

push の入口は今は `bin/land` に寄っている (1133)。`bin/land` は push の前に検査を回すかを呼んだ側の `--check` に任せていて、何も渡さなければ検査なしで push する。
回した検査がどの木を見ていたかは、どこにも残らない。

## 対応方針

`bin/land` が push する前に、「自分の commit の木を、最後に通った検査が見ていたか」を確かめる。

- **記録する木**: 検査が緑で終わったとき、その run が見た作業ツリー全体の木 (tracked と untracked を、指紋と同じく `tmp/` と ignored を除いて、一時の index に書いた `git write-tree`) を、
  git の common dir の下の 1 か所に追記する (worktree をまたいで読めるように。どの worktree で・どの target で回したかも書く)。待ちの前後で指紋が変わった run は記録しない。
  memory の手順 (root の `make test` を緑にしてから commit する) では、検査の時点の木は未 commit だが、その後に全部を commit すれば `HEAD^{tree}` と同じ木になる
- **記録する検査**: root の `make test` と、memory が許す代わりの組 (module の lint / test に加えて `make test-lint test-unused-excluding-tests test-dupscan-gate`) の両方。
  代わりの組は複数の target なので、全部が同じ木で緑になったときだけ記録する
- **照合する木**: rebase の前の自分の `HEAD^{tree}`。rebase で他人の commit を取り込んだら、取り込んだ後の木は記録と比べず、`--check` の扱い (取り込みがあったときだけ回す) に任せる。
  `--check` を渡さずに取り込みがあったときは、取り込んだ commit と自分の commit の組み合わせを誰も検査していないと出す (止めはしない。872 の形はこれで出る)
- **文書だけの例外**: 照合する木と記録の木の差が、文書だけ (memory の例外「README など文書だけ」) なら通す。
  `.md` 全部ではない。`_claude/rules`・`_claude/skills`・`agents` の md は make test の検査 (`test_agents_index.sh`・`test_claude_md_compact_fidelity.sh`・`test_claude_links_complete.sh` など) の対象なので例外に入れない。
  例外のパス (issues/・docs/・README.md など) の一覧は着手時に make test が読む md を数えてから決める
- 記録が無いときは、最後に緑になった木と自分の木の差 (ファイルの一覧) と、回すコマンドを出す
- 検査を回さずに push してよい場面 (検査そのものが壊れていて直すための push など) のために、理由を書かせる引数 (`--untested '<理由>'`) を用意し、理由を land の出力に残す

## 検出しないもの (意図的)

- `bin/land` を通らない push (手で打つ `git push`・取り込みの係)
- 緑だった検査が、CI の検査を全部含んでいるか (CI だけの workflow・paths filter の検査)。CI と手元の差は `use-ci-log-for-ci-inspection.md` の範囲
- 記録を書き換える・別の木の記録を写すような意図的な迂回

## 決定 (ユーザー決定 2026-12-03)

- 記録が無いときは push の前で止める (rc=1。worktree は残る)。止めたくない場面は `--untested '<理由>'` で通す。
  memory `ci-cost-push-trigger-only.md` の「CI の赤で止めず知らせるだけ」は CI の話で、push の前の手元の確かめには当てない

## 受け入れ条件

- [x] 緑の `make test` の後に全部を commit して land すると通る (未 commit の木で記録しても、commit した木と照合して一致する)
- [x] memory の代わりの組 (module の lint / test + `make test-lint test-unused-excluding-tests test-dupscan-gate`) が全部緑の木でも通る
- [x] issues/ の md だけを足して land しても通る。`_claude/rules` の md・docs/ の md・root の README.md を変えたら通らない (README は 2 周目のレビューで外した)
- [x] 検査の後に .go / .sh を 1 行変えて land すると、差のファイルが出る 、push の前で止まる (rc=1)
- [x] 赤だった検査・指紋が変わった run の木は記録されない
- [x] rebase で取り込みがあり `--check` が無いとき、組み合わせが未検査だと出る
- [x] `--untested '<理由>'` で通り、理由が出力に残る
- [x] 記録の照合・文書だけの例外の判定を外す変異で、テストが赤になる
- [x] `bin/land --help` と `.claude/rules/worktree-per-session.md` の land の行に、この確かめを書く

## 進捗

- 実装 (commit「feat(land): push する木を最後に緑で終わった検査が見ていたかを確かめる (1146)」と「fix(land): 1146 の敵対的レビューの指摘を直す」):
  - `scripts/verified_trees.sh` を足した。`run <label> -- <cmd>` が検査を包み、緑で、走っている間に指紋が変わっていなければ、検査の前に取った作業ツリー全体の木を
    git の共通 dir の `verified-trees` に記録する。`check <tree> <base>` で照合する
  - root の Makefile: `test` (test-guarded)・`test-lint`・`test-unused-excluding-tests` を run で包み、`make test-module M=src/<m>` (module の lint と test) を足した
  - `bin/land` の段 1.5: rebase の前の `HEAD^{tree}` を照合し、無ければ差のファイルと回すコマンドを出して rc=1 で止める。`--untested '<理由>'` で通し、理由を出す。
    取り込みがあり `--check` が無いときは、合わせた木を誰も検査していないと出す
  - 文書だけの例外: issues/ の md・.keep・audit-log。docs/ と root の README.md は入れない (issue のパスの参照を tests/issues/test_issue_path_refs_not_stale.sh が repo 全体で見て、
    CI の Tests が回す)。`_claude/` の md・各 dir の README.md も入れない
  - 代わりの組 (test-lint・test-unused-excluding-tests・test-dupscan-gate・module) は、差に Go の module の変更が 1 つ以上あり、module の外の差が文書だけのときに限る。変えた module を go.mod の replace で使う module も求める
  - memory `make-lint-test-before-commit.md` の代わりの組の module の lint / test を `make test-module M=src/<dir>` で回すよう直した
    (`make -C` を直に打つと記録が残らず land が止まる)
- テスト: `tests/bin/test_land.sh` の 21 節 (検査の記録 15 場面)、`tests/scripts/test_verified_trees_wiring.sh` (Makefile の包みと包んだ先のコマンドの実在)。
  既存の land の場面は、打つ直前の木を記録する補助 (`land`) を通し、照合だけを見る場面は `land_raw` で打つ
- 変異 (mutate-verify、どれも rc=0 で、狙ったケースが赤):
  1. 記録の照合で木を見ない → 検査の後に .sh を変えた land が通る
  2. 文書だけの判定を常に真 → `_claude/rules` の md の land が通る
  3. Makefile の test-lint の包んだ先の空白を落とす → 配線のテストが赤
  4. 代わりの組の「module の外の差」の判定を外す → module の外の変更の land が通る
  5. run の指紋の照合を外す → 走っている間に書き換えて元に戻した木が記録される

### 敵対的レビュー (opus 1 本、2026-12-03)

P1 2 件 / P2 5 件 / P3 9 件。P1・P2 は全部直した。

- P1 Makefile の test-lint の行で、包んだ先のコマンドと最初の target の間の空白が落ちていた (Edit の置換で末尾の空白が消えた)。`make test` と CI の Lint が常に赤になり、
  記録が書かれない → 直し、配線のテスト (上) を足した。最後の編集の後に make test を回していれば出た形で、このゲートが防ぐ形そのもの
- P1 代わりの組が、module を変えていない変更 (shell・hook・Makefile) にも当たった → module の外の差が文書だけのときに限った
- P2 `docs/` の md は issue のパスの参照の検査で赤くなりうる → 文書の例外から外した
- P2 `issues/` の md 以外 (.sh・.yml) も文書に数えていた → md・.keep・audit-log に絞った (issues.yml の stray の判定と同じ形)
- P2 共有の module (testwait など) を変えたとき、replace で使う module を求めなかった → 辿って求める
- P2 21f の後半が空の検査だった → 記録の木を検査の前に取る形 (下の P3) に変え、走っている間に書き換えて元に戻す手順にした (変異 5)
- P2 test_land.sh が Makefile の配線を通らない → 配線のテストを足した
- P3 で直したもの: 記録の木を検査の前に取る (指紋を比べた後の編集が記録に入らない)、日本語のパスを `core.quotePath=false` で読む、
  `M=./src/x` の label を揃える、git の外では検査を回して記録だけを飛ばす、skip-worktree / assume-unchanged の印があると記録しない、消した module を求めない
- P3 で記録だけにしたもの:
  - `mutate-verify-list` などの判定は無い (対象外)
  - 記録を並行で詰めると行が消える (偽の赤の向き。4000 行で詰める処理はテストに無い)
  - 文書だけの判定は新しい方から 50 本まで (偽の赤の向き)
  - `git_location_env_unset` が検査のコマンドにも効く (GIT_DIR を持ったまま make test を回すと別の repo を見る方が害が大きい。`git -c` を注入する呼び出し元は見つからなかった)
- 検証: worktree で root の `make test` を回した (2026-12-03、最後の commit「fix(land): verified_trees.sh の pipefail 下の `| grep -q` を here-string にし、…」の木)。
  1 回目は自分の変更の赤が 2 つ出た (test-pipefail-grep-q が verified_trees.sh の `| grep -q` 4 か所を落とした / test_run_make_targets_parallel.sh の配線の検査が
  run で包んだ test-lint を知らなかった)。直した後の 2 回目は test-instruction-budget だけが赤 (他の repo の層 jiikko/dropbox-multi-video-player-electron が
  OTHER_REPO_RESERVE を 7 字超えている。この変更と関係なく、着手前から赤)。そのため `test` の記録は書かれず、land は `--untested` に理由を書いて通した

### 敵対的レビュー 2 周目 (opus 1 本、直した差分に対して)

P2 3 件 / P3 6 件。P2 は全部直した。

- P2 代わりの組に `test-dupscan-gate` が入っていなかった (make test と CI は module をまたいだ写しを落とすのに、代わりの組では回らない) →
  Makefile の `test-dupscan-gate` を run で包み (本体は `test-dupscan-gate-run`)、代わりの組の条件に足した。memory の組にも足した
- P2 `make test TEST_SHARD=1/2` や `GO_PROJECT_DIRS=…` のように命令行で変数を上書きした run も `test` として記録していた → MAKEFLAGS に `M` 以外の変数の代入があれば記録しない
  (GNU Make 3.81 の MAKEFLAGS は `s -- FOO=1 M=src/x` の形。実測)
- P2 root の README.md を文書に数えていた (docs/ と同じく、issue のパスの参照の検査が repo 全体を見る) → 外した
- P3 で直したもの: 配線のテストで label を完全一致で照合する (`module:` の前方一致では label の崩れを通す)、replace の `( … )` の形のテスト、
  指紋を取ってから木を取るまでの隙間 (木を取った後に指紋を取り直して比べる)、git の外と assume-unchanged の印の場面のテスト
- P3 で記録だけにしたもの: untracked のファイルが記録の木に入って照合が赤くなる (land は untracked があると先に止まるので届かない)、
  test-runtime の中で Go を動かすテスト (tests/glogx/・tests/pro-con/ の e2e) は代わりの組で回らない (memory が許した組の射程。verified_trees.sh の冒頭に書いた)
- 変異 (mutate-verify、どれも rc=0 で狙ったケースだけが赤):
  6. MAKEFLAGS の上書きで記録を飛ばす分岐を外す → 「make の変数を上書きした run の木は記録しない」が赤
  7. 代わりの組の test-dupscan-gate の条件を外す → 「代わりの組で test-dupscan-gate が欠けると止まる」が赤
  8. DOC_RE に README.md を戻す → 「記録の後に README.md を足すと止まる」が赤

### 敵対的レビュー 3 周目 (opus 1 本、2 周目の修正に対して)

P1 1 件 / P2 3 件 / P3 3 件。P1・P2 は全部直した。CI の DUPSCAN_GATE_FLAGS の受け渡しと入れ子の run は壊せなかった。

- P1 make の 1 文字のフラグを見ていなかった。`make -n test-dupscan-gate` は `+` の行だけを走らせ、内側の make は表示だけで rc=0 になり、記録される。
  `make -i test` は赤を無視して rc=0 で記録される (test・test-lint・module は 1 周目から、test-dupscan-gate は 2 周目の `@+` から) →
  MAKEFLAGS の 1 文字のフラグ (`-` の無い 1 語目か `-` 1 つの語) に n・t・q・i・e があれば記録しない。GNU Make 3.81 の実測の形: ` --no-print-directory -n`・`sn -- M=x`・` - --jobserver-fds=3,4 -j`
- P2 `TEST_SHARD:=1/2` の形を見ていなかった → `--` の後の `NAME:=`・`NAME::=` も上書きに数える
- P2 環境変数での上書き (`DUPSCAN_GATE_FLAGS='-base HEAD' make test-dupscan-gate`・GOFLAGS) → `-e` はフラグで拾う。`-e` 無しの環境の経路は make の命令行に出ず見分けられないので、
  verified_trees.sh の「検出しないもの」に書いた
- P2 bin/land の止まるときの案内・冒頭の説明・check の出力文に test-dupscan-gate が無かった (案内どおりに回しても land がまた止まる) → 足した。refresh-on-session でも同じ 5 か所を見つけていた
- P3 で直したもの: 「git の外」のテストで、置き場が git の外であることと、外の枝の warn を確かめる / 配線のテストで test-dupscan-gate-run の target の実在を見る / フラグと `:=` のテストを足した
- 変異 9: フラグの文字の判定を外す → 「MAKEFLAGS=' --no-print-directory -n' の run の木は記録しない」が赤 (mutate-verify rc=0。同じ木を使う後続の場面も、先の場面が記録したので巻き添えで赤)

### 敵対的レビュー 4 周目 (opus 1 本、3 周目の修正に対して)

P1 1 件 / P2 1 件 / P3 2 件。P1・P2・P3-1 を直した。

- P1 3 周目の awk は変数を `--` の後でしか見ていなかった。フラグが 1 つも無いと MAKEFLAGS は `M=src/x X=1` の形で `--` が付かない (実測) ので、
  `make test-module M=src/x GOFLAGS=-run=X`・`make test-dupscan-gate DUPSCAN_GATE_FLAGS='-base HEAD'` が記録されていた (2 周目の判定は拾っていた。3 周目で入れた退行) →
  語の位置でなく形で判定する (代入の形の語は位置に関係なく変数に数える)
- P2 命令行の `MAKEFLAGS=--dry-run` は長い形のまま入り、見ていなかった → `--dry-run`・`--just-print`・`--recon`・`--touch`・`--question`・`--ignore-errors`・`--environment-overrides` を数える
- P3 `M:=src/x` を上書きに数えていた (偽の赤) → M の除外を `:=` にも広げた
- P3 記録しただけ: P1 を直したので、CI の `make test-dupscan-gate DUPSCAN_GATE_FLAGS=…` は毎回「記録しない」の warn を 1 行出す (rc は変わらない。CI の記録は使わない)
- テストの場面を、同じ木を引き継がない形 (場面ごとに未追跡のファイルを置き、`check` で照合) にした。3 周目の形は前の場面が記録した木を後の場面が引き継ぐので、
  後の場面が単独で赤になるかを示せなかった (変異 10 で、狙った場面より前の場面が先に落ちた)
- 変異 11: 長い形の判定から `--dry-run` を外す → その場面が赤。変異 12: 代入を `--` の後だけで見る (3 周目の形に戻す) → 「MAKEFLAGS='TEST_SHARD=1/2'」の場面だけが赤

### 敵対的レビュー 5 周目 (opus 1 本、4 周目の awk に対して)

P1 1 件 / P2 1 件 / P3 1 件。偽の赤は、普通の形 (`make test`・`-s`・`-j4`・`test-lint`・`test-module M=src/glogx`・`M=./src/glogx`・`-w`・`-B`・`-I /x` など) では出なかった。

- P1 make は長い形のフラグを途中までの綴りでも受け付ける。命令行の `MAKEFLAGS=--dry` などはそのまま 1 段目の MAKEFLAGS に入るので、
  完全な名前の照合では `--dry`・`--tou`・`--ign` が素通りし、検査していない run が記録された → 名前の前方一致で数える
- P2 環境変数の `MAKEFLAGS=--env` は `-e` が効いたまま `--env` の形で残る (`--dry` などは make が `n` に直す) → P1 の前方一致で塞いだ
- P3 命令行の `MAKEOVERRIDES=` で変数の上書きを MAKEFLAGS から消せる → わざと書かないと起きないので、verified_trees.sh の「検出しないもの」に書いた
- 変異 13: `dry-run` を完全一致に戻す → 「MAKEFLAGS='--dry'」の場面だけが赤 (mutate-verify rc=0)
- 6 周目は回していない。直したのは長い形の判定の 1 か所で、場面と変異で確かめた。MAKEFLAGS の判定は 3〜5 周目で同じ箇所を 3 回攻め、普通の形の偽の赤は出ていない
