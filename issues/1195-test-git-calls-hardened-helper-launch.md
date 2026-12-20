# 1195 (test): git の起動の検査が、コマンド名を受け取る helper に "git" を渡す形を見ない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`tests/scripts/test_git_calls_hardened.sh` は、`exec.Command("git", ...)` のようにコマンド名を受け取る起動口へ git を渡す形しか見ない。
helper に `"git"` を渡す形 (tmpclean の `runOK(ctx, d, okRC, "git", args...)`) で GitArgs を通し忘れても緑のまま通る。

## 詳細

- 1192 (tmpclean worktrees) の作業で、tmpclean が `runOK(..., "git", args...)` で GitArgs を通さずに git を起こしていた。検査は緑のまま通り、
  自分で読んで見つけた (1192 の本文)。旧の検査は字句 (grep) で `exec.Command(` / `exec.CommandContext(` / `subproc.CommandContext(` の直後の
  文字列が git の行だけを見ていて、「任意のコマンド名を取る helper に "git" を渡す」を「検出しない形」に挙げていた
- 字句のままでは拾えない: tmpclean の status の呼び出しは `a, err := subproc.GitRepoArgs(...)` を別の行で受け、`runOK(..., "git", a...)` で展開する。
  「行の中に GitArgs( があるか」では、通している呼び出しを違反と区別できない
- 2026-12-20 に数えた今の起動 (master の 1b623b1a4): 起動口の形 5 件と GitCommand 系 19 件はすべて GitArgs を通している。helper の形は tmpclean の 2 件で、どちらも通している
  (`src/tmpclean/worktrees.go` の `wtScan.git` と status の呼び出し)。今の違反は 0 件で、検査の穴だけを塞ぐ

## 対応方針

- 判定を Go の構文木に移す (`src/subproc/gitcallcheck`、起動口は `src/subproc/cmd/gitcallcheck`)。`tests/scripts/test_git_calls_hardened.sh` はそれを `go run` で起こす。
  後半の遅延 fetch の許可リストは shell のまま
- 拾う形: 起動口 (`exec.Command` / `exec.CommandContext` / `subproc.Command` / `CommandContext` / `Output`) のコマンド名の位置の `"git"` (か `/…/git`)。
  helper の形は、`"git"` の後ろに引数が続き、その引数が関数リテラル・複合リテラル・文字列でないリテラルを含まない呼び出し (fmt・errors・filepath などの package と `exec.LookPath` は除く)
- 通す形: `"git"` の後ろが GitArgs 系 (GitArgs / GitRepoArgs / GitArgsLazyFetch) の結果の展開 1 つだけ。`append` は先頭で決める。
  変数は、同じ関数の中の同じ名前への代入がすべて守られた値か自分自身 (`b = append(b, x)`) で、守られた値が 1 つ以上あるときだけ通す
- 検出しない形はパッケージの doc に書く (コマンド名を変数で渡す・`run("git")` のように後ろに引数が無い・別の関数で作った値)

## 関連ファイル

- `src/subproc/gitcallcheck/gitcallcheck.go`・`gitcallcheck_test.go`・`testdata/src/`
- `src/subproc/cmd/gitcallcheck/main.go`
- `tests/scripts/test_git_calls_hardened.sh`
- `src/subproc/CLAUDE.md` (git の起動の口の節)

## 進捗

- [x] 検査器と fixture のテスト (`// want` の行だけが違反になる)。commit「WIP: git の起動の検査を構文木で見る。helper に "git" を渡す形も拾う (issue 1195)」
- [x] 本物の src で緑: `✓ git の起動 26 件はすべて GitArgs を通す (958 ファイルを走査)` (旧は 24 件。tmpclean の helper の 2 件が増えた)
- [x] 実装をわざと壊して、検査が落ちることを確かめた (mutate-verify、3 本とも rc=0):
  - tmpclean の `wtScan.git` の `subproc.GitArgs(args...)...` を `args...` に戻す → `✗ git を GitArgs を通さずに起動している: …/tmpclean/worktrees.go:136: runOK`
  - 検査器の helper の判定を外す (`if i == len(call.Args)-1` を常に真) → `TestScanReportsExactlyTheWantLines` が赤
  - 自己参照を「通す」にする (`return self` → `return guarded`) → 同じテストが赤 (引数に append しただけの変数を通す退行)
- [x] `make -C src/subproc lint test` rc=0
- [ ] 敵対レビュー (opus)
- [ ] root の `make test`
