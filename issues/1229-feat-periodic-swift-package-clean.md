# 1229 (feat): `~/src` の下の Swift package の `swift package clean` を定期的に実行する

起票日: 2026-12-24

## 概要

`~/src` の下の `.build` (SwiftPM のビルドの成果物) が溜まるので、`swift package clean` を人が打たなくても定期的に実行されるようにしたい (ユーザー要望 2026-12-24)。
今は skill `cleanup-tmp-dir` が大きさと片付け方を見せ、人が package ごとに打っている。

## 実測 (2026-12-24、この機械)

`find ~/src -maxdepth 10` で見つけた `.build` は 57 個で 106 GiB (1 回の `du -skP` の合計)。うち git worktree のもの (パスに `-wt-` を含む) が 39 個で 88 GiB。

| 最後の更新 (`.build` とその直下の mtime の新しい方) | 個数 | 大きさ |
|---|---|---|
| 7 日未満 | 44 | 84.8 GiB |
| 7〜30 日 | 6 | 17.2 GiB |
| 30 日以上 | 7 | 4.3 GiB |

- 隣に `Package.swift` が無い `.build` が 5 個ある。そこでは `swift package clean` を打てない
- `swift package clean` が消すのはビルドの成果物で、依存の checkout (`checkouts`・`repositories`) は残る。依存が 1 つの小さな package で 18 MB → 240 KB になった (Swift 6.4.4)。
  `swift package reset` は `.build` ごと消す

## issue 220 との関係

issue 220 は `~/src` の下の `build`・`.build`・`target` を対象に、180 日以上触っていないプロジェクトに限ってコマンドを見せるだけ (`DeleteVia: propose`) から始める案を書いた (実装していない)。
この issue は `.build` だけを扱い、その案と次の 2 点が違う。

- 見せるだけにせず、自動で実行する (今回の要望)
- 180 日で絞ると、上の表のとおり対象は多くても 4.3 GiB。日数を短くしないと、溜まる分はほとんど減らない

## 決めること

- [ ] ビルド・テストが動いている package の見分け方。古さだけでは、判定の後に始まったビルドを避けられない
- [ ] 対象にする古さ。案: 7 日以上更新の無いもの (今なら 21.5 GiB)。短くするほど空くが、作業中の package の次のビルドが最初からになる
- [ ] 間隔と起動のしかた。案: 1 日 1 回、`_claude/hooks/tmpdir-swift-sweep.sh` と同じ起こし方 (SessionStart hook が裏で起こし、lockman で 1 本にする)。消してよいかの判定は別に要る (あちらは `tmpclean sweep` が空の dir だけを消す)。Claude Code を起動しない日は走らない。launchd なら走る
- [ ] worktree の `.build` も対象に含めるか。worktree を消せば一緒に消えるが、大きさの 8 割を占める

## 受け入れ条件

- [ ] ビルド・テストが動いている package の `.build` には触らない
- [ ] 消した package・失敗した package とその理由・空いた大きさが記録に残る
- [ ] 1 つの package で失敗しても、残りの package は処理する
- [ ] skill `cleanup-tmp-dir` の `.build` の行 (「自分で減るか」の列) と `src/doctor/disk/catalog.go` のコメントを、自動で消す動きに合わせて直す

## 関連ファイル

- `_claude/hooks/tmpdir-swift-sweep.sh`: 1 日 1 回、裏で起こす前例 (issue 851)
- `_claude/skills/cleanup-tmp-dir/SKILL.md`: `.build` の大きさを測るコマンドと片付け方の表
- `src/doctor/disk/catalog.go`: `~/src` のビルド成果物をカタログに載せない理由
