package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// sessionEnv は Claude Code が Bash の子に渡す session の id。札に書き、edit-guard が hook の入力の session_id と比べる。
// 継承した値は、子の claude が自分の id で上書きする (2.1.335 で実測: CLAUDE_CODE_SESSION_ID=X を持たせて起こした claude -p の
// Bash は、X ではなくその claude の session_id を持った)。サブエージェント・workflow の Bash は親と同じ値を持つ (同じ session に数える)
const sessionEnv = "CLAUDE_CODE_SESSION_ID"

// editTools は edit-guard が見る道具と、書く先のパスの欄 (settings.json の matcher と同じ並び。matcher の読み方が Claude Code の版で
// 変わっても、ここで絞る)
var editTools = map[string]string{"Write": "file_path", "Edit": "file_path", "MultiEdit": "file_path", "NotebookEdit": "notebook_path"}

// runningTicket は走っている run の札 1 枚
type runningTicket struct {
	info   ticketInfo
	orphan bool // 持ち主の serial-run は死に、子だけが走っている
}

// runEditGuard は Claude Code の PreToolUse(Write / Edit / MultiEdit / NotebookEdit) hook として、検証が走っている作業ツリーの中への書き込みを止める。
// 止めるのは、この hook を呼んだ session が起こした run の木だけ (他の session・Claude の外の run と、持ち主の serial-run が死んだ孤児は知らせるだけ。その run を止める手がこちらに無い)。
// 🚨 判定できないとき (札を開けない・読めない・git が答えない) は通して hook.log に理由を残す。これは make test の指紋の比べ (scripts/tree_fingerprint.sh)
// の前に置く網で、止め損ねても最後の網が残る。止めすぎると Edit ができなくなる方が害が大きい
func runEditGuard(stdin io.Reader, stdout io.Writer) int {
	var in struct {
		ToolName  string         `json:"tool_name"`
		ToolInput map[string]any `json:"tool_input"`
		Cwd       string         `json:"cwd"`
		SessionID string         `json:"session_id"`
	}
	if err := json.NewDecoder(stdin).Decode(&in); err != nil || in.ToolInput == nil {
		return 0
	}
	key, ok := editTools[in.ToolName]
	if !ok {
		return 0
	}
	raw, _ := in.ToolInput[key].(string)
	if raw == "" {
		return 0
	}
	base, err := stateBase()
	if err != nil {
		return 0
	}
	// 走っている札が無ければ git を呼ばずに終わる (Edit のたびに走るので、普段はここで抜ける)
	runs := runningTickets(base)
	if len(runs) == 0 {
		return 0
	}
	target, ok := absTarget(raw, in.Cwd)
	if !ok {
		appendHookLog("edit-guard:pass", "書く先を絶対パスにできない: "+printable(raw))
		return 0
	}
	real := realPath(target)
	g := newGitCache()
	root, err := g.toplevel(real)
	if err != nil {
		appendHookLog("edit-guard:pass", "書く先の git が答えない: "+printable(real)+": "+printable(err.Error()))
		return 0
	}
	if root == "" {
		return 0 // repo の外
	}
	if skip, err := notFingerprinted(root, real); err != nil {
		appendHookLog("edit-guard:pass", "check-ignore が答えない: "+printable(real)+": "+printable(err.Error()))
		return 0
	} else if skip {
		return 0
	}
	var own, others []runningTicket
	for _, r := range runs {
		if !g.covers(r.info.Cwd, root, real) {
			continue
		}
		if !r.orphan && in.SessionID != "" && r.info.Session == in.SessionID {
			own = append(own, r)
		} else {
			others = append(others, r)
		}
	}
	switch {
	case len(own) > 0:
		reason := denyReason(raw, root, own, others)
		for _, r := range own {
			appendHookLog("edit-guard:denied", printable(real)+" <- "+printable(r.info.Cwd)+" の "+printable(r.info.Cmd))
		}
		writeHookOutput(stdout, map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "deny",
			"permissionDecisionReason": reason,
		}, real)
	case len(others) > 0:
		writeHookOutput(stdout, map[string]any{
			"hookEventName":     "PreToolUse",
			"additionalContext": othersNote(root, others),
		}, real)
	}
	return 0
}

func writeHookOutput(stdout io.Writer, hso map[string]any, real string) {
	if err := json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": hso}); err != nil {
		// 書けないと deny も知らせも届かない。黙らせず hook.log に残す
		appendHookLog("edit-guard:pass", "出力を書けない: "+printable(real)+": "+printable(err.Error()))
	}
}

// runningTickets は状態の置き場の全部の列 (repo ごとの列・default・-l で名指しした列) から、走っている run の札を集める。
// 走っている = 持ち主が flock を持ち子を起こした (RunStart がある) か、持ち主は死んだが子が生きている (孤児)。順番を待っているだけの札は数えない
// (make test は待ちの後に指紋を取るので、待っている間の編集は検査に混ざる。止めると列が長いときに編集できない時間が延びる)。
// 見るだけで、死んだ札を消さず孤児の子も止めない (lineup)。開けない・読めない札は数えずに hook.log に残す
func runningTickets(base string) []runningTicket {
	ents, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []runningTicket
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		q, err := openExistingQueue(filepath.Join(base, e.Name()))
		if err != nil {
			continue
		}
		preds, err := q.lineup()
		if err != nil {
			appendHookLog("edit-guard:pass", "札の一覧を読めない: "+printable(q.qdir())+": "+printable(err.Error()))
			continue
		}
		for _, p := range preds {
			if p.state == stateUnknown {
				appendHookLog("edit-guard:pass", "札を開けないか、孤児の子を ps で確かめられない: "+printable(q.ticketPath(p.seq)))
				continue
			}
			info, ok := readInfoRetry(q.ticketPath(p.seq))
			if !ok {
				appendHookLog("edit-guard:pass", "札を読めない: "+printable(q.ticketPath(p.seq)))
				continue
			}
			if p.state == stateAlive && info.RunStart.IsZero() {
				continue
			}
			orphan := p.state == stateOrphan
			// probe は読むだけでも LOCK_EX を取るので、別の hook の probe が同じ死んだ札を見ている間は、こちらには生きて見える
			// (並列の Edit・他の session の Edit で起きる)。持ち主の pid で確かめ直し、居なければ重ならない経路と同じ子の判定 (orphanChild) で
			// 孤児か死んだ札に戻す。持ち主の pid の使い回しは見分けない (札が残ったまま pid が一周し、かつ probe が重なったときだけ死んだ札が生きて見える)
			if !orphan && !pidExists(info.Pid) {
				if info.ChildPid <= 0 {
					continue
				}
				switch orphanChild(info, false) {
				case stateOrphan:
					orphan = true
				case stateUnknown:
					appendHookLog("edit-guard:pass", "孤児の子を ps で確かめられない: "+printable(q.ticketPath(p.seq)))
					continue
				default:
					continue
				}
			}
			out = append(out, runningTicket{info: info, orphan: orphan})
		}
	}
	return out
}

// pidExists は pid のプロセスが居るか (EPERM は居る)。pid の使い回しは見分けない
func pidExists(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// readInfoRetry は札の中身を読む。持ち主が書き直している途中 (rewriteInfo) を読むと JSON として読めないので、少し待って読み直す
func readInfoRetry(path string) (ticketInfo, bool) {
	for i := range 3 {
		if info, ok := readInfoAt(path); ok {
			return info, true
		}
		if i < 2 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	return ticketInfo{}, false
}

// absTarget は tool_input のパスを絶対パスにする (~/ は HOME、相対なら hook の入力の cwd に繋ぐ)。字面の . と .. を畳む
func absTarget(raw, cwd string) (string, bool) {
	switch {
	case filepath.IsAbs(raw):
	case strings.HasPrefix(raw, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		raw = filepath.Join(home, raw[2:])
	case filepath.IsAbs(cwd):
		raw = filepath.Join(cwd, raw)
	default:
		return "", false
	}
	return filepath.Clean(raw), true
}

// realPath は実体のパスを返す。在れば symlink を辿り、無ければ在る一番近い祖先を実体で解いて残りを繋ぐ
// (~/.claude/rules/x.md のような symlink 越しのパスと、まだ無いファイルを、実体の作業ツリーで見る)
func realPath(p string) string {
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(p, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// existingDir は p か、その在る一番近い祖先の dir を返す
func existingDir(p string) string {
	for {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// gitCache は 1 回の hook の中で、同じ dir の show-toplevel を 2 度呼ばない (札の cwd は同じことが多い)
type gitCache struct{ tops map[string]topResult }

type topResult struct {
	root string
	err  error
}

func newGitCache() *gitCache { return &gitCache{tops: map[string]topResult{}} }

// toplevel は p (ファイルか dir。無くてもよい) が属する作業ツリーの root の実パスを返す。repo の外なら "" と nil。
// git が答えない (時間切れ・想定外の失敗) なら誤りを返す
func (g *gitCache) toplevel(p string) (string, error) {
	dir := existingDir(p)
	if r, ok := g.tops[dir]; ok {
		return r.root, r.err
	}
	root, err := gitToplevel(dir)
	g.tops[dir] = topResult{root, err}
	return root, err
}

func gitToplevel(dir string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && strings.Contains(string(ee.Stderr), "not a git repository") {
			return "", nil
		}
		return "", err
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", nil // .git の中など (作業ツリーを持たない)
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	return root, nil
}

// covers は、cwd で起こした run が real (root の作業ツリーのファイル) を検査しうるかを返す。
// 同じ作業ツリー (root を (dev, ino) で比べる) で、run の cwd が root ならツリー全体、サブディレクトリならその下だけ
// (`cd src/foo && go test ./...` の間に docs/ や issues/ を止めない。別の module の依存の書き換えは止めない。
// tmp/ の下で起こした使い捨ての実験の run も外の木を止めない)。cwd と real は (dev, ino) で比べるので、cwd の綴りに symlink が挟まってもよい。
// cwd 自身を check-ignore に掛けない (symlink を挟んだ cwd は git が「beyond a symbolic link」で拒む。cwd の下の書く先は、指紋の外なら呼び出し側が先に通している)
func (g *gitCache) covers(cwd, root, real string) bool {
	if cwd == "" {
		return false
	}
	runRoot, err := g.toplevel(cwd)
	if err != nil {
		appendHookLog("edit-guard:pass", "札の cwd の git が答えない: "+printable(cwd)+": "+printable(err.Error()))
		return false
	}
	if runRoot == "" || !sameFile(runRoot, root) {
		return false
	}
	_, under := relUnder(cwd, real)
	return under
}

// relUnder は p が dir の下 (dir 自身を含む) なら、dir からの相対パスを返す。p の祖先を上りながら dir と (dev, ino) で比べる:
// 綴りの出所 (git の getcwd・serial-run の $PWD・Claude が渡したパス) ごとに大小・Unicode の正規化・symlink が違っても同じ dir と読む。
// p の祖先のうちまだ無いものは飛ばす
func relUnder(dir, p string) (string, bool) {
	for anc := p; ; {
		if sameFile(anc, dir) {
			rel, err := filepath.Rel(anc, p)
			return rel, err == nil
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			return "", false
		}
		anc = parent
	}
}

func sameFile(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// notFingerprinted は、make test の指紋 (scripts/tree_fingerprint.sh) が見ないパスか: root の下の tmp/ の下と、git に ignore されたもの。
// 走っている間に報告やログを書くのは正当で、検査にも混ざらない
func notFingerprinted(root, real string) (bool, error) {
	rel, under := relUnder(root, real)
	if !under || rel == "." {
		return false, nil
	}
	// 字面で見る (まだ無い tmp/ に最初のファイルを書く) のと、(dev, ino) で見る (TMP/ のような大小違いの綴り) の両方
	if rel == "tmp" || strings.HasPrefix(rel, "tmp/") {
		return true, nil
	}
	if _, under := relUnder(filepath.Join(root, "tmp"), real); under {
		return true, nil
	}
	// ./ を付ける: check-ignore は `:` で始まる引数を pathspec の magic と読む (`:x.md` を x.md として判定する)。
	// --literal-pathspecs にしない (check-ignore は literal の magic を受け付けず rc 128 で落ちる。git 2.55.0 で実測)
	_, err := gitOutput(root, "check-ignore", "-q", "--", "./"+rel)
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func runLine(r runningTicket) string {
	s := holderSummary(r.info, false)
	if r.orphan {
		return fmt.Sprintf("%s (持ち主の serial-run は終わり、子 pid %d だけが走っている)", s, r.info.ChildPid)
	}
	return fmt.Sprintf("%s (serial-run の pid %d)", s, r.info.Pid)
}

func denyReason(raw, root string, own, others []runningTicket) string {
	var b strings.Builder
	fmt.Fprintf(&b, "検証が走っている作業ツリー (%s) のファイルは書き換えません: %s。このセッションが起こした run: ", printable(root), printable(raw))
	for i, r := range own {
		if i > 0 {
			b.WriteString(" / ")
		}
		b.WriteString(runLine(r))
	}
	if len(others) > 0 {
		b.WriteString("。同じ作業ツリーで走っている他の run: ")
		for i, r := range others {
			if i > 0 {
				b.WriteString(" / ")
			}
			b.WriteString(runLine(r))
		}
	}
	b.WriteString("。走っている間に書き換えると、その run の結果はどの時点の木も検査していないことになる (make test は前後の指紋の比べで赤、mutate-verify は rc=9)。" +
		"Bash で書いても同じ。取れる手: run の終わりを待つ / 自分の Bash で起こした run なら TaskStop (nohup などで切り離した自分の run なら上の pid を kill) で止めてから直して回し直す (subagent など別の agent が起こした run の pid は kill しない) / 別の worktree で直す。" +
		"tmp/ の下と ignore されたファイルは書ける。この hook を止める: Claude Code の環境に SERIAL_RUN_HOOK_DISABLE=1 (issue 1145)")
	return b.String()
}

func othersNote(root string, others []runningTicket) string {
	var b strings.Builder
	fmt.Fprintf(&b, "serial-run の知らせ: 同じ作業ツリー (%s) で、このセッションからは止められない検証 (別の session・Claude の外から起こした run か、持ち主の serial-run が終わった run) が走っている: ", printable(root))
	for i, r := range others {
		if i > 0 {
			b.WriteString(" / ")
		}
		b.WriteString(runLine(r))
	}
	b.WriteString("。この書き込みはその run の結果を無効にする (止めてはいない。その run の持ち主に知らせるか、終わってから書く)")
	return b.String()
}
