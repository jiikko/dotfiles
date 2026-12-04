# 1162 (ux): mutate-verify が、repo の bin/mutate と .wt-setup を案内しない

起票日: 2026-12-04

## 概要

obaket (Swift) で `mutate-verify` を使ったら、1 本の変異に 10 分前後かかり、さらに 2 回つまずいた。repo には、今の作業ツリーで当てて
戻す `bin/mutate` (ビルドの成果物を使い回せる) と、worktree の下準備をする `.wt-setup` があったが、`mutate-verify` はどちらも案内しない。
詰まった場面で、この 2 つを案内する。

## 詳細 (obaket issue 1707 の変異の検証、2026-12-04)

- **毎回 1 から build する**: `mutate-verify` は変異ごとに `$TMPDIR/dotfiles-mutant.<pid>` に使い捨ての worktree を作る。`.build` が空から始まるので、
  `shared` の全 target を毎回作り直した (2 本で 20〜30 分)。obaket の `bin/mutate` は今の作業ツリーで当てて開始時の commit へ戻すので、
  変えたファイルの分の incremental build で済む (`bin/mutate --help` の冒頭に、使い捨ての worktree の道具とは別だと書いてある)
- **`--syntax` を推定できず rc=2**: `.swift` は推定の対象外 (拡張子は shell / python / ruby と、shebang だけ)。案内の例は Go だけだった
- **構文検査が変異前の本物で落ちて rc=3**: 使い捨ての worktree には gitignore された `shared/Package.resolved` が無い。branch で参照する依存
  (swift-smbee) が tip を拾い、型の不一致で build が落ちた。obaket は umbrella の `bin/wt create` が worktree を作るときに `.wt-setup`
  (`bin/sync-shared-resolved` で pin を揃える) を打つが、`mutate-verify` の worktree では走らない。`--syntax` の先頭に `bin/sync-shared-resolved &&` を書いて通した

global rule (`mutation-verify-new-tests.md`) は「手で組む前に repo の `bin/` に固有の変異の道具が無いかを見る」と書いているが、使う側が
読み飛ばすと道具の側からは何も言わない。

## 対応方針

- 詰まった場面 (構文検査を推定できない・構文検査が変異前の本物で落ちる・baseline が赤い) に限って、repo に実行可能な `bin/mutate` があれば、
  今の作業ツリーで当てる道具として案内する。`.wt-setup` があれば、この道具の worktree では走らないので、要るなら `--syntax` の先頭で打つよう案内する
- 毎回は出さない。dotfiles も `bin/mutate` を持つが shell が主で、`mutate-verify` が向いている。毎回出すと雑音になる
- 採らない: `.wt-setup` を worktree で自動で打つ。obaket の `.wt-setup` は `make -C macOS setup` (xcodegen と hooksPath の設定) も打ち、
  hooksPath は共有の git の設定に書く。worktree の外を書く処理を、道具が知らせずに走らせることになる
- 採らない: `.swift` の構文検査の推定 (`swift build --build-tests`)。Package.swift の場所と、上の pin の揃え方が repo ごとに違う

## 関連ファイル

- `devtool/bin/mutate-verify` (`hint_repo_tools`)・`tests/devtool/test_mutate_verify.sh` (ケース 53〜55)
- obaket の `bin/mutate` (devtool の `mutate` の wrapper)・`.wt-setup`
- obaket issue 1707 (踏んだ作業)

## 進捗

- [x] 詰まった 3 つの場面で `bin/mutate` と `.wt-setup` を案内する (`hint_repo_tools`)
- [x] テスト 3 件 (推定できない → rc=2 で両方を案内 / 変異前に落ちる → rc=3 で案内 / 道具の無い repo では案内しない)
- テスト: `tests/devtool/test_mutate_verify.sh` が 54 件とも通る。変異で red を確認: `hint_repo_tools` を何もしない関数にする (ケース 53 の「推定できないときに bin/mutate を案内していない」で落ちる)
- 反証レビュー: 優先度の低い ux で、issue の反証レビューの規約 (B 節) どおり自分のレビューで済ませた
