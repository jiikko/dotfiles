package tmpclean

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"proctree"
	"safefs"
)

const cmdTimeout = 60 * time.Second

// liveKey は生きている claude の project 名 (scratchpad の根の直下の dir 名)。prefix は 200 字を超えて切り詰められた名前で、
// 本体は先頭 200 字 + -<hash> を使う (hash は再現しないので、先頭 200 字の前方一致で守る)。
type liveKey struct {
	key    string
	prefix bool
	pid    int
}

func (k liveKey) matches(project string) bool {
	if k.prefix {
		return strings.HasPrefix(project, k.key)
	}
	return project == k.key
}

type liveInfo struct {
	projects []liveKey
	ids      map[string]bool
}

func (l liveInfo) projectLive(project string) bool {
	for _, k := range l.projects {
		if k.matches(project) {
			return true
		}
	}
	return false
}

// projectKey は cwd から Claude Code 本体と同じ規則で project 名を導く: 英数字以外を - にし、200 字を超えたら切り詰める。
// ok=false は判定不能: lsof はロケールによって ASCII 以外や制御文字を \xNN・\t の形で返す (\ を含む)。ASCII 以外は本体
// (UTF-16 の単位で置き換える) とバイト単位の置き換えで結果がずれうる。どちらも導いた名前が本物と食い違うので、守れない。
func projectKey(cwd string) (key string, prefix, ok bool) {
	if cwd == "" || strings.ContainsFunc(cwd, lsofEscapes) {
		return "", false, false
	}
	b := []byte(cwd)
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			b[i] = '-'
		}
	}
	if len(b) > 200 {
		return string(b[:200]), true, true
	}
	return string(b), false, true
}

var (
	versionComm = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	// 拾いすぎは守りすぎになるだけなので広めに取る: 版の実体の置き場・npm の package 名・パスの最後の要素が claude
	claudeCommand = regexp.MustCompile(`claude-code|/claude/versions/|/claude( |$)`)
	argvSessionID = regexp.MustCompile(`(?:--resume|--session-id|-r)[= ]([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	envSessionID  = regexp.MustCompile(`CLAUDE_CODE_SESSION_ID=([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	envPWD        = regexp.MustCompile(` PWD=([^ ]+)`)
	// 実行ファイルのパス (空白を含まない) + --chrome-native-host だけ。引数が他にあれば普通のセッション
	chromeNativeHost = regexp.MustCompile(`^[^ ]*/claude --chrome-native-host$`)
)

type proc struct {
	ppid    int
	command string
}

// runOK は外部コマンドを上限つきで呼び、起動の失敗・期限切れ・想定外の rc を stopError にする。okRC は受け入れる rc。
func runOK(ctx context.Context, d deps, okRC []int, name string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	out, errOut, rc, err := d.run(ctx, name, args...)
	if name == "env" && len(args) > 1 { // env <変数> <コマンド> … の断りには、コマンドの名前を出す
		name = args[1]
	}
	if err != nil {
		return "", rc, stopf("%s を実行できない: %v", name, err)
	}
	for _, ok := range okRC {
		if rc == ok {
			return out, rc, nil
		}
	}
	return "", rc, stopf("%s が rc=%d で失敗した: %s", name, rc, strings.TrimSpace(errOut))
}

// pidRest は "  123 rest..." の行を pid と残りに分ける。
func pidRest(line string) (int, string, bool) {
	line = strings.TrimLeft(line, " ")
	i := strings.IndexByte(line, ' ')
	if i < 0 {
		pid, err := strconv.Atoi(line)
		return pid, "", err == nil
	}
	pid, err := strconv.Atoi(line[:i])
	return pid, strings.TrimLeft(line[i+1:], " "), err == nil
}

// collectLive は生きている claude の project と、生きているセッションの ID を集める。
// 判定不能 (cwd が読めない・導けない・project が無い・起動時の PWD とずれる・自分の確認が合わない) は stopError。
func collectLive(ctx context.Context, d deps, r roots) (liveInfo, error) {
	info := liveInfo{ids: map[string]bool{}}
	if d.selfSID == "" {
		return info, stopf("CLAUDE_CODE_SESSION_ID が空 (自分のセッションを確かめられない)")
	}
	info.ids[d.selfSID] = true

	out, _, err := runOK(ctx, d, []int{0}, "ps", "-Ao", "pid=,ppid=,command=")
	if err != nil {
		return info, err
	}
	procs := map[int]proc{}
	claude := map[int]bool{}
	for _, line := range strings.Split(out, "\n") {
		pid, rest, ok := pidRest(line)
		if !ok || rest == "" {
			continue
		}
		ppid, command, _ := pidRest(rest)
		procs[pid] = proc{ppid: ppid, command: command}
		if claudeCommand.MatchString(command) {
			claude[pid] = true
		}
		if m := argvSessionID.FindStringSubmatch(command); m != nil {
			info.ids[m[1]] = true
		}
	}
	if len(procs) == 0 {
		return info, stopf("ps の出力からプロセスを 1 つも読めない")
	}
	// -a が無いと、pgrep は自分と祖先を外す。-x は argv[0] の名前で照合する。rc=1 は「該当なし」
	out, _, err = runOK(ctx, d, []int{0, 1}, "pgrep", "-a", "-x", "claude")
	if err != nil {
		return info, err
	}
	for _, f := range strings.Fields(out) {
		if pid, err := strconv.Atoi(f); err == nil {
			claude[pid] = true
		}
	}
	// 名前 (ucomm) がバージョン番号のものは claude の実体で、argv[0] を変えて起動した claude もここで拾う。
	// 🚨 claude の子孫は数えない。claude は内蔵の検索 (Bash の find・grep) も、自分の実体を argv[0] を変えて動かす。数えると、
	// その cwd に当たる project が無いだけで session の種類が止まる
	names, err := psNames(ctx, d, "ucomm")
	if err != nil {
		return info, err
	}
	isClaude := func(pid int) bool { return claude[pid] || versionComm.MatchString(names[pid]) }
	for pid := range names {
		if p, known := procs[pid]; known && isClaude(pid) && nearestProc(procs, p.ppid, isClaude) == 0 {
			claude[pid] = true
		}
	}
	// 環境変数: 子孫のシェルが持つ CLAUDE_CODE_SESSION_ID (claude 本体は持たない) と、CLI から起動した claude の起動時の PWD
	out, _, err = runOK(ctx, d, []int{0}, "ps", "eww", "-Ao", "pid=,command=")
	if err != nil {
		return info, err
	}
	pwd := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		pid, rest, ok := pidRest(line)
		if !ok {
			continue
		}
		for _, m := range envSessionID.FindAllStringSubmatch(rest, -1) {
			info.ids[m[1]] = true
		}
		if claude[pid] {
			if m := envPWD.FindStringSubmatch(rest); m != nil {
				pwd[pid] = m[1]
			}
		}
	}

	pids := make([]int, 0, len(claude))
	for pid := range claude {
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	for _, pid := range pids {
		p, known := procs[pid]
		if known && chromeNativeHost.MatchString(p.command) {
			// ブラウザ連携の常駐 (<実行ファイル> --chrome-native-host だけの形)。scratchpad を持たない。🚨 語が含まれるか・末尾にあるかでは
			// 判定しない: ps の command は引用符を落とすので、`claude "直して --chrome-native-host"` で起動したセッションまで守りから外れる
			continue
		}
		cwd, err := processCwd(ctx, d, pid)
		if err != nil {
			return info, err
		}
		if cwd == "" {
			continue // 調べている間に終わった
		}
		key, prefix, ok := projectKey(cwd)
		if !ok {
			return info, stopf("claude (%d) の cwd から project 名を確実に導けない: %q", pid, cwd)
		}
		if !projectExists(r.session, key, prefix) {
			return info, stopf("claude (%d) の cwd (%s) に当たる project が scratchpad に無い (起動後に cwd を移した claude を守れない恐れ)", pid, cwd)
		}
		if p0, ok := pwd[pid]; ok && filepath.Clean(p0) != filepath.Clean(cwd) {
			return info, stopf("claude (%d) の cwd (%s) が起動時の PWD (%s) と違う (起動後に cwd を移した claude を守れない恐れ)", pid, cwd, p0)
		}
		info.projects = append(info.projects, liveKey{key: key, prefix: prefix, pid: pid})
	}
	if err := checkSelf(d, r, procs, claude, info); err != nil {
		return info, err
	}
	return info, nil
}

// processCwd は pid の cwd。プロセスが既に無ければ "" (止めない)。生きているのに読めなければ stopError。
func processCwd(ctx context.Context, d deps, pid int) (string, error) {
	ps := strconv.Itoa(pid)
	out, rc, err := runOK(ctx, d, []int{0, 1}, "lsof", "-a", "-d", "cwd", "-p", ps, "-Fn")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "n") {
			return line[1:], nil
		}
	}
	if rc == 1 {
		alive, _, err := runOK(ctx, d, []int{0, 1}, "ps", "-p", ps, "-o", "pid=")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(alive) == "" {
			return "", nil
		}
	}
	return "", stopf("claude (%d) の cwd を読めない", pid)
}

func projectExists(sessionRoot, key string, prefix bool) bool {
	if !prefix {
		fi, err := os.Lstat(filepath.Join(sessionRoot, key))
		return err == nil && fi.IsDir()
	}
	ents, err := os.ReadDir(sessionRoot)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), key) {
			return true
		}
	}
	return false
}

// checkSelf は導出が壊れていないかを自分で確かめる: 祖先をたどって見つけた自分の claude の project 名が、
// 自分の scratchpad の project と一致するか。一致しなければ、他の claude の導出も信用しない。
func checkSelf(d deps, r roots, procs map[int]proc, claude map[int]bool, info liveInfo) error {
	matches, _ := filepath.Glob(filepath.Join(r.session, "*", d.selfSID))
	if len(matches) != 1 {
		// 止まる種類と見つかったパスを出す (同じ session id の dir が 2 つの project の下に在る形は、パスが無いと調べ直しになる)。
		// 2 個以上を許さない: 自分の project を 1 つに決められないと、生きている claude の project の導き方を確かめられない
		found := "見つかったパス: なし"
		if len(matches) > 0 {
			found = "見つかったパス: " + strings.Join(matches, ", ")
		}
		return stopf("session の種類は止める: 自分の scratchpad (%s) が根 (%s) の下に 1 つだけ見つからない (%d 個。%s)。session を -kinds から外せば他の種類は選べる",
			d.selfSID, r.session, len(matches), found)
	}
	own := filepath.Base(filepath.Dir(matches[0]))
	mine := nearestProc(procs, d.selfPID, func(pid int) bool { return claude[pid] })
	if mine == 0 {
		return stopf("祖先に claude が見つからない (claude の拾い方の失敗)")
	}
	for _, k := range info.projects {
		if k.pid == mine {
			if !k.matches(own) {
				return stopf("自分の claude (%d) の cwd から導いた名前 (%s) が自分の project (%s) と違う", mine, k.key, own)
			}
			return nil
		}
	}
	return stopf("自分の claude (%d) の project を導けていない", mine)
}

// nearestProc は pid から親をたどって、is に当たる最初の pid (pid 自身も見る)。無ければ 0。
func nearestProc(procs map[int]proc, pid int, is func(pid int) bool) int {
	for n := 0; pid > 1 && n < 64; n++ {
		if is(pid) {
			return pid
		}
		pid = procs[pid].ppid
	}
	return 0
}

// psNames は動いているプロセスの名前の列 (comm か ucomm) を pid ごとに読む。
func psNames(ctx context.Context, d deps, col string) (map[int]string, error) {
	out, _, err := runOK(ctx, d, []int{0}, "env", proctree.PSLocale, "ps", "-Ao", "pid=,"+col+"=")
	if err != nil {
		return nil, err
	}
	names := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		if col == "ucomm" { // 短い名前の右を空白で埋めて返る
			line = strings.TrimRight(line, " ")
		}
		if pid, name, ok := pidRest(line); ok && name != "" {
			names[pid] = name
		}
	}
	return names, nil
}

// collectNamedLikeProcs は dir の直下で、動いているプロセス (実行ファイルの basename か ucomm) と同じ名前のもの。
// 名前を文字列で比べずに dir の中で引くのは、同じ名前でも ps の返す綴りとディスクの綴りが違うことがあるため (濁点を分けるか・大小)。
func collectNamedLikeProcs(ctx context.Context, d deps, dir string) (map[safefs.ID]bool, error) {
	found, read := map[safefs.ID]bool{}, 0
	for _, col := range []string{"comm", "ucomm"} {
		names, err := psNames(ctx, d, col)
		if err != nil {
			return nil, err
		}
		read += len(names)
		for _, name := range names {
			if id, err := safefs.Identity(filepath.Join(dir, filepath.Base(name))); err == nil {
				found[id] = true
			}
		}
	}
	if read == 0 {
		return nil, stopf("ps からプロセスの名前を 1 つも読めない")
	}
	return found, nil
}

// openSet は lsof で開かれているパスの写し。字の書き方は C locale の lsof のもの (lsofForm)。
type openSet struct{ sorted []string }

// normalizeLsofPath は lsof が返す形 (/var/...・/private/var/...・/System/Volumes/Data/private/...) を /private 付きに揃える。
func normalizeLsofPath(p string) string {
	p = strings.TrimPrefix(p, "/System/Volumes/Data")
	for _, pre := range []string{"/var/", "/tmp/"} {
		if strings.HasPrefix(p, pre) {
			return "/private" + p
		}
	}
	return p
}

// lsofEscapes は lsof -F が path の中で書き換えて返す文字 (ASCII 以外は \xNN、制御文字は \t など、\ は \\)。
func lsofEscapes(r rune) bool { return r > 0x7e || r < 0x20 || r == '\\' }

// lsofInC は lsof を C locale で起こす。path の字の書き方は locale と字で変わる (UTF-8 ではゼロ幅の字だけが \xNN になり、SJIS では \ が 1 つのまま
// 返ることがある) ので、1 つに決めて lsofForm と比べる。
func lsofInC(ctx context.Context, d deps, args ...string) (string, error) {
	out, _, err := runOK(ctx, d, []int{0, 1}, "env", append([]string{"LC_ALL=C", "lsof", "-w", "-Fn"}, args...)...)
	return out, err
}

// lsofForm は path を、C locale の lsof が書く形にする。
func lsofForm(p string) string {
	var b strings.Builder
	for _, c := range []byte(p) {
		i := strings.IndexByte("\\\b\f\n\r\t", c)
		switch {
		case i >= 0:
			b.WriteString(`\` + `\bfnrt`[i:i+1])
		case c < ' ':
			b.WriteString("^" + string(rune(c+'@')))
		case c < 0x7f:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, `\x%02x`, c)
		}
	}
	return b.String()
}

func collectOpen(ctx context.Context, d deps) (openSet, error) {
	out, err := lsofInC(ctx, d, "+c", "0", "-b")
	if err != nil {
		return openSet{}, err
	}
	s := newOpenSet(out)
	// 本物の macOS で開かれているパスが 100 に満たないことは無い。少なければ lsof が途中で失敗した
	if len(s.sorted) < 100 {
		return openSet{}, stopf("lsof が開かれているパスを %d 件しか返さない (失敗とみなす)", len(s.sorted))
	}
	return s, nil
}

// newOpenSet は lsofInC の出力から写しを作る。
func newOpenSet(out string) openSet {
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "n/") {
			seen[normalizeLsofPath(line[1:])] = true
		}
	}
	return openSet{sorted: slices.Sorted(maps.Keys(seen))}
}

// has は p 自体か、その中のどれかが開かれているか。
func (s openSet) has(p string) bool {
	p = lsofForm(p)
	i := sort.SearchStrings(s.sorted, p)
	if i < len(s.sorted) && s.sorted[i] == p {
		return true
	}
	j := sort.SearchStrings(s.sorted, p+"/")
	return j < len(s.sorted) && strings.HasPrefix(s.sorted[j], p+"/")
}

type openState int

const (
	notOpen openState = iota
	isOpen
	openUnknown
)

// openNow は移す直前の 1 件の取り直し。lsof 4.91 の実測 (2026-10-21):
//   - +D <dir> は開いているものがあっても **rc=1** で stdout に出す。-- <file> は rc=0 で出す。どちらも無ければ rc=1・出力なし
//   - -b を付けると +D は usage、-- は "status error" で、開いているかに関係なく常に失敗する (付けない)
//
// なので stdout に出たら rc に関係なく isOpen、rc=1 で stdout も stderr も空なら notOpen、それ以外 (stderr あり・期限切れ・
// 起動失敗) は openUnknown (残し、移せなかったものとして数える)。
func openNow(ctx context.Context, d deps, path string, dir bool) openState {
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	args := []string{"-w", "-Fn"}
	if dir {
		args = append(args, "+D", path)
	} else {
		args = append(args, "--", path)
	}
	out, errOut, rc, err := d.run(ctx, "lsof", args...)
	switch {
	case err != nil:
		return openUnknown
	case strings.Contains(out, "\nn/") || strings.HasPrefix(out, "n/"):
		return isOpen
	case rc == 1 && out == "" && errOut == "":
		return notOpen
	default:
		return openUnknown
	}
}
