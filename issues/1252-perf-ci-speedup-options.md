# 1252 (perf): CI を速くする案 (runner を待つ時間と、Tests・Go の job の実行時間)

起票日: 2026-12-31

## 概要

ユーザーの依頼 (2026-12-31): CI を速くしたい。何ができそうかを考えて issue に書く。

- CI が遅い最大の原因は、macOS の runner が付かないこと。job を起動した 1,432 回のうち、走ったのは 596 回 (42%) だけだった。こちらで変えられるのは、runner を待つ job の数
- 実行時間では Tests の rest が 13.0 分で、ほかの 3 つの job の約 2 倍かかる。runner がすぐ付いた push でも、rest が終わるまで結果が出そろわない
- 勧める順は 1 (`make` の起動) → 2a (rest と rest2 の釣り合い) → 3a (Go の lint と test を 1 つの job に)。1 と 2a は今の決定を変えないので、すぐ始められる

待ちを減らす案の決定は [1225](1225-chore-ci-macos-runner-wait.md) に書く (B と D が未決)。3 は 1225 の B を広げる案で、この issue には見積もりだけを置く。

## 実測

対象は 2026-12-22 20:34〜12-30 06:05 (JST) に作られた 499 run。測り方は末尾の節に書く。

### runner の待ち

| `xcode-27` の job を起動した結末 | 回数 | 割合 |
|---|---|---|
| runner が付いて走った | 596 | 41.6% |
| 14 分以上待っても付かず、打ち切られた | 546 | 38.1% |
| run が取り消された (後の push など) | 280 | 19.6% |
| 14 分たつ前に、付かずに終わった | 10 | 0.7% |

- 1 回目の起動 943 回で runner が付いたのは 366 回。取り消しを除いた 785 回の 47% にあたる。付いた job の待ちは中央 12.0 分・p90 79.1 分
- Tests が起動した 81 push のうち、起動し直さずに全部の run が緑になったのは 7 push
- 同じ持ち主の macOS の job が同時実行の上限 (5 本) に達していた時間は約 10 分だけで、上限は原因ではない (1225 と同じ結論)
- ubuntu の job (82 本) の待ちは中央 2 秒・p90 3 秒
- 同じ打ち切りは 11 月から別の利用者も報告している
  ([211885](https://github.com/orgs/community/discussions/211885)・[212075](https://github.com/orgs/community/discussions/212075)・[215053](https://github.com/orgs/community/discussions/215053))
- 付く率は時刻で違う (JST の 0〜7 時 27%・135 回、12〜15 時 69%・123 回)。日ごとの偏りは除いていない

job の多い push ほど待ちの長い日がある。次の表には、1 回目の起動の待ちの中央 (分) と、括弧の中に付いた本数を書いた。どの欄も 10 本以上ある 3 日だけを載せた。

| 日 (JST) | macOS の job が 5 本以下の push | 6〜10 本 | 11 本以上 |
|---|---|---|---|
| 12-23 | 0.1 (14) | 10.5 (25) | 28.4 (54) |
| 12-28 | 6.8 (16) | 5.1 (23) | 7.8 (13) |
| 12-29 | 9.6 (14) | 12.3 (13) | 42.9 (104) |

相関なので、job を減らせば同じだけ縮むとは言えない。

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
- `make` は起動するだけで 1.35 秒 (CPU 1.8 秒) かかる (手元の実測)。1.2 秒は `scripts/discover_shell_scripts.sh` の分

## 案

| 案 | 見込み | 根拠 | ユーザーの判断 |
|---|---|---|---|
| 1. `make` の起動を軽くする | Lint と Tests self の CPU 時間が約 4 割減る | 手元の実測 | 不要 |
| 2a. rest と rest2 の間でテストを振り直す | 最長の job が 13.0 → 約 9.5 分 | 試算 | 不要 |
| 2b. self にも振る | 最長の job が約 8.2 分 | 試算 | 不要 |
| 2c. Tests を 3 job に減らす | 最長の job が約 10.3 分、macOS の job が 9% 減る | 試算 | 要 |
| 3a. Go の lint と test を 1 つの job にする | macOS の job が 15% 減る | 記録への当てはめ | 要 (1225 の B) |
| 3b. Go の workflow 31 本を 1 本にまとめる | macOS の job が 26% 減る | 記録への当てはめ | 要 (1225 の B を広げる) |
| 4. 重い job を個別に軽くする | ja-writing が最大で約 2 分、bench-tmux が約 3 分縮む | 計算 | 不要 |
| 5. Go の lint を ubuntu へ移す | macOS の job が 14% 減り、lint の結果が待たずに出る | コンテナの実験 | 要 (issue 133) |

macOS の job の数は記録の 96 push に当てはめた値で、今は 896 (消した module の job は除く)。3a だけなら 765、2c と 3b を両方行うと 586 (35% 減) になる。

### 1. `make` の起動を軽くする

`Makefile` の `SHELLCHECK_FILES` と `YAML_FILES` は `:=` で書かれているので、どの target でも、`make` を起動するたびに全ファイルを調べる。`=` に替えると、使う target (`test-shellcheck` と YAML の検査) だけが調べる。

| 手元の実測 (14 コア) | 今 | 変更後 |
|---|---|---|
| Lint の 30 target を 3 並列で回した CPU 時間 / 所要 | 171.5 秒 / 87 秒 | 107 秒 / 67 秒 |
| Tests self の 45 本の CPU 時間 | 352 秒 | 210 秒 |

- CI での所要は未実測。runner は 3 コアで、CPU 時間がそのまま所要に出やすい
- `tests/selftest/test_enumerations_are_derived.sh` が `YAML_FILES := …` の字面を grep しているので、一緒に直す。ほかの 44 本は変更後も緑
- rest は縮まない。CI で 20 秒以上かかる 27 本は本物の `Makefile` を 1 回も起動していない
- 手元の `make` も、この 2 つの変数を使わない target なら約 1.2 秒速くなる

### 2. Tests の組を、所要で釣り合わせる

`TEST_SHARD=k/n` は、並列腕のテストを名前の順で交互に振る。所要も、rest だけが直列腕を持つことも見ていない。CI のログの `[ok] <テスト> (N s)` から所要の一覧を作って読ませ、直列腕の分を引いてから振る。

- 2a: rest と rest2 の間だけで振る。2 つの job が入れる道具は同じなので、job の作りを変えずに済む
- 2b: self の空いた時間にも振る。self は nvim のほかは rest と同じ道具を入れている。heavy は道具が違うので触らない。1 の後なら self が軽くなり、最長の job は約 7.6 分になる
- 2c: rest2 を無くし、heavy・self・rest の 3 つに振る。heavy にも rest の道具を入れる。2b より約 2 分長くなり、runner を待つ job が 1 push に 1 本減る

失うもの: 所要の一覧を repo に持ち、ときどき作り直す手間がかかる。古くなると偏るが、一覧に無いテストを中央の値で振れば、テストは抜けない。

- 試算はテストごとの所要の中央 (ログ 20 本) を 3 並列に詰めたもの。今の組で検算すると、suite の実測との差は rest で 1 秒、ほかの 3 つで 6〜19%
- [1107](done/1107-perf-ci-rest-job-near-timeout.md) は「次に rest が 15 分を超えたら検討」と残していて、今は 39 本のうち 3 本が超えた。同じ issue にある「直列腕を rest2 へ移す」だけなら約 11.1 分

### 3. Go の job をまとめる

module ごとに workflow を分け、lint と test も別の job にしている。共有 module を変えると、それを使う module の job が全部起動する (`src/testwait` なら 20 module・40 job)。1 push の macOS の job は最大 75 本あった。

- 3a: `_go-project.yml` の lint と test を 1 つの job にする。1 ファイルの変更で済む。lint が落ちても test を回す形にする
  - 失うもの: 片方だけの起動し直し
- 3b: 変わった module と、それを `replace` で使う module を 1 本の workflow が調べ、1 job が 10 分を超えない範囲で続けて回す。1 push の最大は 17 本になる
  - 失うもの: module ごとの run (`ci-log -w` で名指しする相手) と、1 module だけの起動し直し
  - 起動する module の判定が `paths` からスクリプトに移るので、漏れを見る検査 (`scripts/check_go_project_lanes.sh`) も作り替える

### 4. 重い job を個別に軽くする

- **ja-writing の test** (10.3 分): `norace_tests.sh` が 281 秒かかる。テストの一覧を集めるのに 54 秒、18 本を 1 本ずつ回すのに 227 秒で、最長の 1 本は 96 秒。3 本ずつ回せば最大で約 130 秒縮む (計算)
- **bench-tmux** (11.1 分): `select_window_x100` は 1 周に 14 秒以上かかり、20 周の合計は測定の約 45% にあたる。1 周の切り替えを 100 回から 40 回に減らすと約 170 秒縮む (計算)
  - 失うもの: 過去の記録との比較。予算 (`tests/tmux/bench_budgets.ci`) も決め直す
  - `bench.yml` の「最長 job が 10 分を超えたら shard 化を実装する」の条件は満たしている (17 本のうち 13 本)。shard に分けると macOS の job が増えるので、先に回数を減らす
- **Tests の重い 15 本**: 並列腕 225 本の合計の 44% を占める。上位は `test_land.sh` 212 秒、`test_av1ify_postcheck.sh` 190 秒、`test_ci_log_rerun.sh` 164 秒。
  手元で測った 9 本はどれも所要の 6 割以上が CPU 時間だったので、待ちを削るより、起動するプロセスを減らすほうが縮む見込み (未検証)

### 5. Go の lint を ubuntu へ移す

3a を採らないときの代わり。3b の後に移しても、macOS の job は 667 → 661 としか減らない。

- Ubuntu 24.04 のコンテナ (8 CPU) に golangci-lint v2.15.0 を置き、`GOOS=darwin CGO_ENABLED=0` を付けて回した。31 module のうち 30 が違反 0 件で通り、所要は全部で 44 秒だった。
  `treefiler` の `*_darwin.go` にわざと未使用の関数を足すと検出した。`GOOS=linux` では型の解決に失敗する
- 通らなかったのは `dupscan`。依存する tree-sitter が cgo を使う
- 失うもの: cgo のファイル (`src/glogx/ime_tis_darwin.go`) を lint が見なくなる
- 未確認: `make lint` のほかの検査 (`go vet`・`go_module_graph.sh`・ja-writing の `deadcode_check.sh`)

## 採らない案と理由

- **runner のラベルを `macos-15` か `macos-26` へ替える**: 付く率に差が見えない。同じ持ち主の別の repo の job を、前後 60 分に起動した `xcode-27` の job と比べた。
  `macos-15` は 46% (24 本) で、同じ時間帯の `xcode-27` は 56%。`macos-26` は 56% (54 本) で、`xcode-27` は 55%。1225 も 1 日分の記録で見送っている
- **1225 の D (前の run を取り消さない)**: 最新の commit の結果は早くならない (推測)。残した run の job も runner を待つため。取り消しは起動の 20% を占めるので、job を減らした後に見直す
- **runner が付かなかった job を GitHub の側から起動し直す** (`workflow_run`): [1230](done/1230-feat-ci-log-rerun-jobs-without-runner.md) が見送った。入れるならユーザーが決める
- **CI の並列度をコア数より上げる**: 1107 で試し、縮まずにテストが 3 本落ちた
- **brew で入れる道具をキャッシュする**: ダウンロードは 1 job に約 10 秒で、残りは展開と brew の起動。キャッシュで省けるのはダウンロードの分だけ
- **Tests・Lint を `paths` で絞る / self-hosted / 大きい runner**: 1225 の結論のまま

## 測り方

効果を確かめるときは、変更の後の run を同じ形で集計する。

- `gh api "repos/jiikko/dotfiles/actions/runs/<run_id>/jobs?filter=all&per_page=100"` を run ごとに取る
- 走った job は `runner_id` が 0 でなく `steps` が空でないもの。待ちは `started_at − created_at`、所要は `completed_at − started_at`
- 起動し直した run には前の回で成功した job が同じ `started_at` のまま載る。`(run_id, name, started_at)` で重複を除く

## 進捗

- [x] 実測と案の整理 (2026-12-31)
- [ ] 1 を入れ、CI の Lint と self の所要を前後で比べる
- [ ] 2a を入れ、rest と rest2 の所要を前後で比べる
- [ ] 3a を採るかをユーザーが決める (1225 の B)
- [ ] 上の 3 つの後に測り直し、2b・2c・3b・5 を採るかを決める

## 関連

- [1225](1225-chore-ci-macos-runner-wait.md): 待ちを減らす案の決定
- [262](pending/262-perf-test-suite-speedup-plan.md): 直列腕を減らす・分ける案 (着手条件待ち)
- issue 133: CI は macOS だけで回す
