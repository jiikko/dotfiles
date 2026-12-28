package tmpclean

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// luacName と percentName は、元のファイル src から付く名前 (記号を含まないパスだけに使う)。
func luacName(src string) string    { return strings.ReplaceAll(src, "/", "%2f") + "c" }
func percentName(src string) string { return strings.ReplaceAll(src, "/", "%") }

func (f *fixture) luac(src string, days int) string {
	f.t.Helper()
	return f.put(filepath.Join(f.cache, "nvim/luac", luacName(src)), []byte("x"), days)
}

func (f *fixture) undo(src string, days int) string {
	f.t.Helper()
	return f.put(filepath.Join(f.state, "nvim/undo", percentName(src)), []byte("x"), days)
}

func (f *fixture) pyc(prefix, src string, days int) string {
	f.t.Helper()
	return f.put(filepath.Join(prefix, strings.TrimSuffix(src, ".py")+".cpython-39.pyc"), []byte("x"), days)
}

// 名前は本物に付けさせて取った (nvim 0.12.5 の vim.uri_encode(p, "rfc2396")・undofile()・backupdir、Python 3.9 の cache_from_source)。
// swap だけは作った値 (undo と同じ付け方に .swp が付く)
func TestSourceOf(t *testing.T) {
	cache, state := goneRoot{path: "/h/.cache", cache: true}, goneRoot{path: "/h/.local/state"}
	for _, c := range []struct {
		root goneRoot
		path string
		want source
	}{
		{cache, "/h/.cache/nvim/luac/%2fprivate%2ftmp%2fx%2finit.luac", source{place: "/h/.cache/nvim/luac", path: "/private/tmp/x/init.luac"}},
		{
			cache, "/h/.cache/nvim/luac/%2fprivate%2ftmp%2fx%2fa%20b%2f%e6%97%a5%e6%9c%ac%e8%aa%9e.luac",
			source{place: "/h/.cache/nvim/luac", path: "/private/tmp/x/a b/日本語.luac"},
		},
		{cache, "/h/.cache/nvim/luac/%2fprivate%2ftmp%2fx%2f100%25%2fc%2b%2b%5b1%5d.luac", source{place: "/h/.cache/nvim/luac", path: "/private/tmp/x/100%/c++[1].luac"}},
		{cache, "/h/.cache/t/%2Fprivate%2Ftmp%2Fa.x", source{place: "/h/.cache/t", path: "/private/tmp/a.x"}},
		{
			state, "/h/.local/state/nvim/undo/%private%tmp%x%100%%c++[1].lua",
			source{place: "/h/.local/state/nvim/undo", path: "/private/tmp/x/100//c++[1].lua", parts: []string{"private", "tmp", "x", "100", "", "c++[1].lua"}, history: true},
		},
		{state, "/h/.local/state/nvim/swap/%private%tmp%a.txt.swp", source{place: "/h/.local/state/nvim/swap", path: "/private/tmp/a.txt.swp", parts: []string{"private", "tmp", "a.txt.swp"}, history: true}},
		{cache, "/h/.cache/p/private/tmp/x/mod.cpython-39.pyc", source{place: "/h/.cache/p", path: "/private/tmp/x/mod.py"}},
		{cache, "/h/.cache/p/private/tmp/x/pkg/__init__.cpython-39.opt-1.pyc", source{place: "/h/.cache/p", path: "/private/tmp/x/pkg/__init__.py"}},
		{state, "/h/.local/state/nvim/undo/%tmp%a.txt", source{place: "/h/.local/state/nvim/undo", path: "/tmp/a.txt", parts: []string{"tmp", "a.txt"}, history: true}},
		// 履歴かは、置き場の根と名前の形のどちらかで決まる
		{cache, "/h/.cache/vim/undo/%private%tmp%a.txt", source{place: "/h/.cache/vim/undo", path: "/private/tmp/a.txt", parts: []string{"private", "tmp", "a.txt"}, history: true}},
		{state, "/h/.local/state/s/%2fprivate%2ftmp%2fa.vim", source{place: "/h/.local/state/s", path: "/private/tmp/a.vim", history: true}},
		{state, "/h/.local/state/p/private/tmp/mod.cpython-39.pyc", source{place: "/h/.local/state/p", path: "/private/tmp/mod.py", history: true}},
	} {
		if got, ok := sourceOf(c.root, c.path); !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("sourceOf(%q) = %+v, %v\nwant %+v", c.path, got, ok, c.want)
		}
	}
	for _, path := range []string{
		"/h/.cache/x/init.lua",
		"/h/.cache/x/%e3%81%82.png",
		"/h/.cache/x/%20a%20b",
		"/h/.cache/x/%2fno-such-dir-at-root%2fa.luac",
		"/h/.cache/x/%no-such-dir-at-root%a.txt",
		"/h/.cache/x/%2fprivate",
		"/h/.cache/x/%2fprivate%2f",
		"/h/.cache/x/%private",
		"/h/.cache/x/%private%",
		"/h/.cache/x/%2f%2fprivate%2ftmp",
		"/h/.cache/x/%%private%tmp",
		"/h/.cache/x/%2fprivate%2ftmp%2f%zz",
		"/h/.cache/x/private/tmp/mod.pyc",
		"/h/.cache/x/private/tmp/__pycache__/mod.cpython-39.pyc",
		"/h/.cache/x/lib/python3.9/mod.cpython-39.pyc",
		// 根の直下 (置き場が根そのものになる) と、名前の続く隣の dir
		"/h/.cache/%2fprivate%2ftmp%2finit.luac",
		"/h/.cache/%private%tmp%a.txt",
		"/h/.cache2/x/%2fprivate%2ftmp%2finit.luac",
	} {
		if got, ok := sourceOf(cache, path); ok {
			t.Errorf("元の場所を持たない名前からパスを読んだ: %q → %+v", path, got)
		}
	}
}

func TestSourceState(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"a.lua", "noext", "100%/x.txt", "50%off.txt", "1%2%3.txt", "repo/f", "tree/deep/f"} {
		f.put(filepath.Join(f.src, p), nil, 30)
	}
	for link, target := range map[string]string{"dangling": "/no/such", "link": "tree", "off": "/Volumes/no-such/x"} {
		if err := os.Symlink(target, filepath.Join(f.src, link)); err != nil {
			t.Fatal(err)
		}
	}
	unreadable(t, filepath.Dir(f.put(filepath.Join(f.src, "locked/f"), nil, 30)), 0o000)
	percent := func(p string) source {
		s, ok := sourceOf(goneRoot{path: f.state}, filepath.Join(f.state, "undo", percentName(p)))
		if !ok {
			t.Fatalf("/ を %% に置き換えた名前を読めない: %s", p)
		}
		return s
	}
	in := func(p string) string { return filepath.Join(f.src, p) }
	external := externalVolumeRoots
	externalVolumeRoots = append([]string{in("volume") + "/"}, external...)
	t.Cleanup(func() { externalVolumeRoots = external })
	f.put(in("volume/disk/a.lua"), nil, 30)
	for name, c := range map[string]struct {
		s    source
		want ownerState
	}{
		"luac の元が在る":                     {source{path: in("a.luac")}, ownerIsPresent},
		"拡張子の無い元が在る":                     {source{path: in("noext.luac")}, ownerIsPresent},
		"backup の元が在る":                   {percent(in("a.lua~")), ownerIsPresent},
		"swap の元が在る":                     {percent(in("a.lua.swp")), ownerIsPresent},
		"dir の名前に .vim を足したセッション":        {source{path: in("repo.vim")}, ownerIsPresent},
		"dir の名前に branch も足したセッション":      {source{path: in("repo|main.vim")}, ownerIsPresent},
		"dir の名前に %% と branch を足したセッション": {percent(in("repo%%main.vim")), ownerIsUnknown},
		"% を含む dir の中に元が在る":              {percent(in("100%/x.txt")), ownerIsPresent},
		"% を含む名前の元が在る":                   {percent(in("50%off.txt")), ownerIsPresent},
		"% を含む名前の元の swap":                {percent(in("50%off.txt.swp")), ownerIsPresent},
		"% を 2 つ含む名前の元が在る":               {percent(in("1%2%3.txt")), ownerIsPresent},
		"切れた symlink":                    {source{path: in("dangling")}, ownerIsPresent},
		"切れた symlink の swap":             {percent(in("dangling.swp")), ownerIsPresent},
		"symlink の dir の先に元が在る":          {source{path: in("link/deep/f")}, ownerIsPresent},
		"元だけが無い":                         {source{path: in("zzz.luac")}, ownerIsGone},
		"元の dir ごと無い":                    {source{path: in("no/such/zzz.luac")}, ownerIsGone},
		"% の名前の元が無い":                     {percent(in("no/such/zzz.txt")), ownerIsGone},
		"/tmp の下で消えた":                    {source{path: "/tmp/" + filepath.Base(filepath.Dir(f.src)) + "-no-such/a.luac"}, ownerIsGone},
		"外れた外付けの volume":                 {source{path: "/Volumes/no-such/a.luac"}, ownerIsUnknown},
		"繋がっている外付けの volume には触らない":       {source{path: in("volume/disk/a.luac")}, ownerIsUnknown},
		"名前の無いバッファの swap (dir は在る)":      {percent(in("tree/deep.swp")), ownerIsPresent},
		"% の名前で、外れた外付けの volume":          {percent("/Volumes/no-such/a.txt"), ownerIsUnknown},
		"外付けを指していた symlink の下":           {source{path: in("off/a.luac")}, ownerIsUnknown},
		"symlink の dir の先で消えた":           {source{path: in("link/zzz.luac")}, ownerIsUnknown},
		"読めない dir の中":                    {source{path: in("locked/zzz.luac")}, ownerIsUnknown},
		"最初の要素しか在らない":                    {source{path: "/private/no-such/a.luac"}, ownerIsUnknown},
		"どう読んでも在るパスにならず、空の要素を含む名前":       {percent(in("no/%such.txt")), ownerIsUnknown},
	} {
		if got := sourceState(c.s); got != c.want {
			t.Errorf("%s: sourceState(%q) = %v, want %v", name, c.s.path, got, c.want)
		}
	}
}

func TestGoneMovesOnlyOldFilesWithoutSource(t *testing.T) {
	f := newFixture(t)
	python := filepath.Join(f.caches, "com.apple.python")
	kept := []string{
		f.luac(f.put(filepath.Join(f.src, "alive.lua"), nil, 30), 30),
		f.luac(filepath.Join(f.src, "gone/new.lua"), 6),
		f.pyc(python, f.put(filepath.Join(f.src, "alive.py"), nil, 30), 30),
		// 選んでいない置き場と、元の場所を持たない名前
		f.put(filepath.Join(f.cache, "other", luacName(filepath.Join(f.src, "gone/a.lua"))), nil, 30),
		f.put(filepath.Join(f.cache, "nvim/luac/sub", luacName(filepath.Join(f.src, "gone/a.lua"))), nil, 30),
		f.put(filepath.Join(f.cache, "nvim/luac/README"), nil, 30),
	}
	link := filepath.Join(f.cache, "nvim/luac", luacName(filepath.Join(f.src, "gone/link.lua")))
	if err := os.Symlink(kept[0], link); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, link, f.luac("/Volumes/no-such/a.lua", 30))
	old := f.luac(filepath.Join(f.src, "gone/old.lua"), 8)
	pkg1 := f.pyc(python, filepath.Join(f.src, "gone/p1/__init__.py"), 30)
	pkg2 := f.pyc(python, filepath.Join(f.src, "gone/p2/__init__.py"), 30)

	args := []string{"-gone-dir", filepath.Join(f.cache, "nvim/luac"), "-gone-dir", python}
	_, out, _ := f.runCLI(append([]string{"plan", "-kinds", kindGone, "-out", f.mkdir(filepath.Join(f.out, "counts"))}, args...)...)
	for _, want := range []string{
		"candidates.gone-source: 3\n", "kept (元のファイルが在る): 2\n", "kept (新しい): 1\n",
		"kept (通常のファイルでない): 1\n", "kept (元のファイルが在るか分からない): 1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plan に %q が無い\n%s", want, out)
		}
	}
	id, path := f.plan(kindGone, args...)
	if rc, out, errOut := f.apply(id, path); rc != exitOK {
		t.Fatalf("apply rc=%d\n%s\n%s", rc, out, errOut)
	}
	// 根から下の並びを保つ。点で始まる根の名前は点を落とす
	for p, rel := range map[string]string{
		old:  filepath.Join("cache/nvim/luac", filepath.Base(old)),
		pkg1: "Caches/" + strings.TrimPrefix(pkg1, f.caches+"/"),
		pkg2: "Caches/" + strings.TrimPrefix(pkg2, f.caches+"/"),
	} {
		if exists(p) || !f.trashed(kindGone, rel) {
			t.Errorf("元が消えた古いものが、ゴミ箱の gone-source/%s に移っていない: %s", rel, p)
		}
	}
	for _, p := range kept {
		if !exists(p) {
			t.Errorf("残すべきものを移した: %s", p)
		}
	}
}

func TestGoneHistoryOnlyWithFlag(t *testing.T) {
	f := newFixture(t)
	undo := f.undo(filepath.Join(f.src, "gone/a.txt"), 30)
	// undo を ~/.cache に置く設定
	cached := f.put(filepath.Join(f.cache, "vim/undo", percentName(filepath.Join(f.src, "gone/a.txt"))), nil, 30)
	dirs := []string{"-gone-dir", filepath.Dir(undo), "-gone-dir", filepath.Dir(cached)}
	_, out, _ := f.runCLI(append([]string{"plan", "-kinds", kindGone, "-out", f.out}, dirs...)...)
	for _, want := range []string{"candidates.gone-source: 0", "kept (作り直せない履歴 (-gone-history を付けたときだけ選ぶ)): 2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("-gone-history の無い plan に %q が無い\n%s", want, out)
		}
	}
	id, path := f.plan(kindGone, append(dirs, "-gone-history")...)
	if rc, out, errOut := f.apply(id, path); rc != exitOK {
		t.Fatalf("apply rc=%d\n%s\n%s", rc, out, errOut)
	}
	if exists(undo) || exists(cached) || !f.trashed(kindGone, "state/nvim/undo/"+filepath.Base(undo)) {
		t.Error("-gone-history の plan で履歴を移していない")
	}
}

func TestGonePlanStopsOnBadSelection(t *testing.T) {
	f := newFixture(t)
	place := filepath.Dir(f.luac(filepath.Join(f.src, "gone/a.lua"), 30))
	empty := f.mkdir(filepath.Join(f.cache, "empty"))
	link := filepath.Join(f.cache, "link")
	if err := os.Symlink(place, link); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Dir(f.put(filepath.Join(f.src, "x", luacName(filepath.Join(f.src, "gone/a.lua"))), nil, 30))
	beside := filepath.Dir(f.put(filepath.Join(f.cache+"2", "x", luacName(filepath.Join(f.src, "gone/a.lua"))), nil, 30))
	for _, c := range []struct {
		want string
		args []string // -kinds の後ろ
	}{
		{"-gone-dir) を 1 つ以上選ぶ", []string{kindGone}},
		{"根の下にない置き場", []string{kindGone, "-gone-dir", f.cache}},
		{"根の下にない置き場", []string{kindGone, "-gone-dir", outside}},
		{"根の下にない置き場", []string{kindGone, "-gone-dir", beside}},
		{"正規化した絶対パス", []string{kindGone, "-gone-dir", "nvim/luac"}},
		{"正規化した絶対パス", []string{kindGone, "-gone-dir", place + "/"}},
		{"正規化した絶対パス", []string{kindGone, "-gone-dir", place + "/../../../src/x"}},
		{"置き場が重複", []string{kindGone, "-gone-dir", place, "-gone-dir", place}},
		{"置き場を使えない", []string{kindGone, "-gone-dir", filepath.Join(f.cache, "no-such")}},
		{"置き場を使えない", []string{kindGone, "-gone-dir", link}},
		{"元の場所を読み取れるものが無い", []string{kindGone, "-gone-dir", empty}},
		{"元の場所を読み取れるものが無い", []string{kindGone, "-gone-dir", filepath.Dir(place)}},
		{"日数は 1〜3650", []string{kindGone, "-gone-dir", place, "-gone-days", "0"}},
		{"日数は 1〜3650", []string{kindGone, "-gone-dir", place, "-gone-days", "3651"}},
		{"gone-source があるときだけ", []string{kindTmpdir, "-gone-dir", place}},
		{"gone-source があるときだけ", []string{kindTmpdir, "-gone-days", "7"}},
		{"gone-source があるときだけ", []string{kindTmpdir, "-gone-days", "0"}},
		{"gone-source があるときだけ", []string{kindTmpdir, "-gone-history"}},
	} {
		rc, out, errOut := f.runCLI(append([]string{"plan", "-out", f.out, "-kinds"}, c.args...)...)
		if rc != exitStopped || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: 理由 %q で止まらない (rc=%d)\n%s\n%s", c.args, c.want, rc, out, errOut)
		}
	}
	f.d.strictRoots = true
	if rc, _, errOut := f.runCLI("gone-sources"); rc != exitStopped || !strings.Contains(errOut, "根が想定外") {
		t.Errorf("本番の根でないのに数えた: rc=%d\n%s", rc, errOut)
	}
}

func TestGoneKeptWhenSourceOrFileChanged(t *testing.T) {
	for name, c := range map[string]struct {
		// afterPlan は plan の後、beforeMove は apply が候補を作り直した後に起きること
		afterPlan, beforeMove func(f *fixture, src, p string)
		want                  string
	}{
		"plan の後に元のファイルが戻った":       {afterPlan: func(f *fixture, src, _ string) { f.put(src, nil, 30) }, want: "今は候補でない"},
		"移す直前に元のファイルが戻った":          {beforeMove: func(f *fixture, src, _ string) { f.put(src, nil, 30) }, want: "移す直前に元のファイルが戻った"},
		"plan の後に書き直された":           {afterPlan: func(f *fixture, _, p string) { f.age(p, 20) }, want: "plan の後に更新された"},
		"移す直前に書き直された":              {beforeMove: func(f *fixture, _, p string) { f.age(p, 20) }, want: "移す直前に更新された"},
		"plan の後に開かれた (編集中の swap)": {afterPlan: func(f *fixture, _, p string) { f.sys.open = append(f.sys.open, p) }, want: "今は候補でない"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			src := filepath.Join(f.src, "gone/a.lua")
			p := f.luac(src, 30)
			id, path := f.plan(kindGone, "-gone-dir", filepath.Dir(p))
			if c.afterPlan != nil {
				c.afterPlan(f, src, p)
			}
			if c.beforeMove != nil {
				f.d.beforeRecheck = func(string) { c.beforeMove(f, src, p) }
			}
			rc, out, errOut := f.apply(id, path)
			if rc != exitOK || !exists(p) || !strings.Contains(out, c.want) {
				t.Fatalf("移したか、理由が %q でない (rc=%d)\n%s\n%s", c.want, rc, out, errOut)
			}
		})
	}
}

func TestGoneGuardOnlyChosenPlaces(t *testing.T) {
	f := newFixture(t)
	src := filepath.Join(f.src, "gone/a.lua")
	ok := f.luac(src, 30)
	g := trashGuard(trashScope{gone: goneScope{filepath.Dir(ok): {path: f.cache, cache: true}}}, filepath.Join(f.trash, "tmpclean-x"),
		func(string, string) error { return nil })
	if err := g("trash", ok); err != nil {
		t.Errorf("選んだ置き場のものを拒否した: %v", err)
	}
	link := filepath.Join(filepath.Dir(ok), luacName(filepath.Join(f.src, "gone/link.lua")))
	if err := os.Symlink(ok, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Dir(ok),
		f.cache,
		link,
		f.mkdir(filepath.Join(filepath.Dir(ok), luacName(filepath.Join(f.src, "gone/dir.lua")))),
		f.put(filepath.Join(filepath.Dir(ok), "README"), nil, 30),
		f.put(filepath.Join(f.cache, "other", filepath.Base(ok)), nil, 30),
		f.put(filepath.Join(filepath.Dir(ok), "sub", filepath.Base(ok)), nil, 30),
		f.undo(src, 30),
	} {
		if err := g("trash", p); err == nil {
			t.Errorf("選んだ置き場の、元の場所を読み取れる通常のファイルでないものを通した: %s", p)
		}
	}
}

func TestGoneSourcesReport(t *testing.T) {
	f := newFixture(t)
	luac := f.luac(filepath.Join(f.src, "gone/a.lua"), 30)
	f.luac(filepath.Join(f.src, "gone/b.lua"), 30)
	f.luac(filepath.Join(f.src, "gone/new.lua"), 1)
	f.luac(f.put(filepath.Join(f.src, "alive.lua"), nil, 30), 30)
	f.luac("/Volumes/no-such/a.lua", 30)
	f.put(filepath.Join(f.cache, "nvim/luac/README"), nil, 30)
	if err := os.Symlink(luac, filepath.Join(filepath.Dir(luac), luacName(filepath.Join(f.src, "gone/link.lua")))); err != nil {
		t.Fatal(err)
	}
	undo := f.undo(filepath.Join(f.src, "gone/a.txt"), 30)
	protected := f.mkdir(filepath.Join(f.caches, "protected"))
	unreadable(t, protected, 0o000)
	// 一覧は読めて辿れない dir の中のものは、無いものにせず挙げる
	locked := f.put(filepath.Join(f.cache, "locked", luacName(filepath.Join(f.src, "gone/c.lua"))), nil, 30)
	unreadable(t, filepath.Dir(locked), 0o400)

	rc, out, errOut := f.runCLI("gone-sources", "-json")
	var got GoneReport
	if err := json.Unmarshal([]byte(out), &got); rc != exitOK || err != nil {
		t.Fatalf("rc=%d err=%v\n%s\n%s", rc, err, out, errOut)
	}
	origins := func(n int) []Part { return []Part{{Name: f.src, Count: n}} }
	want := GoneReport{
		Days:  7,
		Roots: []string{f.cache, f.caches, f.state},
		Places: []GonePlace{
			{Place: filepath.Dir(luac), Count: 5, Gone: 3, Old: 2, Unknown: 1, Bytes: 2, Origins: origins(2)},
			{Place: filepath.Dir(undo), History: true, Count: 1, Gone: 1, Old: 1, Bytes: 1, Origins: origins(1)},
		},
		Unreadable: []string{locked, protected},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	_, text, _ := f.runCLI("gone-sources")
	for _, s := range []string{"cache    " + filepath.Dir(luac), "history  " + filepath.Dir(undo), "unreadable: 2", "読めない: " + protected} {
		if !strings.Contains(text, s) {
			t.Errorf("表に %q が無い\n%s", s, text)
		}
	}
}

// 根か選んだ置き場を読めなければ、0 件にせず止める。根が無いだけなら数えない
func TestGoneStopsWhenUnreadable(t *testing.T) {
	for _, mode := range unreadableModes {
		t.Run(fmt.Sprintf("%o", mode), func(t *testing.T) {
			f := newFixture(t)
			place := filepath.Dir(f.luac(filepath.Join(f.src, "gone/a.lua"), 30))
			unreadable(t, place, mode)
			if rc, out, errOut := f.runCLI("plan", "-kinds", kindGone, "-gone-dir", place, "-out", f.out); rc != exitStopped || !strings.Contains(errOut, "置き場を読めない") {
				t.Errorf("読めない置き場で止まらない: rc=%d\n%s\n%s", rc, out, errOut)
			}
			unreadable(t, f.state, mode)
			if rc, out, errOut := f.runCLI("gone-sources"); rc != exitStopped || !strings.Contains(errOut, f.state+" を読めない") {
				t.Errorf("読めない根で止まらない: rc=%d\n%s\n%s", rc, out, errOut)
			}
		})
	}
	f := newFixture(t)
	if err := os.Remove(f.state); err != nil {
		t.Fatal(err)
	}
	if rc, out, errOut := f.runCLI("gone-sources"); rc != exitOK || strings.Contains(out, f.state) {
		t.Errorf("根が 1 つ無いだけで止まった: rc=%d\n%s\n%s", rc, out, errOut)
	}
	if err := os.Symlink(f.src, f.state); err != nil {
		t.Fatal(err)
	}
	if rc, _, errOut := f.runCLI("gone-sources"); rc != exitStopped || !strings.Contains(errOut, "根を使えない") {
		t.Errorf("symlink の根で止まらない: rc=%d\n%s", rc, errOut)
	}
}
