package tmpclean

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"safefs"
)

// kindGone は、元のファイルが消えたキャッシュと履歴 (nvim の luac・undo・swap、Python の pyc など)。
//
// 作る道具は元のファイル 1 つにつき 1 つ書き、元のファイルが消えても片付けない。元の絶対パスが名前か置き場に入っているので、
// そこから元の場所を読み取り (sourceOf)、無いと言い切れるものだけを候補にする (sourceState)。
//
// 移す直前の 1 件ずつの lsof は取らない (1 件 0.3 秒で、1 万件なら 1 時間かかる)。キャッシュと undo は読み書きの間しか開かれず、
// lsof に出ない。編集の間ずっと開かれている swap は、apply の始めに取る全体の lsof の写しに出る。
const kindGone = "gone-source"

// goneRoot は探す場所。
type goneRoot struct {
	path string
	// cache は、中のものを道具が作り直す場所か
	cache bool
}

func prodGoneRoots(home string) []goneRoot {
	return []goneRoot{
		{path: filepath.Join(home, ".cache"), cache: true},
		{path: filepath.Join(home, "Library/Caches"), cache: true},
		{path: filepath.Join(home, ".local/state")},
	}
}

// source は名前から読み取った元のファイル。
type source struct {
	place string // 同じ付け方の名前が並ぶ置き場 (一覧と選択の単位)
	// path は元のファイルの絶対パス。道具が末尾に足した字 (luac の c・swap の .swp) は付いたまま
	path string
	// parts は、/ を % に置き換えた名前を % で分けたもの。元の名前に入っている % を区切りと見分けるために残す
	parts []string
	// history は、消すと作り直せないか (編集の履歴・復旧用のファイル)。
	// 名前の形でも決める: undo を ~/.cache の下に置く vim の設定があり、場所だけで決めるとキャッシュに数える
	history bool
}

// pycName は Python が書くキャッシュの名前 (foo.cpython-39.pyc・foo.cpython-39.opt-2.pyc)。
var pycName = regexp.MustCompile(`^(.+)\.(?:cpython-|pypy)[0-9]+(?:\.opt-[0-9A-Za-z]+)?\.pyc$`)

// sourceOf は root の下の path の名前から元のファイルを読み取る。元のパスを持たない名前なら ok=false。
//
// 読める形は 3 つ:
//   - パスを URL の形で書いた名前 (%2FUsers%2Fme%2Fa.luac。nvim の vim.loader)
//   - / を % に置き換えた名前 (%Users%me%a.txt。vim の undodir と、末尾が // の directory・backupdir)
//   - 元のパスの並びを写した置き場 (<置き場>/Users/me/a.cpython-39.pyc。Python の PYTHONPYCACHEPREFIX)
func sourceOf(root goneRoot, path string) (source, bool) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	if !strings.HasPrefix(dir, root.path+"/") {
		return source{}, false
	}
	if strings.HasPrefix(name, "%2F") || strings.HasPrefix(name, "%2f") {
		p, err := url.PathUnescape(name)
		return source{place: dir, path: p, history: !root.cache}, err == nil && startsAtRealDir(p)
	}
	if rest, ok := strings.CutPrefix(name, "%"); ok {
		parts := strings.Split(rest, "%")
		p := "/" + strings.Join(parts, "/")
		return source{place: dir, path: p, parts: parts, history: true}, startsAtRealDir(p)
	}
	if !strings.HasSuffix(name, ".pyc") || filepath.Base(dir) == "__pycache__" { // __pycache__ の中のものは、元のファイルの隣にある
		return source{}, false
	}
	m := pycName.FindStringSubmatch(name)
	if m == nil {
		return source{}, false
	}
	// この名前の pyc が __pycache__ の外に在るのは、PYTHONPYCACHEPREFIX の置き場だけとみなす。usr や opt という dir の下にこの名前で置く
	// 道具があれば、/usr や /opt のものと読む (キャッシュなので、作った道具が書き直すか、ゴミ箱から戻せる)
	comps := strings.Split(strings.TrimPrefix(dir, root.path+"/"), "/")
	for i := 1; i < len(comps); i++ {
		p := "/" + strings.Join(comps[i:], "/") + "/" + m[1] + ".py"
		if startsAtRealDir(p) {
			place := filepath.Join(root.path, filepath.Join(comps[:i]...))
			return source{place: place, path: p, history: !root.cache}, true
		}
	}
	return source{}, false
}

// startsAtRealDir は p が 2 階層以上の絶対パスで、最初の要素が実在する dir か。URL やただの記号で始まる名前を、パスと読まないために見る。
func startsAtRealDir(p string) bool {
	comps := strings.SplitN(p, "/", 3)
	if len(comps) < 3 || comps[0] != "" || comps[1] == "" || comps[2] == "" {
		return false
	}
	return isDir("/" + comps[1])
}

// isDir は p が dir か、dir への symlink か (/tmp と /var は symlink)。
//
// dupscan:allow intentional doctor の docker の dirExists (アプリが入っているか) と、os.Stat の定型が同じなだけ。symlink の扱いはそれぞれの用途で決まる
func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// sourceState は元のファイルの状態。候補にするのは ownerIsGone だけ。
func sourceState(s source) ownerState {
	p := safefs.NormalizeSystemLinks(s.path)
	if onExternalVolume(p, externalVolumeRoots) {
		return ownerIsUnknown
	}
	if isDir(filepath.Dir(p)) && existsUpTo(filepath.Dir(p)+"/", filepath.Base(p)) || percentPathExists("", s.parts) {
		return ownerIsPresent
	}
	return ownerOf(p)
}

// existsUpTo は prefix+last か、last の末尾の字を落としたもののどれかが在るか。
// 道具が元の名前の後ろに何を足すかは道具ごとに違う (luac の c・swap の .swp・backup の ~・セッションの .vim) ので、
// 足し方の一覧を持たず、短くした名前を全部見る。元のファイルが消えていて、名前の始めが同じ別のファイルが在るときも「在る」と読む。
func existsUpTo(prefix, last string) bool {
	for i := len(last); i > 0; i-- {
		if _, err := os.Lstat(prefix + last[:i]); err == nil {
			return true
		}
	}
	return false
}

// percentPathExists は、/ を % に置き換えた名前の % を、区切りか元の名前の % のどちらかに読んで、在るパスになるか。
func percentPathExists(dir string, parts []string) bool {
	joined := "" // 元の名前の % と読んだ所まで
	for i, part := range parts {
		if i == len(parts)-1 {
			return existsUpTo(dir+"/"+joined, part)
		}
		p := dir + "/" + joined + part
		// 空の要素は区切りに読まない (パスの中に // は無い)
		if joined+part != "" && isDir(p) && percentPathExists(p, parts[i+1:]) {
			return true
		}
		joined += part + "%"
	}
	return false
}

// resolveGoneRoots は探す場所のうち在るものを返す。在るのに使えなければ止める。
func resolveGoneRoots(d deps) ([]goneRoot, error) {
	if len(d.goneRoots) == 0 {
		return nil, stopf("キャッシュと履歴の場所が分からない")
	}
	if d.strictRoots {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, stopf("ホームの場所が分からない: %v", err)
		}
		if !slices.Equal(d.goneRoots, prodGoneRoots(home)) {
			return nil, stopf("キャッシュと履歴の根が想定外: %v", d.goneRoots)
		}
	}
	var out []goneRoot
	for _, r := range d.goneRoots {
		if _, err := os.Lstat(r.path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := realDir(r.path); err != nil {
			return nil, stopf("キャッシュと履歴の根を使えない: %v", err)
		}
		out = append(out, r)
	}
	return out, nil
}

// goneScope は gone-source で移してよいもの (選んだ置き場 → その根)。候補の選定と検査点が同じこれを使う。
type goneScope map[string]goneRoot

// resolveGoneScope は選んだ置き場を検査する。根の下に無いもの・使えないものがあれば止める。
func resolveGoneScope(d deps, places []string) (goneScope, error) {
	roots, err := resolveGoneRoots(d)
	if err != nil {
		return nil, err
	}
	scope := goneScope{}
	for _, p := range places {
		for _, r := range roots {
			if strings.HasPrefix(p, r.path+"/") {
				scope[p] = r
			}
		}
		if _, ok := scope[p]; !ok {
			return nil, stopf("キャッシュと履歴の根の下にない置き場: %s", p)
		}
		if err := realDir(p); err != nil {
			return nil, stopf("置き場を使えない: %v", err)
		}
	}
	return scope, nil
}

// sourceIn は path が選んだ置き場のものなら、その元のファイルを返す。
func (s goneScope) sourceIn(path string) (source, bool) {
	for place, root := range s {
		if src, ok := sourceOf(root, path); ok && src.place == place {
			return src, true
		}
	}
	return source{}, false
}

// allowsRegularFile は path が選んだ置き場の、元の場所を読み取れる名前の通常のファイルか (検査点が使う)。
func (s goneScope) allowsRegularFile(path string) bool {
	if _, ok := s.sourceIn(path); !ok {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

// stillGone は移す直前に、元のファイルが今も無いと言い切れるかを確かめる。
func (s goneScope) stillGone(path string) bool {
	src, ok := s.sourceIn(path)
	return ok && sourceState(src) == ownerIsGone
}

// trashSubdir は移し先の中での置き場。根の名前から下の並びを保つ (pyc には __init__ のような同じ名前が並び、平らに置くと
// 元の場所が分からない)。根の名前の先頭の点は落とす (付けたままだと、Finder でゴミ箱を開いても見えない)。
func (s goneScope) trashSubdir(path string) string {
	for place, root := range s {
		if strings.HasPrefix(path, place+"/") {
			return filepath.Join(strings.TrimPrefix(filepath.Base(root.path), "."), strings.TrimPrefix(filepath.Dir(path), root.path))
		}
	}
	return ""
}

// goneFile は元の場所を読み取れた 1 件。
type goneFile struct {
	path string
	src  source
}

// walkSources は dir の下を歩き、元の場所を読み取れる名前のものを fn に渡す。読めなかったものは unreadable に渡して続ける。
// dir 自身を読めない・辿れないなら失敗を返す。
func walkSources(ctx context.Context, root goneRoot, dir string, fn func(goneFile, fs.DirEntry), unreadable func(path string)) error {
	if _, err := readDirSorted(dir); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, de fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil && path == dir:
			return err
		case err != nil:
			unreadable(path)
			if de != nil && de.IsDir() {
				return fs.SkipDir
			}
			return nil
		case de.IsDir():
			return nil
		}
		if src, ok := sourceOf(root, path); ok {
			fn(goneFile{path: path, src: src}, de)
		}
		return nil
	})
}

// collectGone は選んだ置き場の、元の場所を読み取れるものを集める。置き場を読めない・読み取れるものが 1 つも無い置き場がある
// (gone-sources の place でないパスを渡した) なら、0 件にせず止める。
func collectGone(ctx context.Context, scope goneScope) (files []goneFile, unreadable []string, err error) {
	places := make([]string, 0, len(scope))
	for p := range scope {
		places = append(places, p)
	}
	sort.Strings(places)
	for _, place := range places {
		before := len(files)
		err := walkSources(ctx, scope[place], place, func(f goneFile, _ fs.DirEntry) {
			if f.src.place == place { // 入れ子の別の置き場のものは、選ばれていない
				files = append(files, f)
			}
		}, func(path string) { unreadable = append(unreadable, path) })
		if err != nil {
			return nil, nil, stopf("置き場を読めない: %v", err)
		}
		if len(files) == before {
			return nil, nil, stopf("元の場所を読み取れるものが無い置き場: %s", place)
		}
	}
	return files, unreadable, nil
}

// goneCandidates は、元のファイルが無いと言い切れて、GoneDays 日より古いものを選ぶ。
func goneCandidates(w world, sel selection, keep func(p, why string)) []entry {
	cut := w.now.Add(-time.Duration(sel.GoneDays) * 24 * time.Hour)
	var out []entry
	for _, p := range w.goneUnreadable {
		keep(p, "読めない")
	}
	for _, f := range w.goneFiles {
		switch sourceState(f.src) {
		case ownerIsPresent:
			keep(f.path, "元のファイルが在る")
			continue
		case ownerIsUnknown:
			keep(f.path, "元のファイルが在るか分からない")
			continue
		case ownerIsGone:
		}
		if f.src.history && !sel.GoneHistory {
			keep(f.path, "作り直せない履歴 (-gone-history を付けたときだけ選ぶ)")
			continue
		}
		if e, why := w.fileCandidate(kindGone, f.path, cut); why != "" {
			keep(f.path, why)
		} else {
			out = append(out, e)
		}
	}
	return out
}

// GonePlace は 1 つの置き場の集計。
type GonePlace struct {
	Place   string `json:"place"`
	History bool   `json:"history"` // 消すと作り直せないもの (編集の履歴・復旧用のファイル) を含む
	Count   int    `json:"count"`   // 元の場所を読み取れた件数
	Gone    int    `json:"gone"`    // 元のファイルが無い
	Old     int    `json:"old"`     // Gone のうち Days 日より古い (plan の候補になりうる)
	Unknown int    `json:"unknown"` // 元のファイルが在るか分からない
	Bytes   int64  `json:"bytes"`   // Old の大きさ
	Origins []Part `json:"origins"` // Old の元の場所 (今も在る一番近い dir) ごとの件数。多い順
}

// GoneReport は gone-sources の出力。
type GoneReport struct {
	Days   int         `json:"days"`
	Roots  []string    `json:"roots"` // 探した場所 (在るものだけ)
	Places []GonePlace `json:"places"`
	// Unreadable は読めなかったもの。中は数に入っていない (macOS が保護しているアプリのキャッシュの dir など)
	Unreadable []string `json:"unreadable"`
}

// goneSources は探す場所を全部歩き、元の場所を読み取れるものを置き場ごとに数える。何も動かさない。
func goneSources(ctx context.Context, d deps, days int) (GoneReport, error) {
	if days < 1 || days > maxDays {
		return GoneReport{}, stopf("日数は 1〜%d (days=%d)", maxDays, days)
	}
	roots, err := resolveGoneRoots(d)
	if err != nil {
		return GoneReport{}, err
	}
	rep := GoneReport{Days: days, Roots: []string{}, Places: []GonePlace{}, Unreadable: []string{}}
	unreadable := func(path string) { rep.Unreadable = append(rep.Unreadable, path) }
	cut := d.now().Add(-time.Duration(days) * 24 * time.Hour)
	places := map[string]*GonePlace{}
	origins := map[string]map[string]int{}
	for _, r := range roots {
		rep.Roots = append(rep.Roots, r.path)
		err := walkSources(ctx, r, r.path, func(f goneFile, de fs.DirEntry) {
			fi, err := de.Info()
			if err != nil {
				unreadable(f.path)
				return
			}
			if !fi.Mode().IsRegular() {
				return
			}
			g := places[f.src.place]
			if g == nil {
				g = &GonePlace{Place: f.src.place}
				places[g.Place], origins[g.Place] = g, map[string]int{}
			}
			g.Count++
			g.History = g.History || f.src.history
			switch sourceState(f.src) {
			case ownerIsPresent:
			case ownerIsUnknown:
				g.Unknown++
			case ownerIsGone:
				g.Gone++
				if fi.ModTime().Before(cut) {
					g.Old++
					g.Bytes += fi.Size()
					near, _ := nearestExisting(safefs.NormalizeSystemLinks(f.src.path))
					origins[g.Place][near]++
				}
			}
		}, unreadable)
		if err != nil {
			return GoneReport{}, stopf("%s を読めない: %v", r.path, err)
		}
	}
	for _, g := range places {
		g.Origins = topOf(origins[g.Place])
		rep.Places = append(rep.Places, *g)
	}
	sort.Slice(rep.Places, func(i, j int) bool {
		a, b := rep.Places[i], rep.Places[j]
		if a.Old != b.Old {
			return a.Old > b.Old
		}
		return a.Place < b.Place
	})
	return rep, nil
}
