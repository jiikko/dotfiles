# 1252 (perf): CI を速くする案 (runner を待つ時間と、Tests・Go の job の実行時間)

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-31〜）

起票日: 2026-12-31

## 概要

ユーザーの依頼 (2026-12-31): CI を速くしたい。何ができそうかを考えて issue に書く。

- CI が遅い最大の原因は、macOS の runner が付かないこと。job を起動した 1,432 回のうち、走ったのは 596 回 (42%) だけだった
- GitHub Actions の担当者は 12-13 に、利用が増えて Mac が足りないと[説明している](https://github.com/community/community/discussions/211885#discussioncomment-20363545)。1 月に増やし、public の repo は 1〜2 月でおおむね元に戻る見込み (予定は変わりうるとも書いている)
- runner がすぐ付く日は、Tests の rest (13.0 分) が終わるまで結果が出そろわない。ほかの 3 つの job の約 2 倍かかっている (案 2b を入れる前)

勧める順は次のとおり。1 と 2 は 2026-12-31 に入れた (結果は「進捗」)。

1. 案 1 (`make` の起動を軽くする)。変更が小さく、手元の `make` も速くなる
2. 案 2b (Tests の組を所要で釣り合わせる)。1 と合わせると、runner がすぐ付く日は結果が平均 2 分早く出そろう (試算)
3. job を減らす案 (2c・3) と ubuntu へ移す案 (5) は、2 月末に待ちを測り直してから決める。どれも失うものがあり、今の記録に当てはめても結果はほとんど早くならない

待ちを減らす案の決定は [1225](1225-chore-ci-macos-runner-wait.md) に書く (B と D が未決)。この issue には見積もりだけを置く。

## 実測

対象は 2026-12-22 20:34〜12-30 06:05 (JST) に作られた 499 run で、案 1 と 2b を入れる前の値。測り方は末尾の節に書く。

### runner の待ち

| `xcode-27` の job を起動した結末 | 回数 | 割合 |
|---|---|---|
| runner が付いて走った | 596 | 41.6% |
| 14 分以上待っても付かず、打ち切られた | 546 | 38.1% |
| run が取り消された (後の push など) | 280 | 19.6% |
| 14 分たつ前に、付かずに終わった | 10 | 0.7% |

- 1 回目の起動で runner が付くのは約半分 (取り消された run を除く 575 回のうち 297 回)
- 1 回目の起動で付いた job の待ちは中央 12.0 分・p90 79.1 分 (取り消された run の分も含む 366 本)
- 取り消しの無い 38 push のうち、1 回目の起動だけで全部緑になったのは 7。起動し直したものを含めると 26
- 同じ 38 push のうち、1 回目の起動で全部の job に runner が付いたのは 8。Go の job を全部無くしても 9、Tests の 4 job だけにしても 11 にしか増えない
- 同じ持ち主の macOS の job が同時実行の上限 (5 本) に達していた時間は約 10 分だけで、上限は原因ではない (1225 と同じ結論)
- ubuntu の job (82 本) の待ちは中央 2 秒・p90 3 秒
- 付く率は時刻で違う (取り消された run を除いて、JST の 0〜7 時 26%・109 回、12〜15 時 69%・108 回)。日ごとの偏りは残る
- 同じ打ち切りは 11 月から別の利用者も報告している
  ([211885](https://github.com/orgs/community/discussions/211885)・[212075](https://github.com/orgs/community/discussions/212075)・[215053](https://github.com/orgs/community/discussions/215053))

### 実行時間 (成功した job)

| job | 本数 | 中央 (分) | p90 (分) |
|---|---|---|---|
| Tests rest | 39 | 13.0 | 14.8 |
| bench-tmux | 17 | 11.1 | 12.6 |
| ja-writing の test | 6 | 10.3 | 14.3 |
| Tests heavy | 36 | 7.2 | 8.3 |
| Tests rest2 | 44 | 6.8 | 8.1 |
| Tests self | 42 | 6.6 | 7.8 |
| Lint | 47 | 3.5 | 4.1 |
| unused | 14 | 2.4 | 2.6 |
| dupscan gate | 12 | 1.1 | 1.3 |

- rest だけが長いのは、並列腕の半分に加えて直列腕 (`SERIAL_TEST_DIRS`) を全部持つため。直列腕と bats は約 290 秒かかる
- Go の job の中央は lint 38 秒 (108 本)・test 53 秒 (111 本)。どちらも、そのうち約 25 秒は checkout や Go の準備にかかる
- `make` は起動するだけで手元の 1.35 秒を使い、1.2 秒は `scripts/discover_shell_scripts.sh` の分。CI では 1 回に 3.3〜6.3 秒かかる (rest のログ 6 本で、最初の出力までの時間を起動 2 回で割った値)

## 案

push から全部の結果が出そろうまでが何分縮むかを、2 つの集まりで試算した。

- 7 push: 1 回目の起動だけで全部緑になったもの (中央 18.9 分)
- 26 push: 起動し直して緑になったものも含む (中央 32.2 分)

値は平均で、括弧の中は「1 分以上縮む push の数 / 1 分以上延びる push の数」。job の開始時刻は記録のまま動かさず、所要だけを変えた。job が減って runner が付きやすくなる分は入れていない。
「今」は案 1 と 2b を入れる前の形 (Tests は heavy・self・rest・rest2 の 4 job) を指す。

| 案 | 7 push | 26 push | macOS の job (今は 814) | 見直す決定 |
|---|---|---|---|---|
| 1. `make` の起動を軽くする | 0 分 | 0.3 分 (6/0) | 変わらない | 無し |
| 2a. rest と rest2 の間でテストを振り直す | 1.2 分 (4/1) | −0.4 分 (5/8) | 変わらない | 262 の D |
| 2b. self にも振る (1 と一緒に入れた値) | 2.0 分 (5/0) | 0.5 分 (11/8) | 変わらない | 262 の D |
| 2c. Tests を 3 job に減らす | 0 分 (2/2) | 2.8 分 (7/8) | 734 (−10%) | 1107 のユーザー判断 |
| 3a. Go の lint と test を 1 つの job にする | 0 分 | 0 分 | 680 (−16%) | 1225 の B (未決) |
| 3b. Go の workflow 31 本を 1 本にまとめる | 0 分 | 最大 2.8 分 (2/0) | 579 (−29%) | 1225 の B (未決) を広げる |
| 3c. Lint を Tests の self に入れる | 0 分 | 1.3 分 (5/5) | 734 (−10%) | 1225 の B (未決) を広げる |
| 4. bench-tmux と ja-writing の test を軽くする | 0 分 | 0.1 分 (1/0) | 変わらない | 無し |
| 5a. Go の lint を ubuntu へ移す | 0 分 | 0 分 | 682 (−16%) | issue 133 |
| 5b. Lint・unused・dupscan gate を ubuntu へ移す | 0 分 | 1.9 分 (5/0) | 692 (−15%) | issue 133 |

- 2c の 2.8 分のうち 2.2 分は、rest2 だけが約 1 時間遅く終わった 1 push の分
- macOS の job の数は、記録の push の差に今の `paths` を当て直した 80 push の合計。48 push は Tests と Lint の 5 本しか起動せず、Go の job があるのは 22 push だけ。Go の job の約半分は `_go-project.yml` を変えた 2 push に集まる

### 1. `make` の起動を軽くする

**入れた (2026-12-31)。** 入れる前の `Makefile` は `SHELLCHECK_FILES` と `YAML_FILES` を `:=` で書いていて、どの target でも `make` を起動するたびに全ファイルを調べた。`=` に替えて、使う target (`test-shellcheck` と YAML の検査) だけが調べるようにした。

| 手元の実測 (14 コア) | 今 | 変更後 |
|---|---|---|
| Lint の 30 target を 3 並列で回した CPU 時間 / 所要 | 171.5 秒 / 87 秒 | 107 秒 / 67 秒 |
| Tests self の 45 本の CPU 時間 | 352 秒 | 210 秒 |

- CI での所要は未実測。runner は 3 コアで、CPU 時間がそのまま所要に出やすい。上の表では Lint が約 1 分、self が約 2 分縮むと置いた
- rest の重いテスト 27 本は本物の `Makefile` を起動しないので縮まない。rest の job が自分で起こす `make` は 6 回で、その分の 20 秒ほどは縮む見込み
- `tests/selftest/test_enumerations_are_derived.sh` が `YAML_FILES := …` の字面を grep しているので、一緒に直す。ほかの 44 本は変更後も緑
- 手元の `make` も、この 2 つの変数を使わない target なら約 1.2 秒速くなる

### 2. Tests の組を、所要で釣り合わせる

**2b を入れた (2026-12-31。作りは「進捗」)。** 入れる前の `TEST_SHARD=k/n` は、並列腕のテストを名前の順で交互に振り、所要も、rest だけが直列腕を持つことも見ていなかった。CI のログの `[ok] <テスト> (N s)` から所要の一覧を作って読ませ、直列腕の分を引いてから振る。

- 2a: rest と rest2 の間だけで振る。最長の job は 13.0 → 約 9.5 分になるが、rest2 も 6.8 → 約 9.5 分に延びる。rest2 の runner が遅れて付いた push では、今より遅くなる
- 2b: self の空いた時間にも振る。self は nvim のほかは rest と同じ道具を入れている。heavy は道具が違うので触らない。最長の job は約 8.2 分、1 の後なら約 7.6 分になる
- 2c: rest2 を無くし、heavy・self・rest の 3 つに振る。heavy にも rest の道具を入れる。最長の job は約 10.3 分。rest を 2 つの job に分けた 1107 のユーザー判断 (2026-11-24) を戻すことになる

上の値は job ごとの中央から出した。所要の揺れを入れると、最長の job は 2a で 10.0 分、1 の後の 2b で 8.5 分、2c で 11.4 分になる (今は 13.0 分)。

- 262 の D は、所要で振り分ける案を「並列腕は 41 本 29 秒」を根拠に却下している。今の並列腕は 225 本で、rest の分だけで約 420 秒かかる。この根拠は成り立たなくなっている
- 2c をこれから採るなら、今の作りでは heavy のテストも組に振って job を 1 つ減らす形になる
- 失うもの: 所要の一覧を repo に持ち、ときどき作り直す手間がかかる。古くなると偏るが、一覧に無いテストを中央の値で振れば、テストは抜けない
- 試算はテストごとの所要の中央 (ログ 20 本) を 3 並列に詰めたもの。今の組で検算すると、suite の実測との差は rest で 1 秒、ほかの 3 つで 6〜19%
- [1107](done/1107-perf-ci-rest-job-near-timeout.md) は「次に rest が 15 分を超えたら検討」と残していて、今は 39 本のうち 3 本が超えた。同じ issue にある「直列腕を rest2 へ移す」だけなら約 11.1 分

### 3. job をまとめる

- 3a: `_go-project.yml` の lint と test を 1 つの job にする。lint が落ちても test を回す形にする
  - 失うもの: 片方だけの起動し直し
  - job の名前は `test` を残す (`scripts/ci_scope_miss.py` が `/ lint` と `/ test` で見分ける)。`tests/selftest/test_outside_files.sh` の期待値も直す
- 3b: 変わった module と、それを `replace` で使う module を 1 本の workflow が調べ、1 job が 10 分を超えない範囲で続けて回す。1 push の macOS の job は最大 73 本から 15 本になる
  - 失うもの: module ごとの run (`ci-log -w` で名指しする相手) と、1 module だけの起動し直し
  - 取り消しの単位も 1 つになり、次の push が別の module の検査まで取り消す。差の起点は `dupscan-gate.yml` と同じく「最後に成功した run の commit」にする
  - `src_<module>.yml` の `paths` には、module の外で見るファイルも並ぶ。手元の `make test-unit` もこの一覧からテストを選ぶ (`scripts/test_scope.py`)。
    そのため一覧の移し先を決め、`scripts/check_go_project_lanes.sh` も作り替える
- 3c: Lint の手順を Tests の self の job に入れる。起動の条件 (`paths-ignore`) は 2 つとも同じ。self は約 9.4 分に延びるが、今の rest より短い
  - self の job は 2b で無くなった。採るなら入れる先は rest2 か rest3 で、所要は測り直す
  - 道具が無いと skip して緑になる lint が 3 つある (`test-zsh-syntax`・`test-actionlint`・`test-ruby-syntax`)。今は `lint.yml` が道具の導入を確かめている。
    別の job へ移すなら、先に `test-bats` と同じく CI で道具が無ければ落とす形にする
  - 失うもの: Lint だけの起動し直しと、Lint の赤だけを先に知ること

### 4. 重い job を個別に軽くする

その job が走る push でしか縮まない。

- **bench-tmux** (11.1 分): `select_window_x100` は 1 周に 14 秒以上かかり、20 周の合計は測定の約 45% にあたる
  - 先に見るのは after-select-window の hook 4 本。`bench.yml` の注記 (2026-09-08) では、この計測の 91% を占める。軽くできれば、普段の tmux で window を切り替えるのも速くなる
  - hook で縮まなければ、1 周の切り替えを 100 回から 40 回に減らす (約 170 秒縮む計算)。過去の記録と比べられなくなり、予算 (`tests/tmux/bench_budgets.ci`) も決め直す
  - `bench.yml` の「最長 job が 10 分を超えたら shard 化を実装する」の条件は満たしている (17 本のうち 13 本)。shard に分けると macOS の job が増えるので、上の 2 つを先に試す
- **ja-writing の test** (10.3 分): `norace_tests.sh` が 281 秒かかる。テストの一覧を集めるのに 54 秒、18 本を 1 本ずつ回すのに 227 秒で、最長の 1 本は 96 秒。3 本ずつ回せば最大で約 130 秒縮む (計算)
- **Tests の重い 15 本**: 並列腕 225 本の合計の 44% を占める。上位は `test_land.sh` 212 秒、`test_av1ify_postcheck.sh` 190 秒、`test_ci_log_rerun.sh` 164 秒。
  手元で測った 9 本はどれも所要の 6 割以上が CPU 時間だったので、待ちを削るより、起動するプロセスを減らすほうが縮む見込み (未検証)

### 5. macOS でなくてよい検査を ubuntu へ移す

ubuntu の runner はすぐ付くので、移した検査の結果は待たずに出る。どちらも「CI は macOS だけ」(issue 133) の例外を増やす。

- 5a: Go の lint。Ubuntu 24.04 のコンテナ (8 CPU) に golangci-lint v2.15.0 を置き、`GOOS=darwin CGO_ENABLED=0` を付けて回した。31 module のうち 30 が違反 0 件で通り、所要は全部で 44 秒だった
  - `treefiler` の `*_darwin.go` にわざと未使用の関数を足すと検出した。`GOOS=linux` では型の解決に失敗する
  - 通らなかったのは `dupscan`。依存する tree-sitter が cgo を使うので、macOS に残す
  - 失うもの: cgo のファイル (`src/glogx/ime_tis_darwin.go`) を lint が見なくなる
  - 未確認: `make lint` のほかの検査 (`go vet`・`go_module_graph.sh`・ja-writing の `deadcode_check.sh`)
- 5b: Lint・unused・dupscan gate。`make test-lint` などが ubuntu で通るかは未確認

## 採らない案と理由

- **runner のラベルを `macos-15` か `macos-26` へ替える**: 付く率に差があるとは言えない。同じ持ち主の別の repo の job を、前後 60 分に起動した `xcode-27` の job と比べた。
  `macos-15` は 46% (24 本) で、同じ時間帯の `xcode-27` は 56%。`macos-26` は 56% (54 本) で、`xcode-27` は 55%。本数が少なく、小さな差は見分けられない
- **1225 の D (前の run を取り消さない)**: 取り消しの許容は [1000](done/1000-chore-ci-tests-bench-never-complete-under-push-traffic.md) のユーザー判断。再提起の条件は、master の赤に気づくのが遅れて実害が出たとき
- **runner が付かなかった job を GitHub の側から起動し直す** (`workflow_run`): [1230](done/1230-feat-ci-log-rerun-jobs-without-runner.md) が見送った。入れるならユーザーが決める
- **CI の並列度をコア数より上げる**: 1107 で試し、縮まずにテストが 3 本落ちた
- **brew で入れる道具をキャッシュする**: ダウンロードは 1 job に約 10 秒で、残りは展開と brew の起動。キャッシュで省けるのはダウンロードの分だけ
- **Tests・Lint を `paths` で絞る / self-hosted / 大きい runner**: 1225 の結論のまま

## 測り方

案を入れた後と 2 月末に、その時点の直近 1 週間の run を同じ形で集計する。

- `gh api "repos/jiikko/dotfiles/actions/runs/<run_id>/jobs?filter=all&per_page=100"` を run ごとに取る
- 走った job は `runner_id` が 0 でなく `steps` が空でないもの。待ちは `started_at − created_at`、所要は `completed_at − started_at`
- 起動し直した run には前の回で成功した job が同じ `started_at` のまま載る。`(run_id, name, started_at)` で重複を除く
- 比べる値は、1 回目の起動で付く率 (今は 52%)、待ちの中央 (今は 12.0 分)、Tests の 4 job の所要

## 進捗

- [x] 実測と案の整理 (2026-12-31)
- [x] 反証レビュー (2026-12-31、サブエージェント 1 体)。指摘 16 件と追加の案 2 件 (3c・5b) を裏取りして全部反映し、勧める順を変えた
- [x] 1 を入れ、CI の Lint と self の所要を前後で比べる (2026-12-31。commit「perf(make): lint の対象を探す script を、一覧を使う target でだけ走らせる」)
  - 手元の `make` の起動は 1.17 → 0.02 秒
  - CI は 1 回分の値 (run 52895395490・52895395675)。self の job は 6.6 分 (前の 44 本の最短は 4.0) → 3.5 分。前に 20 秒以上かかっていた自己テスト 10 本の合計は 557 → 255 秒。
    同じ run のほかのテスト 44 本は 1.06 倍だったので、runner の速さの差ではない
  - Lint は 3.5 → 2.7 分。前の 47 本の揺れ (2.3〜4.3 分) の中なので、効果とは言い切れない
- [x] 2b を入れる (2026-12-31)。`scripts/ci_test_shard.py` が、CI の所要の一覧 (`tests/ci_test_seconds.tsv`) から、どのテストをどの job が回すかを決める
  - 案では「self の job の空きに詰める」だったが、self の job そのものを無くした。自己テストを rest の並列腕に混ぜ、3 つの job (rest・rest2・rest3) に振る。job の数は 4 のまま。
    所要の試算は同じで、self のための別の target と検査の例外が要らなくなる。「仕組みのテストは CI だけで毎回回す」(2026-12-06 のユーザー指示) は変えていない
  - 3 つの job に入れる道具は同じにした。一覧を作り直すとテストは job の間を移るので、道具の足りない job に入ると skip して緑になる。self が省いていた nvim の準備は中央 8 秒
  - `scripts/check_ci_test_shards.sh` (make test-lint) を作り直した。各 job が打つ `make` を `make -n` に渡して、その job が回すテストの一覧を取り、
    合わせると `tests/` の全部を 1 回ずつ回すかを見る。前は組の番号 (1/n〜n/n) だけを見ていて、並列腕に除外を足す・heavy の job を消す・rest の入口から腕を外す、のどれも通っていた
  - 検査・道具・`Makefile`・`tests.yml`・所要の一覧をわざと 70 通りに壊し、全部赤になることを確かめた
  - 反証レビューを回した (サブエージェントを 1 体ずつ)。どの回も、今の workflow で「どの job でも走らないテスト」と「2 回走るテスト」は 0 本だった
    - 1 回目の指摘は 6 件で、4 件を直した。採らなかったのは次の 2 件
      - 「step の `if:` を `matrix.group` で絞って、組の片方にだけ道具を入れる形を検査が見落とす」: 今の workflow に無い形で、式の評価が要るので検査しない。検査の冒頭の「検出しない形」に書いた
      - 「負荷で落ちた記録のある 5 本 (1161・1210) が同じ job に入る」: 起きるかは推測で、一覧を作り直すと組は変わる。1161 に書いて、CI で再発したら見る
    - 2 回目は、検査が緑のまま抜ける書き方が 5 通り見つかった (matrix の軸・heavy の行の変数・直列腕だけの job・値が一覧の key・テストの step の `if:`)。
      検査が workflow を字で読み、組の番号などの形だけを見ていたのが原因なので、形の規則を足さずに、上の「job が回すテストを比べる」作りへ替えた。
      key の順番が違うだけで落ちる誤りと、`refresh` が同じ名前の 2 行目の所要で上書きする誤りも直した
      - 採らなかったのは次の 2 件
        - 「組の job の 1 つにだけ `timeout` などの key を足すと落ちる」: 道具の key かどうかを検査は見分けられないので、落ちるままにした。要るときの直し方は検査の冒頭に書いた
        - 「`exclude` で job を減らしても緑」: GitHub の仕様では `include` の entry は `exclude` の後に足されるので、job は減らない
          ([workflow の構文](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idstrategymatrixexclude))。
          今の検査は `include` のほかの key を全部断るので、書けば落ちる
    - 3 回目は、作り直した検査を攻めさせた。指摘は 9 項目。検査が緑のまま「どの job も回さないテスト」を作れる形が 3 通り、「2 回走るテスト」を作れる形が 1 通りあった
      - bats を heavy の job へ移すと、heavy には bats を入れていないので `test-bats` が skip し、`.bats` の 4 本がどこでも走らない。
        CI で bats が無ければ `test-bats` を落とすようにした。job の分け方をどう書いても、走らなければ赤になる
      - job の `if:`、`tests/` の下の dir を symlink に替える形、matrix の外の job・step で `make` を打つ形は、検査が落とすようにした
      - runner に `fails=$(mktemp)` がもう 1 つ増えると、検査の中でテストが本当に走る。最初の `fails=$(mktemp)` の手前までしか評価しないように直した
      - 採らなかったのは次の 3 件
        - 「`.bats` の本数と、直列の runner がループの中で飛ばすテストを見ない」: 前からの runner の作りで、job の分け方の検査では見ない。検査の冒頭の「検出しない形」に書いた
        - 「runner と `$(MAKE)` を同じ行に書くと、`make -n` でもテストが走る」: GNU make の仕様で、今の `Makefile` にその形は無い。`scripts/lib/recipe_tests.sh` の注記に書いた
        - 「`tests="$$(find …)"` と引用符で囲むような、意味の同じ書き換えで落ちる」: 赤になるだけで、漏れは生まない。`Makefile` の runner の注記から、直す場所 (`scripts/lib/recipe_tests.sh`) へ辿れるようにした
    - 4 回目は、3 回目の指摘を直した所だけを攻めさせた。指摘は 7 項目で、5 項目を直した
      - 3 回目の直しで入れた誤りが 2 つあった。どちらも直した
        - 探す字を緩めたので、名前の近い `test-zsh-syntax` を構文の検査に数えていた。構文の検査がどの job でも走らない形を通し、正しい形 (3c のように Lint を足す) を落としていた
        - make と書いた行を全部数えていたので、コメントに make と書くだけで落ちた。make で始まる行だけを数えるようにした
      - 足した自己テストに、守る対象を壊しても緑のままの所が 3 つあった。壊すと結果が変わる入力に替えた
      - 採らなかったのは次の 2 件
        - 「`needs` の先の job が `if:` で飛ぶと、テストの job も全部飛んで緑になる」: 今の workflow に `needs` は無い。検査の冒頭の「検出しない形」に書いた
        - 「`tests/` の中を指す別名の symlink を置くと落ちる」: 赤になるだけで、漏れは生まない。今の `tests/` に symlink は無い
      - 5 回目は回していない。4 回目の直しは、元に戻す・数える範囲を狭める・テストの入力を替えるだけで、判定を足していない。
        指摘にあった形と、前の 2 回の指摘の形 22 通りを読ませて、結果を 1 つずつ確かめた
- [ ] 2b の後の Tests の 4 job の所要を、前と比べる
- [ ] 3 つの組で成功した run から、所要の一覧を作り直す (`scripts/ci_test_shard.py refresh`)。今の一覧は 12-29 のログ 16 本の中央の値で、案 1 の前の所要
- [ ] 2 月末に runner の待ちを測り直す。戻っていなければ、2c・3・5 を採るかをユーザーが決める

## 関連

- [1225](1225-chore-ci-macos-runner-wait.md): 待ちを減らす案の決定
- [262](pending/262-perf-test-suite-speedup-plan.md): 直列腕を減らす・分ける案 (着手条件待ち) と、所要で振り分ける案の却下 (D)
- issue 133: CI は macOS だけで回す
