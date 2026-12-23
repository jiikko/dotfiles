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
- [x] hook: 止める形・通す形・検出しない形 → 下。実物の hook での deny も、land の後に確かめた
- [x] land: 中身が変わったのに古い緑で通る形が無いこと → `tests/bin/test_land.sh` の 8 ケースと、実装をわざと壊す確認で固定 (下)
- [x] 所要の前後 (1 ファイルの変更) → 所要は `test-unit` の側だけ測り、前後の比較は未実測のまま閉じる (マシンの負荷の平均が 30〜100 で揺れ、差を読めない)。前後は回すテストの本数で比べた: `_claude/hooks/retro-open.sh` の変更で 57 本 → 2 本

## 実装の結果 (2026-12-23)

### 設計から変えた点

- **渡したファイルを直に名指す自己テスト (`tests/selftest`) も回す**。回さないと `scripts/check_*.sh` や `scripts/test_scope.py` の相手が 0 本になる。`make test-dir DIR=…` で 1 本ずつ回す
- **「直に名指す」はコメントでない行に限る**。コメントでの言及まで数えると、`Makefile` のような名前で関係の薄いテストが増える。コメントでない行が 0 本のときだけコメントまで広げる
- **禁止は repo の宣言ファイル `.serial-run-local-ban` と、repo の判定の道具 (`scripts/test_scope.py --local-gate`) に分けた**。`src/serialrun` は make の文面を読んで宣言と突き合わせるだけで、
  dotfiles の「共通の部品」の表を持たない。宣言の無い repo は止まらない
- **land の `test-unit` の照合は、文書以外の差が 1 本以上ある木にだけ当てる**。文書だけの差を通す今の挙動 (1187) を変えない。木の記録と、ファイルごとの記録は混ぜずに、どちらか一方で全部を満たしたときに通す
- **Go は module 全体を回す** (`make -C src/<m> lint` と `test`)。package 単位で回す形は、レビューの後に取り消した (下の「Go を package 単位で回す案を却下した理由」)
- `make test-changed` は止めない (pro-con の取り込みの係の入口。中の `test-full` は script が呼ぶので hook を通らない)

### 過去の赤 13 件 (1212 の調査の「本物」の連なり)

数え方: 今の木の選び方で、連なりの窓の差のファイルを全部 `PATHS` に渡したと仮定して、赤くなった検査を `test-unit` が回すかを見た (実行はしていない。今は無いパスを含む連なりが 0〜5 本ある)。
`test-lint` は毎回回るので、Lint の target の 4 件は「回す」に数えた。

- 回す: 9 件 (レビューの後の数え直しでは 10 件。下の「数え直した値」)
- 見逃す: 4 件 — dupscan gate (1 run) / unused (6 run) / `tests/githooks/test_pre_push.sh` (17 run。差 32 本) / `tests/claude/test_codex_drive_effort_consistency.sh` の 12-14 の連なり (2 run。差 18 本)
- `make test` の選び方なら 13 件とも回す。見逃す 4 件は push の後に CI で分かる (設計の「失うもの」)

### hook

- 止める: 素の `make <target>` / `-C <dir>`・`-C<dir>`・`--directory=` / いちばん外の `cd` (絶対・相対。`;`・`&&`・改行のあと) / `serial-run`・`env`・`runtimeout` の前置き / `( )` の中の make / パイプやリダイレクトつき。別の文の `export MAKE_TEST_REASON=…` は理由に数えない
- 通す: 宣言に無い target (`test-unit`・`test-lint`・`test-dir`・`test-changed` など) / 宣言の無い repo / dry-run (`-n`) / 理由つき (`MAKE_TEST_REASON='…'` を前置き・`env` の引数・`serial-run` の前・hook の環境のどれかに置く) / 判定の道具が rc=0 (差に共通の部品がある)
- 検出しない: heredoc の中 / `((` / 展開を含む `cd` / `( )` の中の `cd` / `pushd`・`popd` / `-f` / `-C` が 2 つ以上 / `bash -c '…'` / スクリプトや pro-con のテストの係から呼ぶ make。判定の道具が無い・落ちた・10 秒で終わらないときも通す (hook は失敗したらコマンドを止めない)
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

## 敵対的レビューの結果と対応 (2026-12-23。opus)

指摘は P1 2 件・P2 6 件・P3 7 件。採った 14 件、受け入れた 1 件 (P3-2)。P3 の 7 件目は、依頼文に番号が無かった文書の食い違いをここでは P3-7 と数えた。

| 指摘 | 中身 | 対応 |
|---|---|---|
| P1-1 | テストの無い package のファイルを渡すと、0 本の緑が記録される | 採った。Go は module 全体を回す (下) |
| P1-2 | 同じ module の、変えた package を使う側の package の赤が漏れる | 採った。同上 |
| P2-1 | `go.mod`・module の `Makefile` を渡しても module 全体にならない | 採った。同上 |
| P2-2 | `go:embed` で埋め込む `.md` を渡しても module 全体にならない | 採った。同上 |
| P2-3 | `tests/claude/test_claude_mods.sh` は CI で skip するので、`test-unit` が選ばないと、どこでも走らない | 採った。`test-scope: reads` で dir を書いたテストを `test-unit` も選ぶようにし、このテストに `_claude/mods` の宣言を足した |
| P2-4 | submodule の参照 (mode 160000) を含む差で、land が案内するコマンドが rc=64 | 採った。参照は指す commit と mode 160000 を鍵にして受ける |
| P2-5 | `make test-unit PATHS=… GOFLAGS=-run=X` の緑が記録される | 採った。`PATHS`・`DRY_RUN` 以外の変数の上書きと `-i`・`-e` があれば記録しない。判定は `scripts/verified_trees.sh` の `narrowed_flags` の 1 か所で、`make test` の記録と共用する |
| P2-6 | `make -n test-unit` がテストを回し、記録も書く | 採った。`-n`・`-t`・`-q` では選んだものを出すだけにした。recipe が `$(MAKE)` を含み make が -n でも走らせるので、止めるのは `scripts/test_unit.sh` |
| P3-1 | 消したファイルの鍵が `deleted 000000 <path>` だけで、別の中身を消した記録を使い回せる | 採った。鍵に消す前の blob (push 先との分岐点の側) を入れ、land は差の旧 blob と比べる |
| P3-2 | 別々の回の緑の記録を混ぜた組でも land が通る (同じ module の中でも) | 受け入れた。組み合わせを検査するのは `make test` と CI の役目で、ファイルごとの記録は「その中身のファイルを渡した検査が緑だった」ことだけを言う。回ごとの組を記録に持つと、1 ファイルを直すたびに全部を回し直すことになり、`test-unit` を足した目的と合わない。`scripts/verified_trees.sh` の冒頭の「見ないもの」に書いた。再提起するなら、この組み合わせで CI が赤くなった実例を数えてから |
| P3-3 | 共通の部品 (Makefile・`tests/lib/` など) を変えた差が、`test-unit` の記録だけで land を通る | 採った。共通の部品のある差はファイルごとの記録では通さず、`make test` を案内する。表は `scripts/test_scope.py` だけが持ち、照合の側は `--common` で聞く。道具が答えないときも通さない |
| P3-4 | cwd が dotfiles のとき、`builtin cd <他 repo> && make test`・`command cd`・`chdir`・`env -C`・`make --dir=`・`MAKEFLAGS=-n make test` を誤って止める | 採った。行き先や実行の有無を読み切れない形として通す |
| P3-5 | `PATHS="./bin/ci-log"` の記録は、鍵のパスが land の差のパスと合わない | 採った。`./`・`//`・末尾の `/` を `scripts/test_scope.py` の `clean_path` で揃え、記録の鍵もそのパスを使う |
| P3-6 | settings の hook の上限と、判定の道具の上限が同じ 20 秒 | 採った。道具の側を 10 秒にした |
| P3-7 | 文書が「手元の `make test` が正本」「仕組みを変えたら `make test-self`」と求めるのに、hook が止める | 採った。`make test-self` は、`scripts/test_scope.py` が「self が要る」とする差 (`SELF_EXACT`・`SELF_PREFIX`) では hook が通す。それ以外 (`check_*.sh`・golangci の設定・`.serial-run-self-serialized`) は `test-unit` が名指しの自己テストを回すと文書に書いた |

2 周目 (直した差分だけ。同じ opus): 前回の採った 14 件のうち 13 件は、1 周目の手順を当て直して閉じたことを確かめた。P3-7 は文書 3 か所が残っていた。P1・P2 は 0 件、P3 が 4 件。
`narrowed_flags` への切り出しは、origin/master の判定と 606 通りの MAKEFLAGS で出力の差が 0 件。

| | 指摘 | 対応 |
|---|---|---|
| 2-a | package 単位と書いた文書が 3 か所残る | 採った |
| 2-b | ignore に変えて実ファイルを残した・ファイルを同名の dir に替えた・dir を symlink に替えた差は、land が案内する `make test-unit` が rc=64 になる | 受け入れた。止まる向きで、素通りはしない。`--untested '<理由>'` か `MAKE_TEST_REASON='<理由>' make test` で進める。再提起するなら、この 3 つの形が実際の作業で起きた例を添える |
| 2-c | `env -C<dir> make test` (空白なし) を誤って止める | 採った |
| 2-d | 共通の部品の表が本体だけ新しいと、land は `make test` を求め、hook は止める | 採った。案内に「hook が止めたら rebase してから打つ」と書いた |

### Go を package 単位で回す案を却下した理由

上の「設計から変えた点」の package 単位の行は取り消す。`src/<m>/` の下のファイルを渡したら、いつも `make -C src/<m> lint` と `test` を回す。

- package を選ぶと、テストの無い package・同じ module の利用側の package・`go.mod`・`Makefile`・埋め込むファイルのそれぞれに別の規則が要り、どれも 1 回目の実装で漏れた (P1 2 件・P2 2 件)
- module 全体を回しても、関係しない package は go test のキャッシュが省く。変更なしの 2 回目は glogx が 1 秒 (19 package とも cached)・pro-con が 3 秒。キャッシュの無い 1 回目は 56 秒と 23 秒 (coordinator の実測)
- 再提起するなら、キャッシュが働いた状態で module 全体の所要が長い module を名指しし、その module だけの数字を添える

### `test-scope: reads` の宣言と、CI が skip するテスト

- `reads` を書いたテストは 5 本: `tests/bin/test_ja_textlint.sh` (`src/ja-writing`)・`tests/bin/test_git_location_env.sh` (`bin`・`scripts`・`githooks`・`_claude/hooks`)・`tests/tmux/test_float_new_pane.sh` (`bin`・`scripts`)・`tests/githooks/test_pre_push.sh` (`githooks`・`issues`・`tests/issues`・`tests/lib`・`bin/lib`・`docs`・`README.md`)・今回足した `tests/claude/test_claude_mods.sh` (`_claude/mods`)
- 全部を `test-unit` に含めても、1 ファイルあたりに増えるのは 0〜3 本 (`bin/`・`scripts/` の下で 2 本、`githooks/` の下で 2 本)。選ぶ規則を 1 つに保てるので、全部含めた
- `$CI` を見て分かれるテストは 2 本。CI で必ず skip するのは `tests/claude/test_claude_mods.sh` の 1 本 (runner に claude が無い)。`tests/tmux/test_fork_scratch.sh` は逆で、手元の Darwin で skip し CI で走る

### 数え直した値

- 過去の赤 13 件: 回す 10 件 / 見逃す 3 件 (dupscan gate・unused・`tests/claude/test_codex_drive_effort_consistency.sh` の 12-14 の連なり)。`tests/githooks/test_pre_push.sh` (17 run) は `reads` の宣言で回るようになった。数え方は上の節と同じ (実行はしていない)
- 所要 (各 1 回。列の待ちを含むかは分けていない): `make test-unit PATHS="_claude/hooks/retro-open.sh"` 127 秒 (前の計測は 98 秒。`_claude/hooks` を `reads` に書いたテストが 1 本増えた。同じ条件で続けて測っていないので、差の内訳は主張しない) / `PATHS="src/glogx/internal/app/cache_io.go"` は 1 回目 111 秒・変更なしの 2 回目 97 秒 (2 回目は 19 package とも cached。残りは glogx の lint と `test-lint`・`test-syntax`)
- 実装をわざと壊す確認: 今回の直しに 31 本。1 回目で想定どおり赤が 15 本。緑のままが 3 本あり (共通の部品かを答える道具が落ちても通す / 取り出している submodule の鍵を index から取る / target を渡さない `--local-gate` が仕組みの差を通す)、テストを足して赤を確かめた。
  残りは、壊し方が compile できなかった 1 本、期待した文言や基準の指定が違った 9 本、止まらなくなった `make -n` で本物の検査が走り出して時間切れになった 2 本 (テストに 60 秒の上限を足した)、
  壊した行が `make test` の側の同じ式だったので `test-unit` の側に当て直した 1 本で、当て直して全部赤
- 回した検査 (どれも rc=0): `make -C src/serialrun lint`・`test` / `tests/selftest/test_test_scope.sh`・`test_test_unit.sh` (93 件) / `tests/bin/test_land.sh` / `tests/claude/test_claude_mods.sh` / `make test-lint` / `make test-dupscan-gate`。全体の `make test` と `make test-self` は回していない

### push の前の全体の検査 (2026-12-23)

- `make test-self`: rc=0 (331 秒)
- `make test` (共通の部品を変えた差なので全部に切り替わる): 2 回とも rc=2 (1537 秒・1846 秒)。落ちたのは 2 回とも時間の上限を持つ同じ 3 件で、1210 の問題。3 件だけを回すと rc=0。
  そのため `bin/land --untested` で push した (理由に 1210 を書いた)

### 見ないもの (受け入れた範囲)

- 別々の回の記録を混ぜた組 (P3-2)
- hook: `builtin cd`・`env -C`・途中までの綴りの長いオプション・`MAKEFLAGS=` の前置きの後の make は止めない (読み切れない形は通す、の側に寄せた)
- land は、取り出した submodule のある worktree を段 1 で断る。submodule の参照の照合は `scripts/verified_trees.sh check` を直に呼ぶテストで確かめた

### 残り

- 実物の hook (2026-12-23、`c1efc2573` を本体へ pull した後): 差の無い本体で `make test` と `make -C <本体> test-self` は deny、`make test-unit PATHS="_claude/hooks/retro-open.sh" DRY_RUN=1` は通った (選んだテスト 2 本、CI に任せたテスト 55 本)
起票しないもの (困った実例が出たら起こす):

- `make test-unit` は DRY_RUN や `PATHS` が空のときも hook が serial-run で包む (何も回さない呼び方が列に並ぶ)
- `scripts/ci_scope_miss.py` は `make test` の選び方と比べる。`test-unit` が設計として回さない検査をどう数えるかは決めていない
- go の無い環境での `scripts/test_unit.sh` の枝は自己テストで見ていない
