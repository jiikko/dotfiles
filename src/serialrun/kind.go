package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 列の 1 本の種類。ビルド (コンパイルだけ) は読み手で、別の checkout のビルドどうしは並行して走る。
// テストの実行は書き手で、1 本ずつ走り、走っている間はビルドも待つ (ユーザー決定 2026-12-05。負荷でテストが不安定になるため)。
// 🚨 判定できないものはテストに倒す (排他は今までの挙動。並行に倒すと、テストが他の 1 本と重なる)
type runKind string

const (
	kindBuild runKind = "build"
	kindTest  runKind = "test"

	// maxBuildsEnv は同時に走るビルドの上限 (0 は上限なし)。swift build・xcodebuild は 1 本でもコアを使い切るので、
	// 本数を増やしても速くならず、メモリだけ増える
	maxBuildsEnv     = "SERIAL_RUN_MAX_BUILDS"
	defaultMaxBuilds = 2
)

// classifyKind はコマンドをビルドかテストの実行に分ける。ビルドは swift build と、テストの action を含まない xcodebuild だけ。
// swift test・xcodebuild test はビルドと実行を 1 本で行うのでテスト (ビルドの段だけを共有に分けるには、ビルドの引数と実行の引数を
// 写し分ける必要があり、写し損ねると --skip-build が古い成果物を走らせる)
func classifyKind(argv []string) runKind {
	words := unwrapPrefix(argv)
	if len(words) < 2 {
		return kindTest
	}
	switch filepath.Base(words[0]) {
	case "swift":
		if words[1] == "build" {
			return kindBuild
		}
	case "xcodebuild":
		// action は値を取るフラグの後ろの語と区別できないので、テストの action の語か -xctestrun (テストだけの入力) がどこかにあればテストにする。
		// 値が偶然 test (`-scheme test`) でもテストに倒れるだけ (排他の向き)
		for _, a := range words[1:] {
			if a == "test" || a == "test-without-building" || a == "-xctestrun" {
				return kindTest
			}
		}
		return kindBuild
	}
	return kindTest
}

func parseKind(s string) (runKind, error) {
	switch k := runKind(s); k {
	case kindBuild, kindTest:
		return k, nil
	}
	return "", fmt.Errorf("--kind は build か test: %q", s)
}

// maxBuilds は同時に走るビルドの上限 (0 は上限なし)。値が誤っていれば既定の値にする (列に並べないより害が小さい)
func maxBuilds() int {
	v := os.Getenv(maxBuildsEnv)
	if v == "" {
		return defaultMaxBuilds
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return defaultMaxBuilds
	}
	return n
}

// checkoutOf は cwd の checkout (worktree の toplevel の実パス)。git の外は cwd の実パス。
// 🚨 同じ checkout のビルドは並行させない: 同じ checkout で xcodebuild と swift build が重なると、package graph の解決が競合して止まる
// (_claude/rules/no-concurrent-spm-build-during-xcodebuild.md)。別の worktree は .build と DerivedData が別なので並行できる
func checkoutOf(dir string) string {
	p := dir
	if out, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			p = s
		}
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return p
}

// blockers は、info の札が走り出すのを止めている前の札を返す (空なら自分の番)。buildCap は同時に走るビルドの上限 (0 以下は上限なし)。
// 前の札は FIFO で自分より先に走るので、待っている前の札も数える (後から来たビルドがテストを追い越さない)。
//   - テスト (と種類の無い札): 前の札が全部止める (今までの直列と同じ)
//   - ビルド: テストの札・種類の無い札 (古いバージョン)・同じ checkout の札・開けない札・読めない札が止める。前のビルドが buildCap 本以上なら、それらも止める
//
// 🚨 走っている札にとって、この結果は空のまま変わらない (前の札は減る一方)。入れ子の照合 (heldByAncestor) はこれに頼る。
// ただし buildCap はプロセスごとの環境で決まるので、入れ子の照合には buildCap を渡さない
func (q queue) blockers(info ticketInfo, preds []pred, buildCap int) []pred {
	if runKind(info.Kind) != kindBuild {
		return preds
	}
	var block, builds []pred
	for _, p := range preds {
		if p.state == stateUnknown {
			block = append(block, p)
			continue
		}
		pi, ok := q.readInfo(p.seq)
		if !ok || runKind(pi.Kind) != kindBuild || pi.Checkout == "" || pi.Checkout == info.Checkout {
			block = append(block, p)
			continue
		}
		builds = append(builds, p)
	}
	if buildCap > 0 && len(builds) >= buildCap {
		block = append(block, builds...)
	}
	return block
}

// kindLabel は status の種類の列 (全角 3 字にそろえる)。種類の無い札 (古いバージョン) はテストとして扱うのでテストと出す
func kindLabel(k string) string {
	if runKind(k) == kindBuild {
		return "ビルド"
	}
	return "テスト"
}
