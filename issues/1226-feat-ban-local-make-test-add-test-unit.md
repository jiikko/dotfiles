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
- 回さないもの: dir ごと丸ごと・数え上げるテスト・`test-scope: always`・自己テスト・利用側の module・unused・dupscan gate。**CI に任せたものとして、種類と件数を出力に出す**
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

- [ ] 1212 で集めた過去の本物の赤 13 件に `test-unit` を当てはめ、見逃す件数を数える
- [ ] hook: 止める形・通す形・検出しない形
- [ ] land: 中身が変わったのに古い緑で通る形が無いこと
- [ ] 所要の前後 (1 ファイルの変更)
