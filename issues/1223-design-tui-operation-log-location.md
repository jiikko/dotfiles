# 1223 (design): 画面を占有する Go の道具 (glogx・treefiler) の運用ログの置き場と書き方を決める

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-23〜）

起票日: 2026-12-23

## 概要

`_claude/rules/warn-log-on-unexpected-behavior.md` は、握り潰した失敗を warn 以上のログに出すよう求める。
glogx と treefiler、部品の `src/tuikit` (pro-con・mac-lan-manager なども使う) には運用のログを書く口が無い。画面を占有しているので stdout / stderr へは出せない (表示が崩れる)。
置き場・形式・大きさの上限を決めて、口を作る。

## 今あるもの

- `src/mac-lan-manager/live/oplog.go` の `FileLog`: `~/Library/Logs/mac-lan-manager.log` へ 1 行ずつ追記する。1 MiB を超えたら新しい方の半分だけを残し、
  自分だけが読める権限で作る。書けなくても操作は止めない。glogx の `L` の画面もこのファイルへ書く
- `src/glogx/probe.go`・`src/treefiler/debuglog.go`・`src/treefiler/perflog`: 計測と調査の記録。環境変数で有効にしたときだけ書くもので、運用のログではない

## 記録が残らない失敗の例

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

## 決めること

- 上の案でよいか。失うもの: 失敗が画面に出ないのは今と同じで、ログを見に行かないと気づかない
- 複数のプロセスが同時に書いたときの扱い。`FileLog` の排他はプロセスの中だけで、切り詰めの間に別のプロセスが足した行は消える
  (mac-lan-manager は受容している)。glogx は複数の pane で同時に開くので、受容する・プロセスごとに分ける・lock する、から選ぶ
- 利用者に知らせる口が要るか (glogx の `D` の画面に「直近の警告 N 件」を出すなど)。作らないなら、ログは調べるときだけ読む

## 進捗

- [ ] 方針の決定
- [ ] 口を作る (`FileLog` の module 化)
- [ ] 上の 3 か所から書く
- [ ] 残りの箇所の洗い出し
