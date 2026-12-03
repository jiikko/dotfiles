# 1149 (retro): glogx の全観点の監査で、範囲を差分へ絞ったことを先に言わなかった

起票日: 2026-12-03

## 概要

`/all-audit-on-diy src/glogx` (記録は 1148) の振り返り。

## どこで踏んだか / 何が回りくどかったか

### 1. 範囲を差分に絞ったことを、始める前に言わなかった

- 引数は `src/glogx` 全体 (非テスト 111 ファイル・全 .go 75,280 行)。前回の全体監査 844 以降の差分を重点にすると決めたが、ユーザーには言わず、
  記録の issue (1148) にだけ書いた。ユーザーが「見つかった課題の修正は終わったの？」と聞いた時点でも、絞ったことは伝わっていなかった。
  差分の中でも、commit message に `変異`・`敵対` の語がある commit は要所だけを読んだ (語の有無をレビューの有無の代わりにした)
- 提案 (一般形): 引数で渡された範囲を狭めると成果物が実質的に変わるなら、始める前に確認を取る。
  読む深さを分ける基準は、代わりの印 (commit message の語) でなく、レビューの記録そのものから取る。
  前者は `~/.claude/CLAUDE.md`「依頼されたスコープをそのまま完遂する」に既にあり、適用し損ねた。
  切り出し先: skill `all-audit-on-diy` に足した (済。機械で止められるか: 文)。
  1 節に「差分へ絞るなら確認を取る」と深さの基準、骨組みに起点の commit、4 節に「深く読んでいない範囲」の節を足した。
  常時読み込みの rule には足さない。同じ規範が CLAUDE.md にある (global 層の上限の残りは前に 2 字と測った。この retro では測り直していない)

### 2. 素の `go vet ./...` が消えた worktree のパスで落ちた

- `can't parse raw cgo file: open /Users/koji/dotfiles-wt-1119/src/glogx/ime_tis_darwin.go` で止まった。887 と同じ形 (`-trimpath` の下で cgo の生成物が絶対パスの `//line` を持ったまま共有される)。
  887 の修正は `scripts/golangci_lint.sh` の経路にだけ `CGO_CPPFLAGS` を足したので、`make lint` は通るが素の `go vet` は落ちる
- 却下 (直さない): 素の `go vet ./...` はどの gate (make lint・make test・CI) にも無く、golangci の govet が同じ解析を回す。
  gate にある vet は `vet-gorules` の `go vet -tags ruleguard ./gorules` だけ。
  一般形は「共有の状態の汚染を直すときは、その状態を読む経路を全部数える」。
  `survey-receiver-guards-before-passing-new-values.md` の「崩せる経路を全部挙げる」に近い形で既にある (機械で止められるか: 文)

### 3. cd を重ねて別の dir で go test を打ち、grep で絞った出力から失敗の理由が消えた

- `cd ../.. && cd ..` で src/ に出てから `go test ./internal/doctorview/` を打ち、rc=1 と、grep に何も当たらない出力だけが出た。テストの red と取り違えかけた
- 却下 (既存の rule): 「検査の出力を grep で削って読まない」は `verify-execution-not-just-exit-code.md` に既にある。
  cwd の持ち越しは `commit-with-pathspec.md` の pathspec の節が同じ形を扱う。
  機械で止められるか: hook (出力を削る形は `warn-truncated-verification-output.sh` が知らせる)

### 4. audit-log の出力ファイルの欄が、done へ送った直後に古いパスになる

- 1148 を audit-log に `issues/1148-…` と書いた直後に done へ送った。`scripts/issue_done.sh` は audit-log も走査するが、書き換えるのは `](…)` のリンクの形だけで、audit-log の行は素のパスなので張り直されない
- 却下: 過去の行も全部同じ形 (844 の行も `issues/844-…` のまま)。番号で引けるので、読む側は困らない

## 残り

なし (1 は skill に足した。2〜4 は却下)。

## 進捗

- 2026-12-03: 起票・1 の skill の追記
- 2026-12-03: 反証レビュー (opus 1 体・読み取りのみ) の指摘 P2 2 件・P3 5 件を全部当てた。
  skill は「先に言う」を「確認を取る」に変え、深さの基準をレビューの記録そのものに変え、「深く読んでいない範囲」の節を 4 節に定義し、起点の commit を骨組みへ移した。
  retro は 2〜4 の引用先と原因の書き方を実装に合わせた
