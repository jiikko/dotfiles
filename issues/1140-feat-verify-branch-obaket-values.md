# 1140 (feat): obaket で verify-branch を使えるように、値のファイルを作り swift-app.md を実物で直す

起票日: 2026-12-02

## 概要

global の skill `verify-branch`（1138）は、種類のファイルと repo の値を読んで動かす。obaket（Swift のアプリ）の値のファイルはまだ無い。
`_claude/skills/verify-branch/swift-app.md` は一般論で書いてあり、obaket の実物では確かめていない。
2026-12-02 に作業した Mac には my-products の checkout が無く、読めなかった。

## 対応方針

my-products の checkout がある Mac で行う。

1. my-products の `CLAUDE.md` と `.claude/rules/` を読み、修正後に debug API で検証する rule を探す。ユーザーは在ると記憶している（2026-12-02 時点で未確認）
2. obaket の値のファイルを置く。置き場所は次のどちらか
   - `apps/obaket/macOS/.claude/verify-branch.md`
   - `apps/obaket/macOS/docs/debug-api.md` の「verify-branch の値」の節
   - 検証の手順（debug API の client・口の一覧）は写さない。上の rule と `docs/debug-api.md` を参照する
   - 書くのは、種類（swift-app）・ビルドと起動・`log show` の subsystem・対象外のパス
3. obaket で 1 回 `verify-branch` を回し、`swift-app.md` の一般論が成り立たない所を直す（ログの取り方・起動中のアプリが差分を含むかの見方など）

## 受け入れ条件

- [ ] obaket の値のファイルがあり、global の SKILL.md の探す順で見つかる
- [ ] obaket のブランチで `verify-branch` を 1 回回し、アーティファクトが出る
- [ ] `swift-app.md` の直した所を dotfiles に push した（直す所が無ければ、その旨をここに書く）

## 関連

- 1138（retro）
- skill `improve-debug-api`（obaket の debug API の docs から値を読む前例）
