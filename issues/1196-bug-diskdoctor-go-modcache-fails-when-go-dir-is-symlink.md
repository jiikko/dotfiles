# 1196 (bug): diskdoctor の Go の module キャッシュの 3 行が、~/go が symlink だとどれも診断できずになる

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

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
