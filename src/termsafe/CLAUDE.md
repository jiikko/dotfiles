# termsafe

外部由来の文字列を端末へ出す前に無害化する単一の関門。各 module が go.mod の replace で取り込む共有 module (使う module は `scripts/go_module_consumers.sh termsafe` で出す)。使い方・関数の使い分け・通し忘れ検査の一次情報は README.md、仕様・トレードオフは `termsafe.go` のパッケージ doc。

## ファイルの地図

- `termsafe.go` — 唯一の実装ファイル。無害化関数群 (`DetailLine` / `LineKeepTabs` / `PlainLine` / `PlainLines` (行の slice を受ける形) / `PlainLineKeepTabs` / `CutBytes` / `ClipRunes` (長さの上限) / `PlainBlock` / `BlockWriter` (PlainBlock を Write ごとに当てる io.Writer) / `IsPlain` / `DropEmojiVS16`) と内部の `sanitize` / `needsSanitize`
- `ctlprobe/` — **テスト専用**の独立オラクル (「制御文字が残っているか」を termsafe 実装とは別系統で判定する。termsafe の実装から判定を導かないため、ctlprobe から termsafe を import すると `termsafe_test.go` との循環で go test が落ちる。テストからだけ使うのは規約で、機械では強制されていない)
- `termsafe_bench_test.go` — ベンチマーク

## 入口

- 表の形で使い分けが決まっている (README.md「使い分け」表を見る)。迷ったら `PlainLine` が既定
- 消費者は `scripts/go_module_consumers.sh termsafe` で出す。`go install` で配る module (restartable) は `replace` を使わず疑似バージョンで require するので、go.mod の replace を grep しても出ない (道具は「replace せず require だけ」に出す)。doctor の CLI (`bin/diskdoctor` / `bin/svcdoctor`) は stdout へ直接書くので、描画層の後段の落としが無い

## ビルド・テスト

- `make -C src/termsafe lint` / `test`

## 詳しくは

- README.md 全体 (なぜ独立 module か・使い分け表・通し忘れを機械で止める仕組み・検出しない形・型で持つ案を採らなかった理由)
