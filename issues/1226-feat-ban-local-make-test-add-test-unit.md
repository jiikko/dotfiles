# 1226 (feat): 手元の make test を hook で止め、変えたファイルに対応するテストだけを回す make test-unit を足す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-23〜）

起票日: 2026-12-23

## 概要

1 ファイルの更新でも `make test` が関係の薄いテストまで回す。CI 以外では `make test` を禁止し、対応するテストだけを回す `make test-unit PATHS=<ファイル>` を使う (ユーザー決定 2026-12-23)。
Go のバージョンや共通の部品のような横断的な変更のときだけ `make test` を通す。

## 今の選び方 (2026-12-23 に `scripts/test_changed.sh --dry-run` で数えた。実行はしていない)

| 変えたファイル | `make test` が選ぶテスト | 本来の相手 |
|---|---|---|
| `_claude/hooks/retro-open.sh` | 57 本 | `test_retro_open.sh` の 1 本 |
| `_claude/CLAUDE.md` | 55 本 + 自己テスト | 文書の検査 |
| `bin/ci-log` | 21 本 + 自己テスト | `test_ci_log.sh` など |
| `src/glogx/ime.go` | 12 本 + module 3 つ + 自己テスト | glogx の `ime_test.go` |
| `_tmux.conf` | 41 本 + 自己テスト | `tests/tmux` の一部 |

`_claude/CLAUDE.md` と skill の 1 行ずつの変更で、`make test` と `make test-self` の計 3 分 48 秒 (列の待ちを除く)。
主な理由は、`scripts/test_scope.py` の「dir ごと丸ごと」と「数え上げるテスト」。

## 設計

### 1. `make test-unit PATHS="<path>..."`

- 回すもの: 変えたテスト自身 / そのファイルを直に名指すテスト (呼ぶ道具の 1 段の辿りはしない) / Go は、変えたファイルの package のテストと、その module の lint /
  `test-lint` と `test-syntax`
- 回さないもの: dir ごと丸ごと・数え上げるテスト・`test-scope: always`・直に名指さない自己テスト・利用側の module・unused・dupscan gate。**CI に任せたものとして、種類と件数を出力に出す**
- 対応するテストが 0 本のファイルは、名前を出して lint だけで通す (0 本を黙って緑にしない)
- 選ぶ規則は `scripts/test_scope.py` だけが持つ (別の選び方を書かない)

### 2. 禁止の hook

- 止めるもの: Claude の Bash が dotfiles (本体と worktree) で打つ `make test` / `test-full` / `test-self` と、それらと同じ範囲を回す集約の target。文面で `make test-unit PATHS=…` を案内する
- 通すもの: 差に横断的な変更 (Go のバージョン・`Makefile`・`make/`・`tests/lib/`・`bin/lib/` など。`test_scope.py` の「共通の部品」の表) があるとき / 理由つきの明示
  (環境変数)。「名指すテストが 1 本も無い」で全部に切り替わる差は、横断的とみなさない
- CI・人が端末で打つ `make test`・ほかの repo の `make test` は止めない
- 判定は `src/serialrun` (長い検証のコマンドの解釈を既に持つ) に置き、語の解釈を別の hook に写さない

### 3. land の照合

- 今の「push する木を、差に関係するテストが見ていた」に、「文書以外の変えたファイルが全部、その中身 (blob) で `test-unit` が緑だった」を足す。どちらかを満たせば通す
- ファイルの中身で照合するので、origin の commit を取り込む rebase だけでは回し直しにならない
- 失うもの: 組み合わせて初めて壊れる変更・離れた場所への影響は、push の後に CI で分かる (ユーザーが受け入れた)

### 4. 文書

`make test` を求めている rule・CLAUDE.md・skill・案内文を `make test-unit` に直す。常時読み込みの字数は増やさない (残り約 1,000 字)

## 確かめること

- [x] 1212 で集めた過去の本物の赤 13 件に `test-unit` を当てはめ、見逃す件数を数える → 見逃し 4 件 (下)
- [x] hook: 止める形・通す形・検出しない形 → 下。実物の hook での deny は land の後に確かめる (未確認)
- [x] land: 中身が変わったのに古い緑で通る形が無いこと → `tests/bin/test_land.sh` の 8 ケースと、実装をわざと壊す確認で固定 (下)
- [ ] 所要の前後 (1 ファイルの変更) → `test-unit` の側だけ測った。同じ条件で続けて測る前後の比較は未実測 (下)

## 実装の結果 (2026-12-23)

### 設計から変えた点

- **渡したファイルを直に名指す自己テスト (`tests/selftest`) も回す**。回さないと `scripts/check_*.sh` や `scripts/test_scope.py` の相手が 0 本になる。`make test-dir DIR=…` で 1 本ずつ回す
- **「直に名指す」はコメントでない行に限る**。コメントでの言及まで数えると、`Makefile` のような名前で関係の薄いテストが増える。コメントでない行が 0 本のときだけコメントまで広げる
- **禁止は repo の宣言ファイル `.serial-run-local-ban` と、repo の判定の道具 (`scripts/test_scope.py --local-gate`) に分けた**。`src/serialrun` は make の文面を読んで宣言と突き合わせるだけで、
  dotfiles の「共通の部品」の表を持たない。宣言の無い repo は止まらない
- **land の `test-unit` の照合は、文書以外の差が 1 本以上ある木にだけ当てる**。文書だけの差を通す今の挙動 (1187) を変えない。木の記録と、ファイルごとの記録は混ぜずに、どちらか一方で全部を満たしたときに通す
- **Go は、module の Makefile の `test` が `go test <flag> ./...` の 1 行で、`export`・`GOFLAGS`・`$` の展開・`ifneq ($(CI),)` 以外の条件が無いときだけ package 単位で回す** (flag をそのまま使う)。そうでない module は `make -C <module> test` で全体を回し、理由を出す
- `make test-changed` は止めない (pro-con の取り込みの係の入口。中の `test-full` は script が呼ぶので hook を通らない)

### 過去の赤 13 件 (1212 の調査の「本物」の連なり)

数え方: 今の木の選び方で、連なりの窓の差のファイルを全部 `PATHS` に渡したと仮定して、赤くなった検査を `test-unit` が回すかを見た (実行はしていない。今は無いパスを含む連なりが 0〜5 本ある)。
`test-lint` は毎回回るので、Lint の target の 4 件は「回す」に数えた。

- 回す: 9 件
- 見逃す: 4 件 — dupscan gate (1 run) / unused (6 run) / `tests/githooks/test_pre_push.sh` (17 run。差 32 本) / `tests/claude/test_codex_drive_effort_consistency.sh` の 12-14 の連なり (2 run。差 18 本)
- `make test` の選び方なら 13 件とも回す。見逃す 4 件は push の後に CI で分かる (設計の「失うもの」)

### hook

- 止める: 素の `make <target>` / `-C <dir>`・`-C<dir>`・`--directory=` / いちばん外の `cd` (絶対・相対。`;`・`&&`・改行のあと) / `serial-run`・`env`・`runtimeout` の前置き / `( )` の中の make / パイプやリダイレクトつき。別の文の `export MAKE_TEST_REASON=…` は理由に数えない
- 通す: 宣言に無い target (`test-unit`・`test-lint`・`test-dir`・`test-changed` など) / 宣言の無い repo / dry-run (`-n`) / 理由つき (`MAKE_TEST_REASON='…'` を前置き・`env` の引数・`serial-run` の前・hook の環境のどれかに置く) / 判定の道具が rc=0 (差に共通の部品がある)
- 検出しない: heredoc の中 / `((` / 展開を含む `cd` / `( )` の中の `cd` / `pushd`・`popd` / `-f` / `-C` が 2 つ以上 / `bash -c '…'` / スクリプトや pro-con のテストの係から呼ぶ make。判定の道具が無い・落ちた・20 秒で終わらないときも通す (hook は失敗したらコマンドを止めない)
- 判定の道具の所要は約 2.1 秒 (止める対象の make を打ったときだけ掛かる)
- 作ったバイナリを worktree の cwd で直に呼んだところ、`make test`・`cd <wt> && make test-full`・`make -C <wt> test-self` は「共通の部品: Makefile」で通った (この差が `Makefile` を含むため)。deny は Go のテスト (偽の判定の道具) と自己テスト (本物の `--local-gate` が rc=3) で別々に確かめた

### land

`tests/bin/test_land.sh` に足したケース: 緑の後に編集した / `PATHS` に入れ忘れたファイルがある / 削除と rename / 実行の途中で編集した (記録しない) / 別の worktree の記録 (中身が同じなら数える) / origin の commit を取り込む rebase (回し直しにならない) / 文書が混ざった差。
`scripts/test_unit.sh` は、テストが 0 本のファイル・結果の無いテスト・赤・dry-run では記録しない (`tests/selftest/test_test_unit.sh` の 55 件)。

### 実装をわざと壊して、テストが落ちるかの確認

`mutate-verify-list` で 35 本。31 本は 1 回目で想定どおり赤。残り 4 本のうち 2 本は緑のままだった (相対の `cd` の追跡を外す・文書にも記録を求める、の 2 つの壊し方) のでテストを足し、
2 本は期待した文言の指定が違っただけだった。当て直して 4 本とも赤。

### 所要 (列の待ちを含むかは分けていない)

- `make test-unit PATHS="_claude/hooks/retro-open.sh"`: 1 分 38 秒 (対応するテスト 1 本は 7 秒。残りは `test-lint` と `test-syntax`)
- `Makefile` を含む 14 ファイルを渡したとき: 8 分 51 秒 (`Makefile` を名指す自己テストが 25 本ほどある)
- 比べる相手の `make test` は、2026-12-22 の別の run で hook 1 本の差が 154 秒。同じ条件で続けて測っていないので、差は主張しない。trigger: land の後に、同じ 1 ファイルの差で `MAKE_TEST_REASON` つきの `make test` と `make test-unit` を続けて測る

### 却下した案

- 「共通の部品」の表を Go へ写す: 表が 2 か所になり、片方の更新漏れで hook と `make test` の判定がずれる。hook から `test_scope.py` を呼ぶ
- 自己テストを回さない (元の設計): 上のとおり、検査のスクリプトの相手が 0 本になる
- land で木の記録とファイルごとの記録を混ぜて満たす: どの検査がどの中身を見たかが追えなくなる
- `make test-changed` も止める: 取り込みの係が検査を見つけられなくなる
- `test-unit` から `test-lint` を外す: 所要の大半を占めるが、コメントや待ちの書き方の違反が push の後まで分からなくなる。再提起するなら、`test-lint` を変えたファイルだけに当てたときの見逃しを数えてから

### 残り

- hook の実体は本体の checkout から動く。land して本体を pull し、`bin/serial-run` が作り直された後に、実物で deny が出ることを確かめる
- `make test-unit` は DRY_RUN や `PATHS` が空のときも hook が serial-run で包む (何も回さない呼び方が列に並ぶ)
- `scripts/ci_scope_miss.py` は `make test` の選び方と比べる。`test-unit` が設計として回さない検査をどう数えるかは決めていない
- go の無い環境での `scripts/test_unit.sh` の枝は自己テストで見ていない
