# verify-branch: Swift のアプリ（macOS・iOS）

SKILL.md の手順のうち、Swift のアプリに共通する動かし方と読み方。ビルドの target・起動の手順・操作に使う口（debug API など）・ログの subsystem は repo の値に書く。

## 守ること（このファイルに固有）

- **iOS シミュレータは、人が明示したときだけ使う**。それ以外の iOS の確認は、ビルドが通るところまでにして、操作は人に頼む（SKILL.md の「人に操作を頼む」）
- **osascript で UI を操作・確認しない**。UI を動かすのは、人の操作と同じ経路を通す口（下の表）か XCUITest
- `xcodebuild` の最中に同じ package で `swift build` / `swift test` を打たない

## 動いているアプリが差分を含むか

- ビルドして起動したアプリが、差分を含むビルドか。起動中のアプリの実体のパスを `ps -o command= -p <pid>` で見て、その binary の更新時刻が差分のファイルより後かを見る
- 起動し直すときは、自分が起動したアプリだけを pid で止める。人が使っているアプリは止めずに頼む

## ログ

- `os_log` / `Logger` の行は `log stream` か `log show` で読む。位置は時刻で控える

  ```bash
  since="$(date '+%Y-%m-%d %H:%M:%S')"   # 動かす直前に控える
  # 動かした後
  log show --start "$since" --predicate 'subsystem == "<subsystem>"' --style compact > "$OUT/<変更名>.log" 2>&1
  ```

  - `debug` の水準の行は、`--debug` を付けないと出ない。`info` は `--info`
  - `print` の行は `log` に出ない。標準出力を取る起動のしかたは repo の値に書く
- クラッシュしたら `~/Library/Logs/DiagnosticReports/` の `.ips` を読む（skill `crash-log-analyzer`）

## 入口の種類

| 入口の種類 | 動かし方 | 通ったことを示すログ | 終わりの見方 |
|---|---|---|---|
| 人の操作と同じ経路を通す口（debug API など） | repo の値にある client で叩く。口が人の入口と同じ処理を通るかは、その口の docs で確かめる（skill `improve-debug-api`） | 口のリクエストの行と、変更が出すログ | 口の応答と、状態を読む口の値 |
| XCUITest | テストとして書いて走らせる（macOS だけ。iOS は人が明示したとき） | テストの出力と、アプリのログ | テストの結果 |
| 人の操作 | SKILL.md の「人に操作を頼む」に従う | 人の返事より前の時刻の、変更が出すログ | 人の返事のあと、そのログの行 |

- 口がテスト用の処理（人の入口の前段を飛ばすもの）を通るなら、その V-NN は「人の入口は通していない」と書き、人の操作を未確認に残すか、人に頼む
- 画面のスクショは `screencapture -l <windowid>` か口の撮影の機能で撮る。人の画面を撮るときは、撮る前に断る
