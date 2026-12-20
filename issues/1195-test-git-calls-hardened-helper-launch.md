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
  helper の形は、`"git"` の前に文字列の引数が無く、後ろに引数が続き、その引数が関数リテラル・`[]string` 以外の複合リテラル・文字列でないリテラルを含まない呼び出し
  (fmt・errors・filepath・log・slog・flag などの package・os/exec の他の関数・append は除く)。起動口と GitArgs 系は import の path で照合する
- 通す形: `"git"` の後ろが GitArgs 系 (GitArgs / GitRepoArgs / GitArgsLazyFetch) の結果の展開 1 つだけ。`append` は先頭で決める。
  変数は、外側の関数 (か、関数リテラルを入れた package の変数の宣言 1 つ) の中の同じ名前への代入・引数・名前付きの返り値を集め、すべてが守られた値・自分自身 (`b = append(b, x)`)・値の無い宣言のどれかで、守られた値が 1 つ以上あるときだけ通す (スコープは区別しない)。値の無い宣言と自分自身への append の組、同じ package の変数と同じ名前は通さない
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
- [x] 敵対レビュー 1 周目 (opus、120b4cbeb を対象)。報告の項目は 18 (P1 2・P2 7・P3 9。FR10 / FR11 は 1 項目)。どれも今の src では出ず、書かれうる形を fixture で示したもの。
  直したもの 13 / 通しているのに赤のまま残したもの 2 / 検出しない形として doc に書いたもの 3。
  commit「WIP: 敵対レビュー 1 周目の指摘を直す。…」

  | 指摘 | 形 | 扱い |
  |---|---|---|
  | P1-a | 引数を条件つきでだけ GitArgs に通す・名前付きの返り値 (旧は拾っていた = 回帰) | 直した: 引数・名前付きの返り値・受け手を「値を決められない」に数える |
  | P1-b | `logger.Warn("…", "cmd", "git", "err", err)` が誤検出 | 直した: "git" より前に文字列の引数があればコマンド名とみなさない |
  | P2 FG2 | 引数と同じ名前を内側のブロックで shadow (回帰) | 直した: 変数を外側の関数全体から集め、引数を含める (スコープは区別せず保守的な側) |
  | P2 FG3 / FR9 | 関数リテラルの中の起動と、外の関数の変数 (素の値の素通り・守った値の誤検出) | 直した: 見る範囲を外側の FuncDecl 全体にした |
  | P2 FR2 | GitArgs の引数の中の "git" (pathspec) が誤検出 | 直した: subproc の GitArgs 系の呼び出しの中は見ない |
  | P2 FR1 | `runOK(ctx, "brew", "info", "git", …)` が誤検出 | 直した (P1-b と同じ規則) |
  | P2 FR6 | slice で受ける runner に GitArgs の結果を渡すと誤検出 | 直した: 展開しない 1 引数も通す |
  | P2 FG5 | `exec.Command("env", …, "git", …)`・`nice git` が素通り (旧も拾わない) | 検出しない形に書いた: ログ・別のコマンドの引数と字面で区別できない |
  | P3 FR4 | `flag.String("git", …)`・`flag.Bool` が誤検出 | 直した: flag を起動でない package に足す |
  | P3 FR5 | `append(argv, "git", …)` が誤検出 | 直した: append は起動と見ない。argv を組んでから起動する形は検出しない形に書いた |
  | P3 FR10 / FR11 | 自前の可変長の helper (`setKV`・`errorf`) が誤検出 | 直した (P1-b と同じ規則) |
  | P3 FR7 | GitArgs の結果の前に `-C dir` を append すると赤 | 赤のまま: 守られているかを先頭の値で決めるため。`GitArgs("-C", dir, …)` に書き換えて通す (doc) |
  | P3 FR8 | GitArgs を自前の関数で包むと赤 | 赤のまま: 包んだ関数の中身までは追わない。呼び出し側で subproc.GitArgs を通す (doc) |
  | P3 FG4 | `exec.Cmd{Path: …}` の複合リテラル (旧も拾わない) | 検出しない形に書いた |
  | P3 FG9 | 別の型の `.GitArgs` メソッドを守られたと扱う | 直した: 呼び出し先を import の path で照合する (subproc の関数だけ) |
  | P3 FG8 | alias した `osexec.Command("git")` が素通り (旧は拾っていた) | 直した: 起動口も import の path で照合する |
  | P3 走査 | testdata の下を見ない | 検出しない形に書いた (testdata の fake は build して走らせても production ではない) |

  外したもの (レビュアーが指摘に数えなかった): 起動の後の `cmd.Args` の書き換え・GitArgs の結果の要素の書き換え。意図的な迂回に近いので、検出しない形として doc に書いた。
  直した後、前の周の fixture で、素通りの 7 件は全部違反になり、誤検出は FR7・FR8 の 2 件だけになった。本物の src は 26 件で緑のまま。
  実装をわざと壊して確かめた: 引数の数え入れを外す・「前に文字列があれば起動ではない」を外す → どちらも `TestScanReportsExactlyTheWantLines` が赤 (mutate-verify rc=0)
- [x] 敵対レビュー 2 周目 (opus、fffa92c29 を対象)。1 周目の指摘は全部直っていた (前の周の fixture で確かめた)。新しい項目は 8。直したもの 5 / doc に書いたもの 3。
  commit「WIP: 敵対レビュー 2 周目の指摘を直す。…」

  | 指摘 | 形 | 扱い |
  |---|---|---|
  | P1-1 | slice で受ける runner に `[]string{...}` の素の値を渡すと素通り | 直した: `[]string` の複合リテラルは起動の引数に数える (map・構造体は数えない) |
  | P1-2 | `var a []string` の後、分岐の両方で GitRepoArgs / GitArgs を入れると赤 | 直した: 値の無い宣言は守られた値とも守られていない値とも数えない (後の代入で決める。代入が無ければ赤) |
  | P2-3 | `fs.String("git", def, …)`・`wrapErr("git", err)` が赤 (今の src に 0 件) | doc に書いた: git を起こさないのに赤になる形。引数の名前を変えるか "git" を変数で渡す |
  | P2-4 | package の変数と同じ名前を内側で GitArgs に通して shadow すると素通り | 直した: 同じ名前の package の変数の初期値も集める |
  | P2-5 | package の変数に入れた関数リテラルの中の起動を、同じファイルの別の関数の引数で赤にする | 直した: package の変数の宣言そのものを範囲にする |
  | P3-6 | GitArgs・GitCommand の引数の中の素の git の起動を見ない (1 周目の修正で入った) | 直した: GitArgs 系の呼び出し自身だけを判定から外し、中の呼び出しは見る |
  | P3-7 | `exec.Command("sh", "-c", "git status")` | doc に書いた: シェル経由の起動は検出しない |
  | P3-8 | subproc を dot import すると、通していても赤 | doc に書いた: 通しているのに赤になる形 |

  実装をわざと壊して確かめた (どれも `TestScanReportsExactlyTheWantLines` が赤。mutate-verify rc=0): `[]string` のリテラルを起動と見ない・値の無い宣言を守られていない値に戻す・package の変数を集めない
- [x] 敵対レビュー 3 周目 (opus、c8d8c3fec を対象)。前の 2 周の指摘は戻っていなかった。新しい項目は 7 (2 周目の修正が持ち込んだもの 5・取りこぼし 2)。直したもの 6 / doc に書いたもの 1。
  2 周目の「package の変数の宣言を丸ごと範囲に入れる」をやめ、名前だけで保守的な側に倒す形に変えた。commit「WIP: 敵対レビュー 3 周目の指摘を直す。…」

  | 指摘 | 形 | 扱い |
  |---|---|---|
  | P1 S1 | `var args []string; args = append(args, "-C", dir, …)` の後、条件つきで GitArgs に通すと素通り (2 周目で入った) | 直した: 値の無い宣言と自分自身への append の組は通さない |
  | P1 S3 | 関係ない package の変数の関数リテラルの中の `args := GitArgs(…)` で、別の関数の素の `args` が素通り (2 周目で入った) | 直した: package の変数の宣言の中には降りない |
  | P1 F1 | package の変数の関数リテラルの引数 `args` のせいで、同じファイルの `args` の起動が全部赤 (2 周目で入った。treefiler の `openCommand` がこの形) | 直した (S3 と同じ) |
  | P1 F2 | 別の package の変数の関数リテラルの局所変数 `out` のせいで赤 (2 周目で入った) | 直した (S3 と同じ) |
  | P2 F3 | `allow("git", []string{"status"})` が赤 (2 周目で入った) | doc に書いた: slice で引数を受ける runner と字面で区別できない。"git" を変数で渡す |
  | P2 S2 | package の変数を init で素の値にし、使う関数で条件つきで GitArgs に通すと素通り | 直した: 同じ package の変数と同じ名前は「通していない」に倒す (代入の場所を追わない) |
  | P2 S4 | package の変数を別のファイルに置いて shadow すると素通り (2 周目の収集はファイル単位だった) | 直した: package の変数の名前を同じ dir の全ファイルから集める |

  通しているのに赤になる形に 2 つ足した (package の変数に入れた GitArgs の結果・局所変数の名前が package の変数と同じ / 値の無い宣言の後に自分自身への append)。今の src に該当は無い (26 件で緑)。
  実装をわざと壊して確かめた (どれも `TestScanReportsExactlyTheWantLines` が赤): package の変数の名前で倒すのを外す・値の無い宣言と append の組を通す
- [x] 敵対レビュー 4 周目 (opus、f2f2c5885 を対象)。P1 は 0 件。前の 3 周の指摘は戻っていなかった。新しい項目は 9 (直したもの 3 / doc に書いたもの 6)。
  脅威モデル (うっかりの通し忘れ) の中で素通りがもう出ず、残りは保守的な側の赤と、意図して回り道をした形だけなので、ここで区切った。commit「WIP: 敵対レビュー 4 周目の指摘を直す。…」

  | 指摘 | 形 | 扱い |
  |---|---|---|
  | P2 N1 | `tmp := append(args, …)` で別の変数を経由し、条件つきで GitArgs に通してから `args = tmp` | doc の「検出しない形」に書いた: 値の無い宣言と自分自身への append の組は同じ変数の上でだけ見る。流れを追わないと決まらない |
  | P2 N4 | `addRepo(&args, dir)` で、ポインタを受けた関数の中で書く | doc の「検出しない形」に書いた (ポインタ越しの置き換え) |
  | P2 F1 | 条件で GitArgsLazyFetch と GitArgs を選んだ後に `args = append(args, "--", path)` が赤 | doc の「通しているのに赤になる形」を、GitArgs の結果に後から足す形も読み取れる文面にした。直し方は宣言を GitArgs 系の呼び出しで初期化すること |
  | P2 F4 | `var a []string` に GitRepoArgs を入れた後で `-z` を append すると赤 (tmpclean の形を、先に宣言した変数で書いたもの) | F1 と同じ。今の tmpclean は `:=` で初期化しているので緑 |
  | P2 F2 | 同じ関数の別のブロックで `var out []string; out = append(out, n)` と積むと、`out := GitArgs(…)` の起動が赤 | doc の「同じ外側の関数の別の場所で同じ名前を素の値に使う」に、この積み上げの例と直し方 (別の名前を付ける) を書いた |
  | P3 G1 | 同じ dir の `//go:build ignore` の package main の `var args` を package の変数に数える | 直した: package の変数は同じ dir の同じ package 名のファイルからだけ集める。fixture `rv3/gen.go` |
  | P3 範囲 | 範囲を ValueSpec から GenDecl に戻しても go test が緑だった | 直した: 同じ `var (…)` の中の 2 つの関数リテラルが局所変数 `out` を持つ形を `rv3/a.go` に足した |
  | P3 N2・N3 | 括弧つきの左辺 `(args) = raw`・`p := &args; *p = raw` | doc の「検出しない形」に書いた (意図して回り道をした形で、脅威モデルの外) |
  | P3 | `inspectCalls` の意味の無い `{ }` のブロック | 直した |

  実装をわざと壊して確かめた (どれも `TestScanReportsExactlyTheWantLines` が赤): 範囲を GenDecl に戻す・package の変数を dir だけで分ける (package 名を見ない)
- [x] root の `make test` (rc=0。1 回目は新しい package の PACKAGES.md の載せ忘れと、rv.go と rv3/b.go の同じ形の fixture で赤。生成し直し、rv.go の方を外して通した)
