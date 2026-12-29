package tmpclean

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"safefs"
)

const (
	kindSession = "session"
	kindTmpdir  = "tmpdir"
)

// entry は移す候補。dev/ino は選んだ時点の同一性 (safefs.Identity。TrashMove が移す直前に照合する)。
type entry struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	Dev  uint64 `json:"dev"`
	Ino  uint64 `json:"ino"`
	// MtimeNs は選んだ時点の mtime (prefs と gone-source だけが持つ。apply が作り直した候補と移す直前に照合する)
	MtimeNs int64 `json:"mtime_ns,omitempty"`
}

type kept struct {
	path   string
	reason string
}

// selection は候補を選ぶ条件。plan に書き、apply は plan から読む (apply 側で days >= 1 と既知の kinds を検査し直す)。
type selection struct {
	Kinds       []string `json:"kinds"`
	SessionDays int      `json:"session_days"`
	TmpdirDays  int      `json:"tmpdir_days"`
	// prefs の条件。形 (prefsShape の返す名前)・日数・中身のあるものも候補にするか
	PrefsShapes   []string `json:"prefs_shapes,omitempty"`
	PrefsDays     int      `json:"prefs_days,omitempty"`
	PrefsNonEmpty bool     `json:"prefs_nonempty,omitempty"`
	// gone-source の条件。置き場 (goneSources の Place)・日数・作り直せない履歴 (nvim の undo・swap など) も候補にするか
	GoneDirs    []string `json:"gone_dirs,omitempty"`
	GoneDays    int      `json:"gone_days,omitempty"`
	GoneHistory bool     `json:"gone_history,omitempty"`
}

func (s selection) has(kind string) bool {
	for _, k := range s.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func (s selection) validate() error {
	if len(s.Kinds) == 0 {
		return stopf("種類が空")
	}
	seen := map[string]bool{}
	for _, k := range s.Kinds {
		if k != kindSession && k != kindTmpdir && k != kindDerivedData && k != kindPrefs && k != kindGone {
			return stopf("知らない種類: %q", k)
		}
		if seen[k] {
			return stopf("種類が重複している: %q", k)
		}
		seen[k] = true
	}
	if s.has(kindSession) && s.SessionDays < 1 || s.has(kindTmpdir) && s.TmpdirDays < 1 {
		return stopf("日数は 1 以上 (session=%d, tmpdir=%d)", s.SessionDays, s.TmpdirDays)
	}
	if err := s.validatePrefs(); err != nil {
		return err
	}
	return s.validateGone()
}

func (s selection) validatePrefs() error {
	if !s.has(kindPrefs) {
		if len(s.PrefsShapes) > 0 || s.PrefsNonEmpty || s.PrefsDays != 0 { // CLI の -prefs-days だけの誤りは runPlan が止める
			return stopf("prefs の条件は -kinds に prefs があるときだけ使える")
		}
		return nil
	}
	if len(s.PrefsShapes) == 0 {
		return stopf("prefs は形 (-prefs-shape) を 1 つ以上選ぶ")
	}
	if s.PrefsDays < 1 || s.PrefsDays > maxDays {
		return stopf("prefs の日数は 1〜%d (prefs=%d)", maxDays, s.PrefsDays)
	}
	seen := map[string]bool{}
	for _, x := range s.PrefsShapes {
		if err := validPrefsShape(x); err != nil {
			return err
		}
		if seen[x] {
			return stopf("形が重複している: %q", x)
		}
		seen[x] = true
	}
	return nil
}

func (s selection) validateGone() error {
	if !s.has(kindGone) {
		if len(s.GoneDirs) > 0 || s.GoneDays != 0 || s.GoneHistory { // CLI の -gone-days だけの誤りは runPlan が止める
			return stopf("gone-source の条件は -kinds に gone-source があるときだけ使える")
		}
		return nil
	}
	if len(s.GoneDirs) == 0 {
		return stopf("gone-source は置き場 (-gone-dir) を 1 つ以上選ぶ")
	}
	if s.GoneDays < 1 || s.GoneDays > maxDays {
		return stopf("gone-source の日数は 1〜%d (gone=%d)", maxDays, s.GoneDays)
	}
	seen := map[string]bool{}
	for _, p := range s.GoneDirs {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return stopf("置き場は正規化した絶対パスで書く: %q", p)
		}
		if seen[p] {
			return stopf("置き場が重複している: %q", p)
		}
		seen[p] = true
	}
	return nil
}

var sessionIDShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// world は 1 回の判定で使う材料 (根・生きているもの・開かれているパス・今の時刻)。
type world struct {
	roots roots
	// sessionProjects・tmpdirNames は根の直下の名前 (その種類を選んだときだけ。根を読めなければ gatherWorld が止める)
	sessionProjects []string
	tmpdirNames     []string
	live            liveInfo
	open            openSet
	namedLikeProcs  map[safefs.ID]bool // TMPDIR の直下で、動いているプロセスと同じ名前のもの (tmpdir で使う)
	// derivedData は DerivedData の直下と読んだ持ち主 (derived-data で使う)。derivedDataRoot が空なら根が無い (0 件)
	derivedData     []ddEntry
	derivedDataRoot string
	// derivedDataMovedGone は同じ apply の中で、持ち主が消えていると確かめて移した info.plist の hash (移した後は読み直しても見えない)
	derivedDataMovedGone map[string]bool
	// prefsRoot は Preferences の根 (prefs を選んだときだけ。空なら根が無い = 0 件)、prefsNames はその直下の名前
	prefsRoot  string
	prefsNames []string
	// gone は gone-source の置き場、goneFiles はその中の元の場所を読み取れたもの、goneUnreadable は読めなかったもの
	gone           goneScope
	goneFiles      []goneFile
	goneUnreadable []string
	now            time.Time
}

func gatherWorld(ctx context.Context, d deps, sel selection) (world, error) {
	sessionNeed := sessionSkip
	if sel.has(kindSession) {
		sessionNeed = sessionRequired
	}
	r, err := resolveRoots(d, sessionNeed, sel.has(kindTmpdir))
	if err != nil {
		return world{}, err
	}
	if !sel.has(kindTmpdir) {
		r.tmpdir = "" // 選んでいない種類の根は検査点に入れない (scratchpad の根と揃える)
	}
	w := world{roots: r, now: d.now()}
	if sel.has(kindSession) {
		if w.live, err = collectLive(ctx, d, r); err != nil {
			return world{}, err
		}
		if w.sessionProjects, err = readRootNames("scratchpad", r.session); err != nil {
			return world{}, err
		}
	}
	if sel.has(kindTmpdir) && r.tmpdir != "" {
		if w.tmpdirNames, err = readRootNames("TMPDIR", r.tmpdir); err != nil {
			return world{}, err
		}
	}
	if w.open, err = collectOpen(ctx, d); err != nil {
		return world{}, err
	}
	if sel.has(kindTmpdir) && r.tmpdir != "" {
		if w.namedLikeProcs, err = collectNamedLikeProcs(ctx, d, r.tmpdir); err != nil {
			return world{}, err
		}
	}
	if sel.has(kindDerivedData) {
		if w.derivedDataRoot, err = resolveDerivedDataRoot(d); err != nil {
			return world{}, err
		}
		if w.derivedDataRoot != "" {
			if w.derivedData, err = collectDerivedData(ctx, d, w.derivedDataRoot, ""); err != nil {
				return world{}, stopf("DerivedData の根を読めない: %v", err)
			}
		}
	}
	if sel.has(kindPrefs) {
		if w.prefsRoot, err = resolvePrefsRoot(d); err != nil {
			return world{}, err
		}
		if w.prefsRoot != "" {
			if w.prefsNames, err = readRootNames("Preferences", w.prefsRoot); err != nil {
				return world{}, err
			}
		}
	}
	if sel.has(kindGone) {
		if w.gone, err = resolveGoneScope(d, sel.GoneDirs); err != nil {
			return world{}, err
		}
		if w.goneFiles, w.goneUnreadable, err = collectGone(ctx, w.gone); err != nil {
			return world{}, err
		}
	}
	return w, nil
}

// candidates は今の候補と、残したものの理由を返す。plan と apply が同じこの関数を呼ぶ (apply は plan を信用せず、
// plan に載っていて今も候補であるものだけを移す)。
func candidates(w world, sel selection) ([]entry, []kept) {
	var out []entry
	var ks []kept
	keep := func(p, why string) { ks = append(ks, kept{path: p, reason: why}) }
	if sel.has(kindSession) {
		cut := w.now.Add(-time.Duration(sel.SessionDays) * 24 * time.Hour)
		for _, proj := range w.sessionProjects {
			pp := filepath.Join(w.roots.session, proj)
			if !strings.HasPrefix(proj, "-") || !isRealDir(pp) {
				continue // project dir の形でない (根の直下のファイル・他のツールの dir)。数えるだけで触らない
			}
			sids, err := readDirSorted(pp)
			if err != nil {
				keep(pp, "読めない") // 根でない 1 つの project の失敗は、その中を残して他の判定を続ける
				continue
			}
			for _, sid := range sids {
				p := filepath.Join(pp, sid)
				switch {
				case !sessionIDShape.MatchString(sid) || !isRealDir(p):
					keep(p, "セッション dir の形でない")
				case w.live.projectLive(proj):
					keep(p, "生きている claude が居るプロジェクト")
				case w.live.ids[sid]:
					keep(p, "生きているセッション")
				case w.open.has(p):
					keep(p, "開かれている")
				default:
					if why := staleReason(p, cut, false); why != "" {
						keep(p, why)
						continue
					}
					if e, ok := newEntry(kindSession, p); ok {
						out = append(out, e)
					} else {
						keep(p, "同一性を取れない")
					}
				}
			}
		}
	}
	if sel.has(kindTmpdir) && w.roots.tmpdir != "" {
		cut := w.now.Add(-time.Duration(sel.TmpdirDays) * 24 * time.Hour)
		for _, name := range w.tmpdirNames {
			p := filepath.Join(w.roots.tmpdir, name)
			fi, err := os.Lstat(p)
			id, idErr := safefs.Identity(p)
			switch {
			case err != nil || idErr != nil:
				keep(p, "読めない")
			case strings.HasPrefix(name, "com.apple."):
				keep(p, "システム")
			case unmovable(fi):
				keep(p, "移せない属性 (immutable / SIP)")
			case w.namedLikeProcs[id]:
				// 長く動く daemon の一時 dir (contentlinkingd など)。中が空で mtime は起動時刻のままなので、日数の閾値では守れない
				keep(p, "動いているプロセスと同じ名前")
			case fi.Mode()&fs.ModeSymlink != 0:
				keep(p, "symlink")
			case w.open.has(p):
				keep(p, "開かれている")
			default:
				if why := staleReason(p, cut, true); why != "" {
					keep(p, why)
					continue
				}
				if e, ok := newEntry(kindTmpdir, p); ok {
					out = append(out, e)
				} else {
					keep(p, "同一性を取れない")
				}
			}
		}
	}
	if sel.has(kindDerivedData) {
		out = append(out, derivedDataCandidates(w, keep)...)
	}
	if sel.has(kindPrefs) {
		out = append(out, prefsCandidates(w, sel, keep)...)
	}
	if sel.has(kindGone) {
		out = append(out, goneCandidates(w, sel, keep)...)
	}
	return out, ks
}

// fileCandidate は通常のファイル 1 つを候補にする (prefs と gone-source)。候補にできなければ、残す理由を返す。
// どちらも移す直前の 1 件ずつの lsof を取らないので、選んだ時点の mtime を持たせて fileUnchanged で照合する。
func (w world) fileCandidate(kind, p string, cut time.Time) (entry, string) {
	fi, err := os.Lstat(p)
	switch {
	case err != nil:
		return entry{}, "読めない"
	case !fi.Mode().IsRegular():
		return entry{}, "通常のファイルでない"
	case !fi.ModTime().Before(cut):
		return entry{}, "新しい"
	case unmovable(fi):
		return entry{}, "移せない属性 (immutable / SIP)"
	case w.open.has(p):
		return entry{}, "開かれている"
	}
	e, ok := newEntry(kind, p)
	if !ok {
		return entry{}, "同一性を取れない"
	}
	e.MtimeNs = fi.ModTime().UnixNano()
	return e, ""
}

// fileUnchanged は移す直前に e を Lstat し直し、通常のファイルで、mtime が plan の時点と同じかを確かめる
// (同じ inode のまま書かれたものは dev/ino の照合では見分けられない)。この確かめから rename までの窓は残る。
func fileUnchanged(e entry) bool {
	fi, err := os.Lstat(e.Path)
	return err == nil && fi.Mode().IsRegular() && fi.ModTime().UnixNano() == e.MtimeNs
}

// staleReason は p (自身と中の全部。ファイルも dir も) が cut より前に最後に更新されたなら "" を返し、そうでなければ残す理由を返す。
// dir 自身の mtime は中を書き換えても変わらないので中まで見る。ファイルだけで見ない (テストが mktemp -d で作ったばかりの空の dir を
// 古いと読む)。走査に失敗したら残す。noSockets なら socket / FIFO を含むものも残す (パスを覚えて fd を持たない常駐の置き場)。
func staleReason(p string, cut time.Time, noSockets bool) string {
	why := ""
	err := filepath.WalkDir(p, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !fi.ModTime().Before(cut) {
			why = "新しい"
			return fs.SkipAll
		}
		if noSockets && fi.Mode()&(fs.ModeSocket|fs.ModeNamedPipe) != 0 {
			why = "socket / FIFO を含む"
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "読めない"
	}
	return why
}

func newEntry(kind, p string) (entry, bool) {
	id, err := safefs.Identity(p)
	if err != nil || id == (safefs.ID{}) {
		return entry{}, false
	}
	return entry{Kind: kind, Path: p, Dev: id.Dev, Ino: id.Ino}, true
}

func isRealDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

// readDirSorted は読めなければ失敗を返す。空の一覧に畳まない: 根を読めなかったときと本当に何も無いときを区別できず、「候補 0 件」の成功に見える
func readDirSorted(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// 一覧を読めても辿れない (r あり x なし) dir は、中の Lstat が全部失敗し「dir でない」「形でない」に化ける。辿れるかを先に見る
	// (filepath.Join は "." を畳むので文字列で繋ぐ)
	if _, err := os.Lstat(dir + "/."); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// readRootNames は種類の根の直下を読み、読めなければ止める。根の失敗は個別の項目の判定不能と違い、その種類の全部を見ていない
func readRootNames(label, root string) ([]string, error) {
	names, err := readDirSorted(root)
	if err != nil {
		return nil, stopf("%s の根を読めない: %v", label, err)
	}
	return names, nil
}
