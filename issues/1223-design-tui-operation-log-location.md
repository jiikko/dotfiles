# 1223 (design): 画面を占有する Go の道具 (glogx・treefiler) の運用ログの置き場と書き方を決める

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-23〜）

起票日: 2026-12-23

## 概要

`_claude/rules/warn-log-on-unexpected-behavior.md` は、握り潰した失敗を warn 以上のログに出すよう求める。
glogx と treefiler、部品の `src/tuikit` (pro-con・mac-lan-manager なども使う) には運用のログを書く口が無い。画面を占有しているので stdout / stderr へは出せない (表示が崩れる)。
置き場・形式・大きさの上限を決めて、口を作る。

## 今あるもの (着手前)

- `src/mac-lan-manager/live/oplog.go` の `FileLog`: `~/Library/Logs/mac-lan-manager.log` へ 1 行ずつ追記する。1 MiB を超えたら新しい方の半分だけを残し、
  自分だけが読める権限で作る。書けなくても操作は止めない。glogx の `L` の画面もこのファイルへ書く
- `src/glogx/probe.go`・`src/treefiler/debuglog.go`・`src/treefiler/perflog`: 計測と調査の記録。環境変数で有効にしたときだけ書くもので、運用のログではない

## 記録が残らない失敗の例 (着手前)

- `src/tuikit/highlight/highlight.go` の `codeLine`: lexer の panic・字句解析の失敗・トークン数の上限での打ち切り。どれも色なしで表示し、何も残さない (issue 1219 の「残る違反」)
- `src/glogx/internal/fswatch/chain.go`: 監視のエラーを読み捨てて、保険のポーリングに任せる
- `src/glogx/ime.go`: 終了時に IME を元へ戻せなかったとき

全部は数えていない。口を作った後に、`recover()`・捨てた error・決まった値への置き換えを洗い出す。

## 対応方針 (案)

1. `FileLog` を独立の module へ出し、mac-lan-manager・glogx・treefiler で共有する (写しを作らない)
2. 置き場は `~/Library/Logs/<道具の名前>.log`。treefiler の画面を glogx から開いているときは glogx のファイルへ書く (起動した道具の名前で分ける)
3. 1 行は「時刻・水準・どの処理か・理由・識別子」。コードの中身やファイルの中身は書かない (lexer の panic なら、言語名と panic の文だけ)
4. `src/tuikit` は置き場を知らない。書く関数を受け取り、渡されなければ何もしない。色付け (`highlight`) を直接使うのは glogx と pro-con なので、pro-con からも渡す
5. 描画のたびに起きうる失敗は、同じ理由を 1 プロセスで 1 回だけ書く
6. テストは本物の `~/Library/Logs` へ書かない (mac-lan-manager の `DefaultLogPath` と同じく差し替える。glogx は `internal/testenv` の `Main` に足す。今の `Main` は HOME を差し替えない)

## 決めたこと (ユーザー決定 2026-12-23)

- 上の案で進める。失敗は今と同じく画面に出ないので、ログを見に行かないと気づかない
- 複数のプロセスが同時に書き、片方が切り詰めた瞬間にもう片方の行が消えることは受容する (mac-lan-manager と同じ)

- 利用者に知らせる口 (glogx の `D` の画面に「直近の警告 N 件」を出すなど) は作らない。ログは調べるときだけ読む。要ると分かったら別の issue にする

## 実装

- `src/oplog` (README が使い方の正本)。mac-lan-manager の `FileLog` を移し、`Start` / `Warn` / `WarnErr` / `Failure` を足した。テストは `main` を通らないので、
  方針 6 の差し替えは要らなくなった (`Start` を呼ぶまで何も書かない)
- 記録する失敗: 色付け・ファイルの監視 (作成・追加・途中のエラー・途中で閉じた)・終了時の入力ソース・プレビューの読み込みの panic・
  CI / 利用枠 / doctor / claude のバージョンのキャッシュ・画面の記憶・コマンドの履歴・前回の場所
- 残さないと決めたもの: 無い dir の監視の失敗と、最新のバージョンを取れなかったとき (普段から起きる)・`os.Remove` / `Close` の後始末・計測と debug のログの書き損じ
- 洗い出しの範囲: glogx・treefiler・tuikit・pro-con の画面 (`main.go` と `ui/`) の `_ =` で捨てる error と `recover()`。`if err != nil { return }` で捨てる形は、
  直したファイルの中だけを見た。pro-con の dispatcher・live は見ていない (自分の置き場に別のログを持つ)

## 敵対的レビュー (opus) の結果

P1 0 件・P2 4 件・P3 8 件。

- 直した: 文字列の panic の理由が型の名前だけになる / 監視の追加の失敗と途中で閉じたことを残さない / 書けなかった警告を書いたことにする /
  `main` の配線を消しても落ちるテストが無い (`tests/scripts/test_oplog_started_in_main.sh`) / 200 件の上限を全処理で共有する (処理ごとに 100 件) /
  入力ソースの文が 2 つの失敗を言い分けない / 落ちないテスト 3 つ / lint の設定の写し
- 直していない:
  - 正規表現の時間切れは残らない: chroma v2.27.0 の `matchRules` が error を捨てる。知らせる口が無い (コメントを直した)
  - 同じ警告は 1 プロセスで 1 回なので、開いたままの glogx で再発したかは分からない: 決めた方針どおり。再発の回数が要る場面が出たら見直す
  - pro-con の e2e も、色付けが失敗すれば本物のログに書く: 今の e2e で書かれた例は確かめていない。書かれても 1 行の警告で、状態は壊れない

## 進捗

- [x] 方針の決定
- [x] 口を作る (`FileLog` の module 化)
- [x] 上の 3 か所から書く
- [x] 残りの箇所の洗い出し
