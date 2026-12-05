package main

import (
	"regexp"
	"strings"
)

// 道具の呼び出しの区分。Bash はコマンドと description の字面で分ける (上から順に最初に当たったもの)。
// 字面の判定なので、別の目的のコマンドがたまたま語を含むと誤る。区分の合計は時間の割り当ての合計と一致するので、
// 誤りは区分の間の移動で、時間が消えたり二重に数えられたりはしない
const (
	catWait   = "Bash: 背景の結果を前景で待つ"
	catPush   = "Bash: push"
	catTest   = "Bash: テスト・lint・ビルド"
	catMutate = "Bash: 壊す確認"
	catCodex  = "Bash: codex"
	catBash   = "Bash: その他"
	catHuman  = "人の番"
)

var (
	waitCmd   = regexp.MustCompile(`\buntil\b|\bwhile\b.*\bsleep\b|\bsleep [0-9]`)
	pushCmd   = regexp.MustCompile(`\bgit\b[^|;&]*\bpush\b|\bbin/land\b|bump-submodule\s+--push`)
	testCmd   = regexp.MustCompile(`\bmake\b|xcodebuild|\bswift (test|build)\b|\bgo test\b|\bserial-run\b|\blint\b|\bbin/test(-shared)?\b`)
	mutateCmd = regexp.MustCompile(`\bmutate`)
	codexCmd  = regexp.MustCompile(`\bcodex\b`)
)

func classify(c *call) string {
	switch c.name {
	case "Bash":
		return classifyBash(c.cmd, c.desc, c.bg)
	case "AskUserQuestion":
		return catHuman
	default:
		return c.name
	}
}

// classifyBash の background は run_in_background で起こしたか。背景の Bash の中の待ち (再試行の sleep・成果物の until) は
// 前景を止めないので、「前景で待つ」に数えない
func classifyBash(cmd, desc string, background bool) string {
	switch {
	case !background && (waitCmd.MatchString(cmd) || strings.Contains(desc, "待つ") || strings.Contains(desc, "待って")):
		return catWait
	case pushCmd.MatchString(cmd):
		return catPush
	case testCmd.MatchString(cmd):
		return catTest
	case mutateCmd.MatchString(cmd) || strings.Contains(desc, "壊"):
		return catMutate
	case codexCmd.MatchString(cmd):
		return catCodex
	default:
		return catBash
	}
}
