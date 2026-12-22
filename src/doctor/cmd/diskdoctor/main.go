package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"doctor/disk"
	"doctor/exitcode"
	"doctor/runner"
)

func main() { os.Exit(run()) }

// run は main の本体。一覧 (dry-run) だけで、削除のフラグは無い
// (④ で足すときも既定は dry-run のまま)。
//
// 🚨 os.Exit を main に閉じ込めるのは、**os.Exit が defer を走らせない**ため
// (gocritic exitAfterDefer)。ここで直に os.Exit すると signal.NotifyContext の
// 解除 (defer stop()) が実行されない。
func run() int {
	jsonOut := flag.Bool("json", false, "JSON で出力する")
	progress := flag.Bool("progress", false, "完了したエントリを stderr に順次出す")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: diskdoctor [-json] [-progress]\n\n既知の掃除候補 (allowlist) を占有量の降順で、リスクと復元方法つきで一覧する。\n削除は行わない (dry-run のみ)。\n\n終了コード (svcdoctor と共通の語彙):\n  0  診断できた + 候補なし\n  1  診断できた + 候補あり\n  2  引数が不正、または走査できなかったエントリがある (2 が 1 より優先)\n     (「検査できなかった」を緑にしないため。部分的な結果は表示したうえで 2 を返す)\n  3  実行環境・出力の失敗 (-json のエンコード)\n\n-json でも同じ終了コードを返す。\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "diskdoctor: サブコマンドはありません (%q)\n", flag.Arg(0))
		return exitcode.Undiagnosed
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opt := disk.Options{Env: disk.RealEnv(), Run: runner.Exec}
	if *progress {
		opt.OnResult = func(r disk.Result) {
			fmt.Fprintf(os.Stderr, "  %-28s %-8s %9s  %s\n", r.Entry.ID, r.Status, disk.HumanSize(r.Size), r.Elapsed.Round(time.Millisecond))
		}
	}
	rep := disk.Scan(ctx, opt)
	return emit(rep, opt.Env, *jsonOut, time.Now(), os.Stdout, os.Stderr)
}

// emit は出力して終了コードを返す。**出力の分岐の外**で終了コードを決めるのが要点
// (cmd/svcdoctor/main.go の同名関数と同じ理由)。
func emit(rep disk.Report, env disk.Env, jsonOut bool, now time.Time, stdout, stderr io.Writer) int {
	// 🚨 終了コードは**人が見た内容**から決める。
	// 無害化は「名前に制御文字を含む対象」を一覧から落とすので、無害化前の Report で数えると
	// 隠したものがあるのに rc=1 (候補あり) になり、「検査できなかったを緑にしない」が崩れる
	// (落としたことは Failures に残るので、その Failures を diskExitCode が見る形にする)。
	// 🚨 -json は**生の Report** を出す: encoder が制御文字を \u001b へ escape するので安全で、
	// 機械の読み手からは何も欠けない。終了コードだけは落とした側 (安全側) に合わせ、その理由は stderr に出す
	// (JSON の failures には現れないので、出さないと rc=2 の理由を読み手が知る手段が無い)。
	disp := disk.SanitizeForDisplay(rep)
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			_, _ = fmt.Fprintln(stderr, "diskdoctor:", err)
			return exitcode.EnvFailure
		}
		for i, r := range disp.Results {
			for _, f := range r.Failures[len(rep.Results[i].Failures):] {
				_, _ = fmt.Fprintf(stderr, "diskdoctor: %s: %s\n", r.Entry.ID, f)
			}
		}
	} else {
		_, _ = fmt.Fprint(stdout, disk.Format(disp, env, now)) // Format 側の関門は冪等 (二度通しても同じ)
	}
	return diskExitCode(disp)
}
