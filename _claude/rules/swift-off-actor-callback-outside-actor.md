---
paths:
  - "**/*.swift"
---
<!-- paths: Swift のコードを書く場面でしか発動しないので、Swift のファイルを Read・Write・Edit したときに読み込む (常時読み込みの指示ファイル合計の上限のため) -->
# 別の thread から呼ばれる callback は、actor と Task の文脈の外で走る (Swift)

> **トリガー型ルール。** `@MainActor` の型 (や default isolation が MainActor の module) の中で、別の thread から呼ばれる
> callback を書く瞬間、または既存の callback が呼ばれる thread を変えた瞬間に発動する。
> 別の queue から呼ばれる completion を continuation で `await` へ橋渡しするとき (actor に属さない型でも) にも発動する。

## ルール

- **別の thread から呼ばれる callback** (C の関数ポインタ (`CGEvent.tapCreate` 等)・GCD の queue の handler・Network.framework の handler・
  別 thread の `CFRunLoop` の source) を、actor に属する型の中の closure で書かない。closure はその actor に属し、別の thread から呼ばれた瞬間に
  実行時の検査で落ちる (SIGTRAP)。actor に属さない場所 (ファイルの外側の関数・`nonisolated`) に置き、main の状態に触るときは明示的に main へ渡す
- **callback が呼ばれる thread を変えた直後は、実物を起動して callback の経路を 1 回通す**。単体テストはその経路 (tap を張る・queue に投げる) を
  通らないことが多く、緑のまま起動直後に落ちる。iOS では `no-ios-simulator-verification.md` が優先する (実機・シミュレータの確認はユーザーに委ねる)
- **別の queue から非同期に呼ばれる callback の中で、Task の cancel を判定しない** (`Task.isCancelled`・`Task.checkCancellation()` と、それを読む関数の呼び出し)。
  そこには現在の Task が無く、「cancel されていない」と答えるので、利用者の cancel を別の失敗 (接続断など) と取り違える。callback は結果を変換せず
  continuation へ渡し、`await` から戻った後の失敗の経路で cancel を見てから変換する。cancel で `await` が戻るように、`withTaskCancellationHandler` の
  `onCancel` で下の操作を取り消す。`onCancel` は body より先に走ることがあるので、始める前に `Task.checkCancellation()` を呼び、resume は 1 回に絞る
  - テストの fake は completion を本物と同じく別の queue から呼ぶ。continuation の body の中で同期に呼ぶ fake は Task の中で走るので、この誤りがあっても緑になる

## なぜ

起源: screen-share-app の retro 808, 2026-10-17 (actor の隔離)。swift-smbee の issue 148, 2026-12-10 (Task の cancel)。根拠・実例は `~/dotfiles/_claude/rules-rationale/swift-off-actor-callback-outside-actor.md`。
