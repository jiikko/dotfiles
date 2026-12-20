// gitcallcheck は src/ の Go が git を GitArgs 系を通さずに起こしていないかを見る (判定は subproc/gitcallcheck)。
//
//	gitcallcheck [-min-files N] [-min-calls N] <src の dir>
//
// rc: 0 = 違反なし / 1 = 違反あり、または走査が空振り (下限を割った) / 2 = 使い方の誤り・読めないファイル
package main

import (
	"flag"
	"fmt"
	"os"

	"subproc/gitcallcheck"
)

func main() {
	minFiles := flag.Int("min-files", 100, "走査した .go がこれ未満なら空振りとして落とす")
	minCalls := flag.Int("min-calls", 5, "見つけた git の起動がこれ未満なら空振りとして落とす")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "使い方: gitcallcheck [-min-files N] [-min-calls N] <src の dir>")
		fmt.Fprintln(os.Stderr, "src の下の非テストの .go (subproc 自身を除く) が git を起こすとき、引数に subproc.GitArgs 系を通しているかを見る。")
		fmt.Fprintln(os.Stderr, "rc: 0 = 違反なし / 1 = 違反あり・空振り / 2 = 使い方の誤り・読めないファイル")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	res, err := gitcallcheck.Scan(flag.Arg(0), "subproc")
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ 走査に失敗した: %v\n", err)
		os.Exit(2)
	}
	for _, v := range res.Violations {
		fmt.Fprintf(os.Stderr, "✗ git を GitArgs を通さずに起動している: %s\n", v)
	}
	if res.Files < *minFiles {
		fmt.Fprintf(os.Stderr, "✗ 走査した Go のファイルが %d 件しかない (根が壊れている)\n", res.Files)
		os.Exit(1)
	}
	if res.Calls < *minCalls {
		fmt.Fprintf(os.Stderr, "✗ git の起動が %d 件しか見つからない (判定が壊れている)\n", res.Calls)
		os.Exit(1)
	}
	if len(res.Violations) > 0 {
		os.Exit(1)
	}
	fmt.Printf("✓ git の起動 %d 件はすべて GitArgs を通す (%d ファイルを走査)\n", res.Calls, res.Files)
}
