package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// selfSerializedFile は、repo が「この make の target は丸ごと列に入れない」と宣言するファイル。宣言してよいのは、重い部分を自分で列に並べる target
// (中の xcodebuild が PATH の shim で並ぶ等) と、並べる必要のない軽い target (数秒の lint)。git の toplevel に置く。1 行 1 件 `<toplevel からの dir> <target>`
// 丸ごと並べると、中のネットワーク待ち・軽い gate まで repo の列で 1 本ずつになり、並行する session が待つ
const selfSerializedFile = ".serial-run-self-serialized"

// selfDecl は宣言の 1 件。dir は toplevel からの相対 (filepath.Clean 済み。root は ".")
type selfDecl struct {
	dir, target string
}

// parseSelfSerialized は宣言のファイルの中身を読む。書式の誤りの行は bad に「N 行目: 理由: 行」で返し、宣言に入れない
// (その行の target は列に並ぶ。外す方に読み違えると、重い run が列の外で重なる)
func parseSelfSerialized(src string) (decls []selfDecl, bad []string) {
	for n, line := range strings.Split(src, "\n") {
		raw := line
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		why := ""
		switch {
		case len(fields) != 2:
			why = "`<dir> <target>` の 2 語でない"
		case filepath.IsAbs(fields[0]):
			why = "dir が絶対パス"
		case filepath.Clean(fields[0]) == ".." || strings.HasPrefix(filepath.Clean(fields[0]), "../"):
			why = "dir が toplevel の外"
		case strings.HasPrefix(fields[1], "-") || strings.Contains(fields[1], "="):
			why = "target がオプションか代入の形"
		}
		if why != "" {
			bad = append(bad, fmt.Sprintf("%d 行目: %s: %s", n+1, why, printable(strings.TrimSpace(raw))))
			continue
		}
		decls = append(decls, selfDecl{dir: filepath.Clean(fields[0]), target: fields[1]})
	}
	return decls, bad
}

// selfSerialized は、cwd で走らせる argv が宣言で列から外れる make か。外れるなら宣言の dir を返す。
// 条件: argv[0] の basename が make / gmake、-C / -f で別の dir・Makefile を指さない、target が 1 個以上あって全部が、
// cwd と同じ dir ((dev, ino) で比べる) の宣言にある。宣言のファイルの書式の誤りは warn に書く (nil なら捨てる)
func selfSerialized(cwd string, argv []string, warn io.Writer) (string, bool) {
	if len(argv) == 0 || cwd == "" {
		return "", false
	}
	if b := filepath.Base(argv[0]); b != "make" && b != "gmake" {
		return "", false
	}
	// MAKEFILES・MAKEFLAGS は argv の外から Makefile を足し・変える (宣言した target に重い prerequisite を足せる)。どちらかがあれば列に並ぶ
	if os.Getenv("MAKEFILES") != "" || os.Getenv("MAKEFLAGS") != "" {
		return "", false
	}
	ma := readMakeArgs(argv[1:])
	if ma.elsewhere || ma.noRun || len(ma.targets) == 0 {
		return "", false
	}
	out, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	top := strings.TrimSpace(string(out))
	b, err := os.ReadFile(filepath.Join(top, selfSerializedFile))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && warn != nil {
			fmt.Fprintf(warn, "serial-run: %s を読めないので、宣言を使わずに列に並ぶ: %v\n", selfSerializedFile, err)
		}
		return "", false
	}
	decls, bad := parseSelfSerialized(string(b))
	if warn != nil {
		for _, l := range bad {
			fmt.Fprintf(warn, "serial-run: %s の %s (この行の宣言は使わない)\n", selfSerializedFile, l)
		}
	}
	dir := ""
	declared := map[string]bool{}
	for _, d := range decls {
		if sameFile(filepath.Join(top, d.dir), cwd) {
			if dir == "" {
				dir = d.dir
			}
			declared[d.target] = true
		}
	}
	for _, t := range ma.targets {
		if !declared[t] {
			return "", false
		}
	}
	return dir, true
}

// runSelfSerialized は宣言で列から外れる run を、札を出さずに起こす (exec)。history には結末 self で 1 行残す
func runSelfSerialized(q queue, dir, cwd string, argv []string, stderr io.Writer) int {
	ma := readMakeArgs(argv[1:])
	fmt.Fprintf(stderr, "serial-run: %s の make %s は repo が列に入れないと宣言しているので、順番待ちに入れない (%s)\n",
		dir, strings.Join(ma.targets, " "), selfSerializedFile)
	q.appendHistory(historyEntry{enq: time.Now(), ran: -1, rc: -1, outcome: "self", cwd: cwd, cmd: displayCmd(argv), session: os.Getenv(sessionEnv)})
	return execDirect(argv, stderr)
}

// selfSerializedInHook は、hook が差し込む run が宣言で列から外れると読み切れるか (読み切れたら「順番待ちに入る」の知らせを出さない)。
// dir は hook の入力の cwd か、コマンドの先頭の `cd <dir> &&` で決める。差し込みが 2 か所以上・cd が他にもある・サブシェルがある・
// dir に展開 ($ ~ 置換) を含む形は読み切れないとして false (知らせは出したまま)
func selfSerializedInHook(cmd, cwd string) bool {
	if cwd == "" {
		return false
	}
	s := scanner{src: cmd}
	inserts, ok := s.scan()
	if !ok || len(inserts) != 1 || len(s.heavyWords) != 1 {
		return false
	}
	dir := cwd
	switch {
	case s.cdsBeforeHeavy == 0:
	case s.cdsBeforeHeavy == 1 && s.firstAndAnd && len(s.firstWords) == 2 && s.firstWords[0] == "cd" &&
		plainDir(s.firstWords[1]) && !strings.ContainsAny(cmd, "()"):
		dir = s.firstWords[1]
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
	default:
		return false
	}
	_, ok = selfSerialized(dir, s.heavyWords[0], nil)
	return ok
}

// plainDir は cd の引数が展開なしでそのまま dir の名前か (`-`・`~`・`$X`・置換 (scanner が \x00 にしたもの) は違う)
func plainDir(d string) bool {
	return d != "" && !strings.HasPrefix(d, "-") && !strings.HasPrefix(d, "~") && !strings.ContainsAny(d, "$\x00*?[")
}
