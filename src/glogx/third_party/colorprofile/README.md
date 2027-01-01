# colorprofile v0.4.3 の写し (コマンドを起こさないもの)

元: [github.com/charmbracelet/colorprofile](https://github.com/charmbracelet/colorprofile) の v0.4.3 (MIT。`LICENSE`)。
`src/glogx/go.mod` の `replace` で使う。写したのは、テストを除いた Go のソースと `go.mod` だけ。

## 直した所

1. `env.go` の `tmux` が `tmux info` を起こさず、tmux の中なら `ANSI256` を返す。
   なぜ: lipgloss の package 変数 `Writer` (`colorprofile.NewWriter(os.Stdout, os.Environ())`) が、`main` より前にこの関数を呼ぶ。
   tmux の中で開くたびに、最初の画面までの時間に `tmux info` の返事待ちが足され (約 9ms。issue 1253 に計測)、その待ちには上限も無い。
   lipgloss を使うのは LAN の板 (`mac-lan-manager/lanmgr`) だけで、`Writer` は誰も使わない。
   画面の色は変わらない: 24bit で書いてよいかは `RunBrowse` が開いたクライアントに聞いて決め (`tuikit/termcolor`)、bubbletea へ渡す。
   bubbletea がこの写しに聞くのは、それを渡さないときだけ

`startup_test.go` の `TestColorDetectionStartsNoCommandInsideTmux` が、`replace` が外れたときと、写し直して 1 が消えたときに落ちる。

## 新しいバージョンを取り込むとき

1. 上流の `tmux` がコマンドを起こさなくなっているか、lipgloss が `Writer` を package の初期化で作らなくなっていれば、この写しと `replace` を消す
2. テストを除いた Go のソース・`go.mod`・`LICENSE` を写し直し、「直した所」を当て直して、`go mod tidy` を打つ
