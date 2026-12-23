# oplog

画面を占有する道具 (glogx・treefiler・pro-con・mac-lan-manager) の運用のログを `~/Library/Logs/<道具>.log` へ書く共有 module。
画面を描いている間は stdout / stderr へ出せないので、握り潰した失敗はここへ残す (`_claude/rules/warn-log-on-unexpected-behavior.md`)。

読むとき: `tail ~/Library/Logs/glogx.log`。1 行は `時刻 warn <処理>: "理由" id="識別子"`。

- `Start(app)` — 道具の `main` から 1 回呼ぶ。呼ぶまで `Warn` は何も書かない (テストは利用者のログを汚さない)
- `Warn(where, reason, id)` — 想定外の失敗を 1 行残す。同じ内容は 1 つのプロセスで 1 回、処理ごとに 100 件まで
- `WarnErr(where, err)` — err が nil でなければ残す。キャッシュや画面の記憶の保存のように、失敗しても続ける処理を包む
- `Failure(where)` — recover した値か error を受け取る口。error の文面は入力を含みうるので、文面を書くのは runtime の panic と文字列の panic だけで、ほかは型の名前だけを書く
- `File(path)` / `Path(app)` — 1 行ずつ追記する口と置き場所 (mac-lan-manager の操作のログが直に使う)

ファイルは 1 MiB を超えたら新しい方の半分だけを残す。glogx が取り込む画面 (treefiler など) の警告は、起動した道具である glogx のログに出る。
`src/tuikit` はこの module を知らない (`highlight.SetFailure` のように、道具が関数を渡す)。

使う module は `scripts/go_module_consumers.sh oplog` で出す。
