# 1196 (bug): diskdoctor の Go の module キャッシュの 3 行が、~/go が symlink だとどれも診断できずになる

起票日: 2026-12-20

## 概要

`~/go` が symlink (GOPATH を外付けのディスクなど別の場所へ置いた形) だと、`bin/diskdoctor` と glogx の doctor 画面の
Go の module キャッシュの 3 行 (`go-modcache` / `go-modcache-uninstalled` / `go-modcache-other`) が、どれも「診断できず」になる。
キャッシュがあるのに大きさが出ず、合計にも入らない。issue 1194 の codex-review で見つかった (r3-1)。1194 の前から同じ挙動。

## 詳細

- 大きさを測る前に、全部の行で `validateTarget` (`src/doctor/disk/paths.go`) が「経路の途中 (親ディレクトリ) に symlink があれば拒否」を当てる
  (`src/doctor/disk/scan.go` の `sizePaths`)。Go の 3 行は、glob が当てた生のパス (`~/go/<版>/pkg/mod`) を候補に入れるので、親の `~/go` で断られる
- この守りの目的は、rm・ゴミ箱で消す行が symlink を辿ってリンク先を消さないこと (`validateTarget` のコメント: 「filepath.EvalSymlinks は使わない: 最終ターゲットまで解決してリンク先を消す経路が生まれる」)
- Go の 3 行はパスを消す経路を持たない。現行の行は `cli:go clean -modcache` (go が GOMODCACHE を消す。`planItem` は非 ref の cli の対象パスに触らない)、
  残り 2 行は `propose` (コマンドを見せるだけ)
- 再現: テスト (`TestGoModcacheGuardFollowsSymlinkedGoDir`。`~/go` を別の場所の `go` への symlink にする) で、3 行とも
  `対象パスを拒否: 経路の途中に symlink がある: <HOME>/go` になった (2026-12-20)。この開発機の `~/go` は symlink ではない (`ls -la ~` で dir)

## 対応方針

- Go の 3 行の guard は、世代を分けるときに既に `canonicalPath` で実体のパスを求めている (`got`)。候補に入れるパスを、生のパスから実体のパスに変える。
  世代の分け方 (版の名前・`~/go/pkg/mod` か) は、これまでどおり生のパスから決める (`goModcacheInUse`)
- 同じ実体を指す世代 (版の dir どうしが symlink でつながったもの) は 1 つにまとめ、どれか 1 つでも使う世代 (goenv に入っている版・`~/go/pkg/mod`) なら
  「今の go 以外が使う世代」に入れる。行ごとに生のパスで分けると、同じ実体が「入っていない」と「今の go 以外」の 2 行に入り、合計に 2 回入る
  (大きさを測る `sizePaths` の重複の除き方 `seen` は行ごとなので、行をまたぐ重複は除かない)。今は版の dir の symlink も断るので起きない。実体のパスにすると新しく起きる
- `validateTarget` の規律は変えない (他の行は今までどおり経路の途中の symlink を断る)。実体のパスにも深さ・HOME そのものなどの検査は残るので、
  `~/go` が浅い場所 (`/go` など) を指すときは今までどおり診断できずになる。除外リスト (`excludedRootFor`) は実体どうしで比べるので変わらない
- 画面とコピー (glogx の `y` / `Y`) に出るパスが、`~/go/...` ではなく実体のパスになる。`propose` の行の Detail の手順 (`chmod -R u+w` してから `rm -rf`) を
  そのパスに当てると実体を消す。消したいのはその実体なので、案内は変えない
- 実体のパスを候補にしてよいのは、行の削除経路がパスを消さないから。Go の 3 行の `DeleteVia` が `cli:` (非 ref) か `propose` であることをテストで縛り、
  rm・trash に変えたら落ちるようにする (そのときは実体のパスを消すことになるので、この判断をやり直す)
- 削除の後の確かめ (`go clean -modcache` の後の走査し直し) は、同じ guard を通るので実体のパスどうしで突き合わせる

## 再提起の条件 (採らなかった案)

- **`validateTarget` に symlink を許す引数を足す**: rm・ゴミ箱の行の守りを緩める入口が増える。Go の行だけの事情なので guard の中で閉じる
- **大きさを測るときだけ symlink を辿り、候補には生のパスを残す**: 走査し直しても生のパスどうしは一致するが、symlink の先が差し替わったことを突き合わせで見分けられない (測ったものと次に見るものが別の実体になりうる)
- **ほかの行 (`~/Library/Caches` を symlink にした等) も同じように通す**: rm・ゴミ箱で消す行があり、そちらの守りは要る。実際に symlink で困った行が出たら、その行の削除経路ごとに決める

(反証レビュー 2026-12-20 codex: P2 1 件・P3 3 件。全部を上の本文に入れた)

## 関連ファイル

- `src/doctor/disk/scan.go` (Go の 3 行の guard・`sizePaths`)
- `src/doctor/disk/paths.go` (`validateTarget`)
- `src/doctor/disk/delete.go` (`planItem`・`cliScopeMismatch`)
- `src/doctor/disk/scan_test.go`
- issue 1194 (Go の module キャッシュを 3 行に分けた)

## 進捗

- [x] 候補に実体のパスを入れ、同じ実体を指す世代を 1 つにまとめる (fix(doctor): ~/go が symlink でも Go の module キャッシュの 3 行を診断できるよう、候補に実体のパスを入れる)
- [x] テスト (`TestGoModcacheGuardFollowsSymlinkedGoDir`・`TestGoModcacheGuardAliasedGenerationsLandInOneRow`・`TestGoModcacheEntriesNeverDeleteByPath`) と変異。
  `mutate-verify` で 3 本を当て、全部が赤になった:
  - 候補を生のパスに戻す (`FollowsSymlinkedGoDir`・`AliasedGenerationsLandInOneRow` が赤)
  - 同じ実体の世代のうち最初の 1 つだけで判定する (`AliasedGenerationsLandInOneRow` が赤)
  - `go-modcache-other` の削除経路を `rm` にする (`EntriesNeverDeleteByPath` が赤)
- この開発機の `~/go` は symlink ではないので、実機での確認はしていない (テストの一時の HOME で symlink を作って確かめた)
- [x] codex-review の指摘を直した (fix(doctor): Go の module キャッシュの候補は親の dir だけ symlink を解き、同じ実体かは (dev, ino) で比べる)。
  対応方針の「実体のパスを候補に入れる」は、末尾の `pkg/mod` を解かない形に改めた (下の r1-1)
- [x] `make test` (lint の 1 件を test(doctor): 削除経路のテストの条件を staticcheck (QF1001) の指摘どおりに書き直す で直した後)

## codex-review (2026-12-20、R1〜R6 と集約。台帳 9 件、ID の照合で取りこぼし 0)

| ID | 指摘 | 採否 | 理由・対応 |
|---|---|---|---|
| r1-1 (P1) | 末尾の `pkg/mod` が symlink だと、`go clean -modcache` はリンクだけを消すのに、走査し直しで実体の大きさを解放したと数える | 採った | 直す前の候補はリンク自身だった (大きさはリンクの分) ので、この変更で悪化していた。親の dir だけ symlink を解き、末尾は解かない (`goModcacheIdentity`)。`TestGoModcacheGuardKeepsSymlinkedPkgModAsLink` |
| r1-2 (P2) | 大文字と小文字だけが違う symlink の先が、同じ実体なのに別の世代として 2 行に入る | 採った | 同じ実体かを (dev, ino) で比べる。`TestGoModcacheGuardGroupsAliasesByIdentity` |
| r4-2 (P3) | テストが、候補が symlink を解いた側にあることを縛っていない | 採った | `TestGoModcacheGuardFollowsSymlinkedGoDir` に候補のパスの assert を足した |
| r6-1 (P3) | 別名の判定を「最後の別名だけで決める」変異が既存のテストを通る | 採った | 入っていない版の別名を、入っている版の前と後ろの両方に置いた (`TestGoModcacheGuardAliasedGenerationsLandInOneRow`) |
| r1-3 (P3) | `TestGoModcacheEntriesNeverDeleteByPath` が `cli:rm -rf /固定のパス` を通す | 採らない | テストが守るのは「diskdoctor が候補のパス (Item.Path) を自分で消さない」こと。ref を取らない cli は候補のパスを受け取らないので、固定のコマンドが何を消すかはこの判断と別。cli のコマンドの効果と候補の集合が一致する前提は `planDelete` のコメントのとおり、カタログに cli を足すときのレビューの責務 |
| r4-1 (P2) | 確認の後に `~/go` の symlink を A から B へ付け替えると、B のキャッシュが消え、A の大きさを解放したと数える | 採らない (残る窓) | `planDelete` は実行の直前に走査し直し、同意した集合と違えば `cliScopeMismatch` で止める。残るのはその走査と `go clean` の間の窓だけで、TOCTOU の窓は 0 にできない (sandbox-real-destructive-test-apis の rule)。再提起するなら、走査の直後から `go clean` までの間に人が GOPATH の symlink を付け替える手順と、その頻度の実測を添える |
| r5-1 (P2) | 走査の途中で symlink を付け替えると、現行のキャッシュがその回だけ候補から落ちる | 採らない (残る窓) | GOMODCACHE と glob を別の時刻に読む窓で、1194 から同じ。落ちた回は現行の行が 0 件になるだけで何も消さず、次の走査で戻る |
| r5-2 (P2) | 使い回した行と走査し直した行に、同じ実体が入って合計に 2 回入る | 採らない (この変更の前から) | 行ごとに別の時刻の結果を使い回すと、その間に goenv の状態が変わったとき、同じ dir が 2 行に入る。symlink が無くても起きる 1194 からの仕組みで、この変更が持ち込んだものではない |
| r6-2 (P3) | 使う側の別名があっても、別の別名の stat が失敗すると行ごと診断できずになる | 採らない | 読めない別名があれば診断できずにする (fail-closed) のは 1194 の判断。使う側の別名を先に見たときだけ通すと、結果が別名の並び順で変わる。再現は `versions` を普通のファイルにした壊れた環境 |

変異 (mutate-verify、直した後): 末尾も解く (`KeepsSymlinkedPkgModAsLink` が赤)・パスの文字列で同じ実体を決める (`GroupsAliasesByIdentity` が赤)・最後の別名だけで決める (`AliasedGenerationsLandInOneRow` が赤)。3 本とも、狙ったテストだけが赤になった。

## 結果

- `~/go` が symlink でも、Go の module キャッシュの 3 行が診断でき、世代の分け方は symlink でないときと同じになった (テストの一時の HOME で確かめた。この開発機では未確認)
- 候補のパスは、親の dir の symlink を解いたもの。末尾の `pkg/mod` が symlink なら、候補はリンクのままで、大きさもリンクの分だけを数える (直す前と同じ)
- 残る制約: `~/go` が浅い場所 (`/go` など) を指すと、validateTarget の深さの検査で今までどおり診断できずになる。上の表の r4-1・r5-1 は窓として残る
  - → r4-1 は 1197 で解消 (窓は残るが、付け替えで残った同意した対象を「残っている」と数え、解放量に数えない)

