# 手元に保存した利用者のデータを不可逆に変えない — なぜ・例

ルール本文: `~/dotfiles/_claude/rules/persisted-user-data-migration.md`（`~/.claude/rules/` に link され、`paths:` に当たるコードのファイルを読み書きしたときに読み込まれる）。
この文書は起動時には読まれない。ルールの根拠・例を保存し、ルールを疑う・改訂するときに読む。

## なぜ (ユーザー指示 2026-12-02)

obaket で「既存のデータ (キャッシュを除く) に対して不可逆な変更はしない (例えば接続データがロストする)。変更するなら移行パスをしっかり作る」を鉄則として立てた。
規範は repo に依存しないので global に置き、repo ごとの対象 (どの保存先・どの型か) は各 repo の rule に置く
(obaket は `.claude/rules/preserve-persisted-user-data.md`。常時読み込みで、発動点と対象を持ち、ここを指す)。

保存の形の変更は、テストが新しい形だけで書かれていると全部緑のまま通り、利用者の手元の旧い形のデータだけが読めなくなる。
読めなくなった entry を飛ばして書き戻す処理があると、次の保存で消え、戻す手段が無い。

## audit skill から引き上げた項 (2026-12-02)

- **復旧の操作での置き換え**: audit skill の error-handling の「復旧の操作が保存した値を確認なしに置き換える経路」。
  vlc-multi-video-player の issue `unify-typed-path-reading` の作業で見つけた: 開けないお気に入りのパスが、選び直しのパネルで選んだダウンロードのパスに置き換わった
  (パネルがどこで開いたかは確かめていない)
- **書き出しと読み戻しの対**: audit skill の broken-code の「書き出しと読み戻しの対」。同じ issue で、読み手が新しく `\` を解釈するのに書き手が `\` を含む値を囲まない形と、
  フォームが相対パスを保存してテキストへ書き出すと読み戻せない形があった

監査での判定 (各件に書くこと) は audit skill の各タイプが持つ。

## 閉じた通知で保存した値を消していた例 (2027-01-02)

ある macOS アプリ (private repo) は、window ごとに、次の起動で開くための記録 (位置と大きさ) を保存し、window が閉じた通知 (`NSWindow.willCloseNotification`) を受けて消していた。
AppKit は終了のときにも、開いている window を閉じる。普通に終了すると記録が消え、2 枚目以降の window が次の起動で出なかった。
この処理は、復元の機能を入れた最初の変更からあり、直したのは約半年後だった。強制終了では window を閉じる処理が走らないので、記録が残る。その間に「次の起動で出る」と人が確かめた記録もあったが、どう終了したかは書かれていなかった。

- 直し方: `applicationWillTerminate` で「終了が始まった」と控え、その後に閉じた window の保存値は消さない。macOS 27.2.1 で測ると、window が閉じるのは `applicationWillTerminate` の後だった (ほかのバージョンの順番は測っていない)
- 終了を求められた時点 (`applicationShouldTerminate`) で控えると、終了の確認で取り消した後に利用者が閉じた window の記録まで残る

## 例 (obaket)

| 規範 | obaket の例 |
|---|---|
| 旧い形を読む経路を残す | `StorageConnection.init(from:)` の legacy v0 の読み替え |
| 読めない entry を元の位置に残す | `UserDefaultsConnectionRepository` (並べ替えで読めない entry を消さない。obaket issue 1039) |
| 捨ててよいデータだけを捨てる | SQLite の `resetOnVersionMismatch` はキャッシュと stats (破棄可能な運用の記録とするユーザー決定。obaket issue 297) 用、転送の履歴など利用者のデータは `preservingMigrate` |

## paths: にした理由 (2026-12-02)

`no-leaky-abstraction-design.md` と同じ。常時読み込みの global 層の余りが、この rule を足す前で 66 字、索引を足した後で 2 字しかない。

## 整合チェックで直さなかった指摘 (codex、2026-12-02)

- **保存しない render と parse の対 (表示の文字列を組んで読み直す) は、この rule の対象 (保存したデータ) の外**。監査では audit skill の broken-code が見る。
  書くときの規範に足すなら、保存の有無に依らない往復の rule として別に立てる (この rule の発動点は保存の形の変更で、往復一般とは違う)
