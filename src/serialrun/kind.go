package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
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
	if opaqueEnv(argv) {
		return kindTest
	}
	switch filepath.Base(words[0]) {
	case "swift":
		if words[1] == "build" && !hasFlag(words[2:], "--scratch-path", "--build-path", "--cache-path") {
			return kindBuild
		}
	case "xcodebuild":
		// コンパイル以外の action の語・フラグがあればテストにする。値を取るフラグ (xcodeValueFlags) の次の語は action として見ない
		// (`-scheme test build` はビルド)。知らないフラグの値が偶然 test でもテストに倒れる (排他の向き)
		for _, a := range words[1:] {
			for _, pre := range xcodeNonBuildFlagPrefixes {
				if strings.HasPrefix(a, pre) {
					return kindTest
				}
			}
		}
		if slices.ContainsFunc(xcodeActionWords(words[1:]), func(a string) bool { return xcodeNonBuildActions[a] }) {
			return kindTest
		}
		// -xcconfig は中で置き場 (SYMROOT など) を変えうるので、置き場の指定と同じ扱いにする
		if !hasFlag(words[1:], "-derivedDataPath", "-archivePath", "-resultBundlePath", "-clonedSourcePackagesDirPath", "-packageCachePath", "-xcconfig") &&
			!slices.ContainsFunc(words[1:], func(a string) bool {
				k, _, ok := strings.Cut(a, "=")
				k, _, _ = strings.Cut(k, "[") // 条件付きの設定 (`SYMROOT[sdk=iphoneos*]=/x`) は条件の前が名前
				return ok && slices.Contains(xcodeOutputSettings, k)
			}) {
			return kindBuild
		}
	}
	return kindTest
}

// opaqueEnv は前置きの env が引数から読めない形か。env -S は値の中の文字列を分けて別のコマンドを起こし
// (`env -S 'sh -c "go test"' swift build` の swift build は引数になる)、env -C は cwd を変える (checkout を引数から決められない)
func opaqueEnv(argv []string) bool {
	words := unwrapPrefix(argv)
	return slices.ContainsFunc(argv[:len(argv)-len(words)], func(a string) bool {
		return strings.HasPrefix(a, "-S") || strings.HasPrefix(a, "-C") || strings.HasPrefix(a, "--split-string") || strings.HasPrefix(a, "--chdir")
	})
}

// xcodeValueFlags は次の語を値に取る xcodebuild のフラグ (その値は action ではない)
var xcodeValueFlags = map[string]bool{
	"-scheme": true, "-target": true, "-project": true, "-workspace": true, "-configuration": true, "-destination": true,
	"-sdk": true, "-arch": true, "-xcconfig": true, "-derivedDataPath": true, "-resultBundlePath": true, "-archivePath": true,
	"-exportPath": true, "-exportOptionsPlist": true, "-testPlan": true, "-toolchain": true, "-jobs": true,
	"-destination-timeout": true, "-clonedSourcePackagesDirPath": true, "-packageCachePath": true, "-xctestrun": true,
	"-testProductsPath": true, "-resultStreamPath": true, "-scmProvider": true, "-localizationPath": true, "-exportLanguage": true,
}

// xcodeActionWords は xcodebuild の引数のうち、フラグでもフラグの値でもない語 (action と build setting の代入)
func xcodeActionWords(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case xcodeValueFlags[a]:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			out = append(out, a)
		}
	}
	return out
}

// xcodeNonBuildActions はコンパイルだけではない xcodebuild の action (ビルドにするのは build・build-for-testing・action 無しだけ。
// archive・clean・export などは書く物が違うので排他にする)
var xcodeNonBuildActions = map[string]bool{
	"test": true, "test-without-building": true, "analyze": true, "archive": true,
	"install": true, "installsrc": true, "clean": true, "docbuild": true,
}

// xcodeNonBuildFlagPrefixes はコンパイルではない動作に切り替える xcodebuild のフラグ (-xctestrun はテストだけの入力)
var xcodeNonBuildFlagPrefixes = []string{"-xctestrun", "-export", "-import", "-resolvePackageDependencies", "-create-xcframework", "-list", "-show", "-version",
	"-download", "-runFirstLaunch", "-checkFirstLaunchStatus", "-license", "-find"}

// xcodeOutputSettings は成果物の置き場を変える build setting (`SYMROOT=/shared` の形で渡す)。hasFlag の置き場のフラグと同じ扱い
var xcodeOutputSettings = []string{"SYMROOT", "OBJROOT", "DSTROOT", "CONFIGURATION_BUILD_DIR", "CONFIGURATION_TEMP_DIR", "BUILD_DIR", "BUILD_ROOT",
	"BUILT_PRODUCTS_DIR", "TARGET_BUILD_DIR", "SHARED_PRECOMPS_DIR", "PROJECT_TEMP_DIR"}

// hasFlag は words に flags のどれか (`--x v` か `--x=v`) があるか。
// 🚨 成果物の置き場を指すフラグがあれば、ビルドでもテストとして並べる: worktree をまたいで同じ置き場を指すと、checkout が別でも同じ物を書く
// (置き場ごとの lock は持たない。指定の無いビルドは checkout の中か checkout ごとの置き場に書く)
func hasFlag(words []string, flags ...string) bool {
	for _, a := range words {
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
		}
	}
	return false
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

// checkoutOf はコマンドがビルドする checkout の実体 (worktree の toplevel の dirKey)。git の外は対象の dir の dirKey。
// 対象の dir は cwd ではなく引数から取る (`swift build --package-path X`・`xcodebuild -project X/App.xcodeproj` は cwd と別の checkout を
// ビルドする。cwd で決めると、同じ checkout の 2 本を別の checkout と読んで並べる)。
// ok=false は決められなかったとき (git が時間切れ・rc 128 以外で失敗した・dir が無い)。cwd に落とすと別の checkout と読みうるので、呼び出し側は排他に倒す。
// 🚨 同じ checkout のビルドは並行させない: 同じ checkout で xcodebuild と swift build が重なると、package graph の解決が競合して止まる
// (_claude/rules/no-concurrent-spm-build-during-xcodebuild.md)。別の worktree は .build と DerivedData が別なので並行できる
func checkoutOf(cwd string, argv []string) (string, bool) {
	dir := targetDir(cwd, argv)
	p := dir
	out, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	var ee *exec.ExitError
	switch {
	case err == nil:
		s := strings.TrimSpace(string(out))
		if s == "" {
			return "", false
		}
		p = s
	case errors.As(err, &ee) && ee.ExitCode() == 128 && !insideGitDir(dir):
		// git の外 (か dir が無い。無ければ dirKey が ok=false を返す)。dir そのものを checkout にする。
		// 🚨 rc 128 だけで外と読まない: repo の中でも safe.directory で拒まれると 128 になり、同じ repo の 2 つのサブディレクトリを別の checkout と読む
	default:
		return "", false
	}
	return dirKey(p)
}

// insideGitDir は dir かその上のどれかに .git (dir か worktree のファイル) があるか。git の rc 128 が「repo の外」か「repo の中で拒まれた」かを
// git の文言 (翻訳される) に頼らずに分ける
func insideGitDir(dir string) bool {
	for d := dir; ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(d)
		if up == d {
			return false
		}
		d = up
	}
}

// dirKey は dir の実体 (dev, ino) を "dev:ino" で返す。パスの文字列は比べない: 大小文字を区別しない APFS では
// 同じ dir を `PWD=/x/Package` と `PWD=/x/package` の 2 つの綴りで指せ、EvalSymlinks は綴りを直さない
func dirKey(p string) (string, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return "", false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), true
}

// targetDir はコマンドがビルドする対象の dir。`swift build` の `--package-path`、`xcodebuild` の `-project` / `-workspace` (の親の dir)。
// 無ければ cwd。相対パスは cwd から解く
func targetDir(cwd string, argv []string) string {
	words := unwrapPrefix(argv)
	if len(words) == 0 {
		return cwd
	}
	var flags []string
	parent := false
	switch filepath.Base(words[0]) {
	case "swift":
		flags = []string{"--package-path"}
	case "xcodebuild":
		flags, parent = []string{"-project", "-workspace"}, true
	default:
		return cwd
	}
	for i, a := range words[1:] {
		for _, fl := range flags {
			v, hit := "", false
			if a == fl && i+2 < len(words) {
				v, hit = words[i+2], true
			} else if strings.HasPrefix(a, fl+"=") {
				v, hit = strings.TrimPrefix(a, fl+"="), true
			}
			if !hit || v == "" {
				continue
			}
			if !filepath.IsAbs(v) {
				v = filepath.Join(cwd, v)
			}
			if parent {
				v = filepath.Dir(v)
			}
			return filepath.Clean(v)
		}
	}
	return cwd
}

// knownTest は、テストを走らせると分かっているコマンドか (`swift test`・テストの action の xcodebuild・`go test`)
func knownTest(argv []string) bool {
	words := unwrapPrefix(argv)
	if len(words) < 2 {
		return false
	}
	switch filepath.Base(words[0]) {
	case "swift":
		return words[1] == "test"
	case "go":
		rest := words[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-C") { // go -C dir test / go -C=dir test
			if rest[0] == "-C" && len(rest) > 1 {
				rest = rest[1:]
			}
			rest = rest[1:]
		}
		return len(rest) > 0 && rest[0] == "test"
	case "xcodebuild":
		acts := xcodeActionWords(words[1:])
		return hasFlag(words[1:], "-xctestrun") || slices.Contains(acts, "test") || slices.Contains(acts, "test-without-building")
	}
	return false
}

// settleRun は opt.checkout を決める。次のときはビルドでもテストとして並べる (排他。黙らずに stderr に出す):
// checkout を決められない・`--kind build` を付けた既知のテストと env -S / -C の後ろ (テストの排他は呼び出し側の指定で外させない)
func settleRun(opt options, cwd string, stderr io.Writer) options {
	if opt.kind == kindBuild && (knownTest(opt.argv) || opaqueEnv(opt.argv)) {
		fmt.Fprintf(stderr, "serial-run: 🚨 テストを走らせるコマンドか、env -S / -C で中身を読めないので、--kind build を付けてもテストとして 1 本ずつ並べる\n")
		opt.kind = kindTest
	}
	c, ok := checkoutOf(cwd, opt.argv)
	if !ok && opt.kind == kindBuild {
		fmt.Fprintf(stderr, "serial-run: 🚨 ビルドする checkout を決められない (git が時間切れか失敗した) ので、テストとして 1 本ずつ並べる: %s\n", targetDir(cwd, opt.argv))
		opt.kind = kindTest
	}
	opt.checkout = c
	return opt
}

// nestedRefusal は、祖先の札 anc の中で素通しにできない入れ子なら、その理由を返す (空なら素通しにしてよい)。
// 祖先がテスト (と種類の無い札) なら run.lock を排他で持つので、中は何でも素通しにできる。祖先がビルドなら共有の lock の中なので、
// 素通しにできるのは同じ checkout のビルドだけ (祖先が持つ checkout の lock の中で走る)。
// 🚨 それ以外は断る: 素通しにすると並んで走る別のビルドと重なり (テストの間はビルドも待つ、に反する)、列に並ぶと祖先の札を待って親子で止まる
func nestedRefusal(anc ticketInfo, opt options) string {
	if runKind(anc.Kind) != kindBuild {
		return ""
	}
	if opt.kind == kindBuild && opt.checkout != "" && opt.checkout == anc.Checkout {
		return ""
	}
	what := "テスト"
	if opt.kind == kindBuild {
		what = "別の checkout のビルド"
	}
	return fmt.Sprintf("ビルドとして並んだ 1 本 (%s) の中から%sを打った。ビルドは他のビルドと並んで走るので、素通しにすると重なり、"+
		"列に並ぶと外側を待って止まる。外側を --kind test で並べ直す", anc.Cmd, what)
}

// blockers は、info の札が走り出すのを止めている前の札を返す (空なら自分の番)。buildCap は同時に走るビルドの上限 (0 以下は上限なし)。
// 前の札は FIFO で自分より先に走るので、待っている前の札も数える (後から来たビルドがテストを追い越さない)。
//   - テスト (と種類の無い札): 前の札が全部止める (今までの直列と同じ)
//   - ビルド: テストの札・種類の無い札 (古いバージョン)・同じ checkout の札・開けない札・読めない札が止める。前のビルドが buildCap 本以上なら、それらも止める
//
// 🚨 走っている札にとって、この結果は空のまま変わらない (前の札は減る一方)。入れ子の照合 (heldByAncestor) はこれに頼る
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
		if !ok && stateOf(q.ticketPath(p.seq)) == stateGone {
			continue // 一覧を取った後に終わった札 (読めないのは消えたから。止める札に数えると、走っている札の結果が空でなくなる)
		}
		if !ok || runKind(pi.Kind) != kindBuild || pi.Checkout == "" || pi.Checkout == info.Checkout {
			block = append(block, p)
			continue
		}
		builds = append(builds, p)
	}
	if buildCap > 0 && len(builds) >= buildCap {
		block = append(block, builds...)
		slices.SortFunc(block, func(a, b pred) int { return cmp.Compare(a.seq, b.seq) }) // 小さい順 (先頭の持ち主の説明は block[0] を読む)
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
