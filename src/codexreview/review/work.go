package review

import (
	"atomicfile"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"proctree"
	"safefs"
	"slices"
	"strconv"
	"strings"
	"subproc"
	"sync"
	"syscall"
	"time"

	"proctree/childrun"
)

const (
	stateFile = "run.json"
	lockFile  = "lock"
	// markFile は、この道具が作った dir の印。中身は run の ID で、消す前に照合する
	markFile  = ".codex-review-run"
	tmpPrefix = "codex-review"
)

// state は run.json の中身。--resume と clean が読む。
type state struct {
	ID      string    `json:"id"`
	Started time.Time `json:"started"`
	Options Options   `json:"options"`
	Target  Target    `json:"target"`
	Hold    string    `json:"hold"` // 周のプロンプトと出力の置き場
	Src     string    `json:"src"`  // 読む周の worktree
	// Tmp は、この run が作った一時 dir の全部 (Hold と worktree の親)。clean はここに在るものだけを消す
	Tmp []string `json:"tmp"`
}

// work は 1 つの run の置き場。lock を持っている間だけ使う。
type work struct {
	dir  string
	lock *os.File

	mu sync.Mutex
	state
}

// ErrBusy は、ほかのプロセスがその run を使っているときの誤り。
var ErrBusy = errors.New("この run は動いている")

func createWork(ctx context.Context, e Env, o Options, t Target) (*work, error) {
	cmd := subproc.CommandContext(ctx, e.tool("skill-tmpdir"), tmpPrefix)
	cmd.Dir = t.Tree
	parent, err := output(cmd)
	if err != nil {
		return nil, fmt.Errorf("出力の置き場を作れない: %w", err)
	}
	now := e.now()
	dir, err := os.MkdirTemp(parent, now.Format("run.20060102-150405."))
	if err != nil {
		return nil, err
	}
	w := &work{dir: dir, state: state{ID: rand.Text(), Started: now, Options: o, Target: t}}
	if err := w.mark(dir); err != nil {
		return nil, err
	}
	if err := w.acquire(); err != nil {
		return nil, err
	}
	if w.Hold, err = w.tempDir(e.PrivateTmp, tmpPrefix+"."); err != nil {
		return nil, err
	}
	if err := os.Mkdir(w.rounds(), 0o755); err != nil {
		return nil, err
	}
	// 人と、出力を写す skill は <run>/rounds で読める。rg と find は symlink を辿らないので、並べて走る周の検索には掛からない
	return w, os.Symlink(w.rounds(), filepath.Join(dir, "rounds"))
}

// openWork は前に作った run を開いて lock を取る。
func openWork(dir string) (*work, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	w := &work{dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return nil, fmt.Errorf("codex-review の run ではない: %w", err)
	}
	if err := json.Unmarshal(b, &w.state); err != nil {
		return nil, fmt.Errorf("%s を読めない: %w", stateFile, err)
	}
	// run.json はありふれた名前なので、ほかの道具が使っている dir を run と読んで clean に消させない
	if owned, err := w.owns(dir); err != nil {
		return nil, err
	} else if !owned {
		return nil, fmt.Errorf("codex-review の run ではない (印が合わない): %s", dir)
	}
	return w, w.acquire()
}

// mark は、この run が作った dir に印を置く。
func (w *work) mark(dir string) error {
	return os.WriteFile(filepath.Join(dir, markFile), []byte(w.ID+"\n"), 0o600)
}

// owns は、dir がこの run の作ったものか。パスだけでは決めず、作ったときに置いた印を照合する:
// 一時領域は OS が掃除するので、同じ名前が別の run のものになっていることがある。
func (w *work) owns(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	return w.marked(root)
}

func (w *work) marked(root *os.Root) (bool, error) {
	mark, err := root.ReadFile(markFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil && strings.TrimSpace(string(mark)) == w.ID, err
}

// inside は dir を開き、この run の印があることを確かめてから fn に渡す。
// fn が root を通して触る限り、確かめた後に dir の名前が別のものを指すようになっても、そちらには届かない。
func (w *work) inside(dir string, fn func(root *os.Root) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if owned, err := w.marked(root); err != nil {
		return err
	} else if !owned {
		return fmt.Errorf("%s は、片付けの途中で別のものに変わった", dir)
	}
	return fn(root)
}

func (w *work) acquire() error {
	f, err := os.OpenFile(filepath.Join(w.dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return fmt.Errorf("%w: %s", ErrBusy, w.dir)
		}
		return fmt.Errorf("lock を取れない: %w", err)
	}
	w.lock = f
	return nil
}

// release は lock を放す。閉じるだけにしない: 同時に起こした子が exec するまでの間、写しの fd を持っていて、lock が残る。
func (w *work) release() {
	_ = syscall.Flock(int(w.lock.Fd()), syscall.LOCK_UN)
	_ = w.lock.Close()
}

func (w *work) rounds() string { return filepath.Join(w.Hold, "rounds") }

func (w *work) save() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.saveLocked()
}

func (w *work) saveLocked() error {
	b, err := json.MarshalIndent(w.state, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(w.dir, stateFile), append(b, '\n'), 0o644)
}

// tempDir は一時 dir を作り、印を置いて run.json に控える。
func (w *work) tempDir(parent, pattern string) (string, error) {
	dir, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return "", err
	}
	if err := w.mark(dir); err != nil {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Tmp = append(w.Tmp, dir)
	return dir, w.saveLocked()
}

// users は、この run の一時 dir のどれかを使っているプロセス。道具が強制終了されると、周の codex や、codex が起こした
// サーバが残って、出力や worktree を使い続ける。
func (w *work) users(ctx context.Context) ([]string, error) {
	return processesUsing(ctx, w.Tmp)
}

// processesUsing は、dirs のどれかをコマンド行に持つか、作業ディレクトリにしているか、中のファイルを開いているプロセス。
// `sleep 600 &` や、名前を書き換えるサーバは、コマンド行に dirs のパスを持たない。
// パスを引数に持つだけで開いていないプロセスも数える: 片付けが止まるだけで、出力の pid を見て利用者が決められる。
func processesUsing(ctx context.Context, dirs []string) ([]string, error) {
	began, err := firstBirth(dirs)
	if err != nil || began.IsZero() {
		return nil, err
	}
	out, err := output(subproc.CommandContext(ctx, "/usr/bin/env", proctree.PSLocale, "ps", "-Aww", "-o", "pid=,ppid=,etime=,command="))
	if err != nil {
		return nil, fmt.Errorf("プロセスの一覧を取れない: %w", err)
	}
	var lines, young []string
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		lines = append(lines, line)
		// 周が残したプロセスは、どれも置き場より新しい。前から動いているシェルやエディタが後から中を開いた形は見ない:
		// 消えて困るものは中に無く、lsof に利用者の全部のプロセスを渡すと CPU を 0.8 秒使い、並べて打つと互いに待つ
		if age, ok := proctree.ParseEtime(f[2]); !ok || age <= time.Since(began)+2*time.Second {
			young = append(young, f[0])
		}
	}
	inside, err := openInside(ctx, young, dirs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(lines, func(line string) bool {
		pid, _, _ := strings.Cut(line, " ")
		return !inside[pid] && !slices.ContainsFunc(dirs, func(d string) bool { return strings.Contains(line, d+"/") })
	}), nil
}

// firstBirth は、今も在る dirs のうち、最も古いものができた時刻。1 つも無ければゼロ値。
func firstBirth(dirs []string) (time.Time, error) {
	var first time.Time
	for _, d := range dirs {
		var st syscall.Stat_t
		if err := syscall.Stat(d, &st); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return first, fmt.Errorf("%s を読めない: %w", d, err)
		}
		if t := time.Unix(st.Birthtimespec.Unix()); first.IsZero() || t.Before(first) {
			first = t
		}
	}
	return first, nil
}

// openInside は、pids のうち、作業ディレクトリか、開いているファイルが dirs のどれかの中にあるもの。
func openInside(ctx context.Context, pids, dirs []string) (map[string]bool, error) {
	self := strconv.Itoa(os.Getpid())
	out, err := output(subproc.CommandContext(ctx, "/usr/sbin/lsof", "-w", "-n", "-P", "-a", "-p", strings.Join(append(pids, self), ","), "-F", "pn"))
	if err != nil && childrun.WaitStatus(err) != 1 { // 1 は、終わったプロセスか、ほかの利用者のプロセスが混ざっていたとき
		return nil, fmt.Errorf("プロセスが開いているファイルを読めない: %w", err)
	}
	return insideOf(out, self, dirs)
}

// insideOf は lsof の -F pn の出力から、名前が dirs のどれかの中にあるプロセスを選ぶ。
// lsof は、読めなかったときも、当たるプロセスが無いときと同じ終了コードを返す。必ず読める self の行が無ければ、読めなかったとみなす。
func insideOf(out, self string, dirs []string) (map[string]bool, error) {
	inside, pid, read := map[string]bool{}, "", false
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if p, ok := strings.CutPrefix(line, "p"); ok {
			pid = p
		} else if name, ok := strings.CutPrefix(line, "n"); ok {
			read = read || pid == self
			path := proctree.UnescapeLsofName(name)
			if slices.ContainsFunc(dirs, func(d string) bool { return safefs.Within(path, d) }) {
				inside[pid] = true
			}
		}
	}
	if !read {
		return nil, errors.New("lsof が、この道具自身が開いているファイルも返さない")
	}
	return inside, nil
}
