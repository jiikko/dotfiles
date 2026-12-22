# swift-off-actor-callback-outside-actor の根拠

## 起源 (screen-share-app, 2026-10-17)

macOS アプリで ⌘Tab を相手へ送るための event tap (`CGEvent.tapCreate`) を、main thread から専用の thread へ移した。tap の C の callback を
`@MainActor` の型のメソッドの中の closure で書いていた。closure は main actor に属するので、別の thread から呼ばれた瞬間に Swift の
実行時の検査で落ち、起動直後に SIGTRAP になった。単体テストは tap を張らないので緑のままだった。callback をファイルの外側の関数
(actor に属さない場所) に移して直した (screen-share-app の `Sources/SSAKit/SystemShortcutCapture.swift` の `tapCallback`)。

## なぜ新しいルールか

dotfiles の issue 818 で検討した。Swift の並行性のルールは他に無く、発動点 (actor に属する型の中で別 thread から呼ばれる callback を書く瞬間) は
既存のどのルールとも違う。Swift のファイルを読み書きしたときだけ読み込む (`paths:`) ので、常時読み込みの字数には足さない。
起票時点で事例は 1 回。もう 1 回踏むまで待つ案もあったが、落ち方 (起動直後のクラッシュ・テストは緑) が重いので先に置いた。

## Task の cancel を callback の中で読んだ例 (swift-smbee, 2026-12-10)

swift-smbee の issue 148 で、`NWConnectionTransport` の connect の `stateUpdateHandler` と receive の completion (どちらも connection に渡した
DispatchQueue で走る) の中で、`Task.isCancelled ? CancellationError() : SMBTransportError.connectionClosed` と変換していた。Task を cancel した
connect と receive が connectionClosed を投げ、上の層の再試行の方針が利用者の cancel を接続断として読む。反証レビューが見つけ、
continuation へ NWError をそのまま渡し、`await` の後の catch で `Task.checkCancellation()` してから変換する形に直した。
誤りは実装より先に、issue の対応方針の文 (「`Task.isCancelled` を先に見て分ける」) に書かれていた。

単体テストの fake は、receive の 2 つの経路 (EOF・失敗) で completion を `receive()` の中で同期に呼ぶ (そこでは Task の中なので cancel を正しく読み、
誤りがあっても緑になる)。修正と一緒に、別の queue から completion を呼ぶ経路 (応答を待たせて cancel で返す) で cancel のテストを足した。
修正の前のコードに対して赤くなるかは、diff を読んで確かめただけで実行していない (この Mac には XCTest が無く、Linux では compile されない)。

同じ規範を actor の隔離の rule に足した理由: 発動点 (別の thread から呼ばれる callback を書く瞬間) が同じで、どちらも「callback は呼んだ側の文脈を持たない」の
一例だから。`@TaskLocal` の値と `Task.currentPriority` も同じ理由で callback の中では呼んだ側の値にならないはずだが、確かめていないので本文には書いていない。
