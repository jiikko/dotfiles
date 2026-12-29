# 1240 (bug): ディスクイメージをマウントしたままのフォルダを、ゴミ箱へ移せてしまう

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-29〜）

起票日: 2026-12-29

## 概要

`safefs.TrashMove` は、移すフォルダの中に何かがマウントされているかを見ない。マウントしたままでも移動は成功し、マウントもゴミ箱の中へ付いて行く。
その後はゴミ箱を空にできない。書き込めるイメージなら、`rm -rf` で消したときに、イメージの中身まで消える。

## 起きたこと

2026-12-01 に、`cleanup-tmp-dir` (`tmpclean apply`) が `$TMPDIR` の `com.docker.install/` を、中のマウント (Docker Desktop のインストーラのイメージ) ごとゴミ箱へ移した。
ゴミ箱は「使用中」で空にできず、2026-12-28 に、ユーザーが `hdiutil detach` で外してから消した。

## 確かめたこと

2026-12-29 に、このために作ったイメージで試した。

| 試したこと | 結果 |
|---|---|
| 一時の dir のフォルダの中に読み取り専用のイメージをマウントし、`tmpclean` の `plan` → `apply` を通す | 移った (rc=0・`moved: 1`・`failed: 0`)。マウントはゴミ箱の中に移った |
| 移した直後に外す | `hdiutil detach` は、今の path でも装置の名前でも「リソースが使用中です」で失敗する。`diskutil unmount` も失敗する。`umount <今の path>` なら外れ、その後の `hdiutil detach /dev/diskN` も通る |
| 書き込めるイメージの入ったフォルダを `rm -rf` で消す | **イメージの中身が全部消えてから**、マウント先で `Resource busy` になって止まる (rc=1) |
| 同じフォルダを `rm -rfx` (マウントをまたがない) で消す | マウント先で `Resource busy` になって止まる (rc=1)。イメージの中身は残る |
| 同じフォルダを Go の `os.Root.RemoveAll` で消す | マウント先で `resource busy` になって止まる。イメージの中身は残る |
| マウントした後に親のフォルダを改名し、マウントの一覧 (`getfsstat`) を取る | 一覧は今の path を返す (`MNT_NOWAIT` と `MNT_WAIT` のどちらも。親と、親の親を改名して 3 回) |
| Finder の「ゴミ箱を空にする」 | 試していない |

2026-12-28 は `hdiutil detach` で外れたのに、移した直後は外れない。違いの理由は確かめていない。

同じことが起きる所:

- `safefs.TrashMove` を呼ぶ 4 か所: `src/tmpclean/apply.go`・`src/doctor/uninstall/apply.go`・`src/doctor/disk/delete.go`・`src/treefiler/filer/fileops.go`
- `scripts/clean_tmp.sh` (`make clean-tmp`) の `rm -rf`。冒頭のコメントの「未確認: tmp の下にマウントポイントがあると rm -rf がその先へ入りうる」は、上の表の `rm -rf` の行で確かめた形
- skill `cleanup-tmp-dir` の「名指しされた repo の tmp/ の分け方」。Claude が `mv -n` で移すとき、マウントは残す条件に入っていない
- `git worktree remove` を打つ `bin/land` と、pro-con の片付け (`src/pro-con/wtclean/clean.go` の `removeWorktree`)。git が無視する dir の下にマウントがあると、イメージの中身を消してから止まる
  ([1192](done/1192-feat-cleanup-tmp-dir-worktree-scan-command.md) で再現)。`tmpclean worktrees` だけは、中のマウントを見て残す (`nestedLoss`)
- glogx の doctor 画面が `rm` で消す経路 (`src/doctor/disk/delete.go` の `removeItem`)。`os.Root.RemoveAll` なのでイメージの中身は残るが、フォルダのほかの中身は途中まで消え、残りが `.glogx-delete-<乱数>` という名前で残る

## 対応方針

- `safefs` に、「この dir の中 (dir 自身を含む) にマウント先があるか」を答える関数を 1 つ足す。`TrashMove` は移す直前に、`removeItem` は改名する直前に、pro-con の `removeWorktree` は消す直前に呼び、あれば断る。
  木を歩かないので、フォルダの大きさに関わらず速い
  - 一覧は `getfsstat` の `MNT_NOWAIT` で取る。`MNT_WAIT` は、応答しないネットワークの volume を待つことがある (treefiler は、画面の処理の中で返りを待つ)
  - 一覧の path は実体の path (`/private/var/…`) で返る。比べるフォルダも、`getattrlistat` (`ATTR_CMN_FULLPATH`) で取った実体の path にし (フォルダを開くと、読む権限の無いものまで断る)、大小を区別しない `safefs.WithinFold` で比べる
  - 一覧を取れないときは断る
  - 断る文に、マウント先の path と外し方 (`umount <path>`) を入れる
- `scripts/clean_tmp.sh` と `bin/land` は、消す前に、`mount` の出力に「` on <消す dir>/`」か「` on <消す dir> (`」が在るかを見る。消す dir の綴りは、`mount` と同じディスク上の綴り (`/bin/pwd -P`) に揃える。path を切り出さないので、空白を含んでも外れない。
  `clean_tmp.sh` の `rm` には `-x` も付ける (見た後にマウントされたとき)
- skill の残す条件に「中に何かがマウントされている (`mount` に出る)」を足す

採らない案:

- 木を歩いて、volume の番号の違いを見る (`nestedLoss` と同じ形): フォルダが大きいほど遅く、歩き終えてから移すまでの間にマウントされる隙間も長い
- `tmpclean` の候補を選ぶ段だけで外す: ほかの 3 つの呼び出し元に残る

## 受け入れ条件

- [x] 中にマウントのあるフォルダを `TrashMove` に渡すと、移さずに、マウント先の path を含む理由で失敗するテスト (本物のイメージをマウントし、後始末で必ず外す)
- [x] マウントした後に親を改名したフォルダも断る
- [x] マウントの無いフォルダは、今までどおり移せる。名前の先頭が同じだけの隣のフォルダにマウントがあっても、断らない
- [x] マウントの一覧を取れないときは、移さずに失敗する
- [x] `tmpclean apply` で、移せなかったものとして理由が出る
- [x] `removeItem`・`removeWorktree`・`make clean-tmp`・`bin/land` が、中にマウントのあるものを消さずに残し、理由を出す

## 進捗

2026-12-29 に、受け入れ条件を全部満たした。

- 「fix(safefs): 中に何かがマウントされているフォルダを、移さず・消さずに残す」: `safefs.RefuseMountInside` と `bin/lib/mount_inside.sh` を足し、対応方針の全部の経路から呼ぶ。`make test`・`make test-self` は rc=0
- 「fix(safefs): 読む権限の無いフォルダを断らない・改行のある名前のマウントを見落とさない」: 敵対的レビュー (opus) の指摘の直し

敵対的レビューの指摘は 6 件 (P1 は 0 件)。直した 5 件: 読む権限の無いフォルダを断っていた・shell の検査が改行のある名前を見落とす・テストの後始末が 2 回目に 0 を返す・
テストを途中で止めたときの外し方が書かれていない・この issue の文と実装の違い (大小の区別)。

直さない 1 件: マウントしたまま親を深い所へ移し、マウント先の path が 1024 バイトを超えると、一覧の path の頭が欠けて見落とす。直す前から移せていた形。
欠けたかを一覧から決められず、長い path が 1 つあるだけで全部を断ることになる。再提起するなら、実際に起きた例を添える。

直した差分の 2 周目のレビューは、P1・P2 が 0 件。新旧の path の取り方を、4 種類のボリュームと実在のフォルダ 506 個で比べ、違ったのは前が権限で開けなかった 36 個だけだった。

確かめていないこと: CI の runner でのイメージのマウント (push の後に見る)・応答しないネットワークの volume の中のフォルダ・Finder の「ゴミ箱を空にする」。

## 関連

- [1192](done/1192-feat-cleanup-tmp-dir-worktree-scan-command.md): 使っていない worktree の片付けで、同じ問題を直した
- [729](done/729-bug-clean-tmp-judges-dirs-by-top-level-mtime-only.md): `make clean-tmp` が「検出しない」と記録していた
