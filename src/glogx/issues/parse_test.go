package issues

import (
	"glogx/internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// fixture は状態ディレクトリつきの issue ディレクトリを作って返す。
func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "030-feat-new-thing.md", "028-refactor-box-args.md",
		"resource-leaks-2025-12-25.md", // 番号なしの issue (末尾に並ぶ)
		"README.md")                    // issue ではない付随ファイル (除外される)
	mkFiles(t, filepath.Join(dir, "pending"), "004-docs-later.md")
	mkFiles(t, filepath.Join(dir, "done"), "001-feat-old.md", "002-bug-fixed.md")
	mkFiles(t, filepath.Join(dir, "mid-long-term"), "003-research-horizon.md")
	return dir
}

func TestScanReadsStatusFromDirectory(t *testing.T) {
	issues, warns := Scan([]string{fixture(t)})
	if len(warns) != 0 {
		t.Fatalf("想定外の警告: %q", warns)
	}
	got := make(map[string]Status, len(issues))
	for _, iss := range issues {
		got[filepath.Base(iss.Rel)] = iss.Status
	}
	want := map[string]Status{
		"030-feat-new-thing.md":        StatusOpen,
		"028-refactor-box-args.md":     StatusOpen,
		"resource-leaks-2025-12-25.md": StatusOpen,
		"004-docs-later.md":            StatusPending,
		"001-feat-old.md":              StatusDone,
		"002-bug-fixed.md":             StatusDone,
		"003-research-horizon.md":      StatusUnknown, // 未知のサブディレクトリは状態へ写像しない
	}
	if _, ok := got["README.md"]; ok {
		t.Fatal("README.md を issue として拾ってしまった")
	}
	if len(got) != len(want) {
		t.Fatalf("件数が違う: got %d want %d (%v)", len(got), len(want), got)
	}
	for name, st := range want {
		if got[name] != st {
			t.Fatalf("%s の状態: want %v got %v", name, st, got[name])
		}
	}
}

func TestScanKeepsUnknownSubdirNameAsGroup(t *testing.T) {
	issues, _ := Scan([]string{fixture(t)})
	for _, iss := range issues {
		if filepath.Base(iss.Rel) == "003-research-horizon.md" {
			if iss.Group != "mid-long-term" {
				t.Fatalf("未知サブディレクトリ名が残っていない: %q", iss.Group)
			}
			return
		}
	}
	t.Fatal("mid-long-term のファイルが拾えていない")
}

func TestNewIssueParsesNamingSchemes(t *testing.T) {
	cases := []struct {
		name     string
		number   string
		category string
		slug     string
	}{
		{"028-refactor-glogx-box.md", "028", "refactor", "glogx-box"},
		{"014-research-keyboard-2026-07-12.md", "014", "research", "keyboard-2026-07-12"},
		{"042-videoviewmodel-proxy-properties.md", "042", "videoviewmodel", "proxy-properties"},
		{"UI-005-remove-memo.md", "005", "ui", "remove-memo"}, // 第 2 の ID スキーム
		{"PERF-003-thumbnail.md", "003", "perf", "thumbnail"}, // 同上
		{"083-handover.md", "083", "", "handover"},            // 単一トークン = カテゴリ扱いしない
		{"README.md", "", "", "README"},                       // 非 issue ファイル
		// 番号なしのファイルはカテゴリを取らない (先頭語をタブにすると意味のないタブが増える)
		{"resource-leaks-2025-12-25.md", "", "", "resource-leaks-2025-12-25"},
	}
	for _, c := range cases {
		iss := newIssue("/d", c.name)
		if iss.Number != c.number || iss.Category != c.category || iss.Slug != c.slug {
			t.Fatalf("%s: got (%q,%q,%q) want (%q,%q,%q)",
				c.name, iss.Number, iss.Category, iss.Slug, c.number, c.category, c.slug)
		}
	}
}

func TestSortIssuesNumberDescendingNumberlessLast(t *testing.T) {
	issues, _ := Scan([]string{fixture(t)})
	order := make([]string, 0, len(issues))
	for _, iss := range issues {
		order = append(order, filepath.Base(iss.Rel))
	}
	if order[0] != "030-feat-new-thing.md" || order[1] != "028-refactor-box-args.md" {
		t.Fatalf("番号の降順になっていない: %q", order)
	}
	if order[len(order)-1] != "resource-leaks-2025-12-25.md" {
		t.Fatalf("番号なしが末尾でない: %q", order)
	}
}

func TestTabsDerivedFromFilenamesAndMinorityMerged(t *testing.T) {
	issues, _ := Scan([]string{fixture(t)})
	// fixture のカテゴリ: feat 2, refactor 1, docs 1, bug 1, research 1, (なし) 1 = 番号なし
	// human は fixture に無いが、0 件でも先頭に席がある (HumanTab の契約)
	tabs := Tabs(issues, TabMinCount)
	if len(tabs) != 3 || tabs[0].Name != HumanTab || tabs[0].Count != 0 {
		t.Fatalf("human タブが先頭に無い: %+v", tabs)
	}
	if tabs[1].Name != "feat" || tabs[1].Count != 2 {
		t.Fatalf("タブの組み立てが想定と違う: %+v", tabs)
	}
	if tabs[2].Name != OtherTab || tabs[2].Count != 5 {
		t.Fatalf("少数派が other に寄っていない: %+v", tabs)
	}
	// minCount=1 なら全カテゴリが独立タブになる (+ human の席)
	if all := Tabs(issues, 1); len(all) != 7 {
		t.Fatalf("minCount=1 でタブ数が想定と違う: %+v", all)
	}
}

func TestFilterByTabAndDone(t *testing.T) {
	issues, _ := Scan([]string{fixture(t)})
	// 既定 (FilterOpen) は open だけ。pending / done は伏せる
	open := Filter(issues, "", FilterOpen)
	for _, iss := range open {
		if iss.Status == StatusDone || iss.Status == StatusPending {
			t.Fatalf("既定で %s が混ざっている: %s", iss.Status, iss.Rel)
		}
	}
	if len(Filter(issues, "", FilterAll)) != len(issues) {
		t.Fatal("FilterAll で全件出ていない")
	}
	// feat タブ (done を含めると 2 件)
	if got := Filter(issues, "feat", FilterAll); len(got) != 2 {
		t.Fatalf("feat タブの件数が違う: %d", len(got))
	}
	// other タブはカテゴリ無し + 独立タブを持たないカテゴリ
	other := Filter(issues, OtherTab, FilterAll)
	for _, iss := range other {
		if iss.Category == "feat" {
			t.Fatalf("独立タブを持つカテゴリが other に混ざった: %s", iss.Rel)
		}
	}
	if len(other) != 5 {
		t.Fatalf("other の件数が違う: %d (%v)", len(other), other)
	}
}

func TestTabsAndFilterKeepLiteralOtherCategoryInOneTab(t *testing.T) {
	// カテゴリ語は任意なので、寄せ先と同綴りの "other" が実在しうる。同名タブが 2 つ並ぶと
	// tabIdx の指す先が曖昧になり、Filter がどちらでも同じ判定を通るので片方が必ず空になる。
	// さらに own から除かないと、そのカテゴリの issue がどのタブにも出ない (行が消える)。
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "010-other-misc-one.md", "009-other-misc-two.md",
		"008-feat-a.md", "007-feat-b.md", "006-perf-solo.md")
	list, _ := Scan([]string{dir})

	tabs := Tabs(list, TabMinCount)
	seen := 0
	for _, t := range tabs {
		if t.Name == OtherTab {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("other タブが %d 個ある: %+v", seen, tabs)
	}
	// other = 実カテゴリ other 2 件 + 少数派 perf 1 件
	if i := indexOfTab(tabs, OtherTab); tabs[i].Count != 3 {
		t.Fatalf("other の件数が合算されていない: %+v", tabs)
	}
	got := Filter(list, OtherTab, FilterAll)
	if len(got) != 3 {
		t.Fatalf("other タブの行数が件数と合わない: %d (%+v)", len(got), got)
	}
	// 全 issue がどこかのタブに出る (どこにも出ない行を作らない)
	total := 0
	for _, tb := range tabs {
		total += len(Filter(list, tb.Name, FilterAll))
	}
	if total != len(list) {
		t.Fatalf("タブの合計 %d が全件 %d と合わない", total, len(list))
	}
}

func TestConflictsIgnoresNonStatusSubgroupDirs(t *testing.T) {
	// 状態でないサブディレクトリ (プロダクト名・時間軸) は別の名前空間。同名ファイルがあっても
	// 二重化ではないので警告しない (誤警告を出すと本物の警告が信じられなくなる)。
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, filepath.Join(dir, "ubipay"), "001-fix-a.md")
	mkFiles(t, filepath.Join(dir, "ubiregi"), "001-fix-a.md")
	if _, warns := Scan([]string{dir}); len(warns) != 0 {
		t.Fatalf("サブグループ間の同名ファイルで警告が出た: %q", warns)
	}
}

func TestConflictsWarnsWhenSubgroupAndStatusDirShareName(t *testing.T) {
	// 🚨 回帰防止: サブグループを「状態でないから」と数える前に除くと、プロダクト別
	// ディレクトリで運用している repo の done 移動 (この警告が存在する唯一の理由) を黙らせる。
	// 片方でも状態を持つ配置にあるなら二重化として警告する。
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, filepath.Join(dir, "ubipay"), "001-fix-a.md")
	mkFiles(t, filepath.Join(dir, "done"), "001-fix-a.md")
	_, warns := Scan([]string{dir})
	if len(warns) != 1 {
		t.Fatalf("サブグループと done/ の二重化を警告しない: %q", warns)
	}
	for _, want := range []string{"ubipay/001-fix-a.md", "done/001-fix-a.md"} {
		if !strings.Contains(warns[0], want) {
			t.Fatalf("警告に %q が含まれない: %q", want, warns[0])
		}
	}
}

func TestIdentIncludesUpperIDPrefix(t *testing.T) {
	// 番号だけをコピーすると 005-*.md とも読める曖昧な参照になる (両スキームが同居する repo)
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "UI-005-remove-memo.md", "030-feat-new.md", "resource-leaks.md")
	list, _ := Scan([]string{dir})
	got := make(map[string]string, len(list))
	for _, iss := range list {
		got[filepath.Base(iss.Rel)] = iss.Ident()
	}
	for name, want := range map[string]string{
		"UI-005-remove-memo.md": "UI-005",
		"030-feat-new.md":       "030",
		"resource-leaks.md":     "",
	} {
		if got[name] != want {
			t.Fatalf("%s の Ident が %q (want %q)", name, got[name], want)
		}
	}
	// 数値ソートキーとしての Number は番号だけを保つ
	for _, iss := range list {
		if iss.Prefix != "" && iss.Number != "005" {
			t.Fatalf("upperID の Number が番号だけになっていない: %q", iss.Number)
		}
	}
}

func TestConflictsDetectsSameNameInTwoStatusDirs(t *testing.T) {
	// 並行セッションの git mv + pathspec commit で起きる二重化を検出できること
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "028-refactor-box.md")
	mkFiles(t, filepath.Join(dir, "done"), "028-refactor-box.md")
	_, warns := Scan([]string{dir})
	if len(warns) != 1 {
		t.Fatalf("二重化を検出できていない: %q", warns)
	}
	if !strings.Contains(warns[0], "028-refactor-box.md") {
		t.Fatalf("警告に対象ファイル名が入っていない: %q", warns[0])
	}
}

func TestLoadMetaReadsTitleAndFrontMatter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "005-feat-x.md")
	body := "---\nstatus: ongoing\n---\n# 005 feat: タイトル\n\n- [x] 済み\n- [ ] 未\n- [ ] 未\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	iss := newIssue(dir, "005-feat-x.md")
	if err := iss.LoadMeta(); err != nil {
		t.Fatal(err)
	}
	if iss.Title != "005 feat: タイトル" {
		t.Fatalf("H1 が取れていない: %q", iss.Title)
	}
	if iss.Declared != "ongoing" {
		t.Fatalf("front matter の status が取れていない: %q", iss.Declared)
	}
	// 2 回目は読み直さない (状態が壊れない)
	if err := iss.LoadMeta(); err != nil || iss.Title != "005 feat: タイトル" {
		t.Fatalf("再呼び出しで壊れた: err=%v title=%q", err, iss.Title)
	}
}

// LoadMeta が H1 で**読むのをやめている**ことを主張する。
//
// なぜ scanner のトークン上限を観測点にするか: 「H1 の後ろに壊れた内容を置いて読まずに
// 済んでいることを見る」だけでは vacuous になる — h1Re はゴミバイトでエラーにならないので、
// EOF まで読んでも外から見える差が出ず、打ち切りを外しても green のままになる。時間で
// 測るのは flaky。LoadMeta は sc.Buffer の上限 (loadMetaMaxLine) を張って sc.Err() を返すので、
// **H1 の後ろに改行なしの 2MB の 1 行**を置けば「EOF まで読む実装は
// bufio.Scanner: token too long を返す / 打ち切る実装はその行に到達しない」で決定論的に分かれる。
func TestLoadMetaStopsAtH1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "099-feat-probe.md")
	// 🚨 上限は loadMetaMaxLine から組む。リテラル (2MB 等) で書くと、上限を上げた変更で
	// このテストが無言で恒真になる (R3 レビューで実証済み)
	huge := strings.Repeat("x", loadMetaMaxLine+1)
	body := "---\nstatus: open\n---\n# 099 feat: probe\n" + huge
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	iss := newIssue(dir, "099-feat-probe.md")
	err := iss.LoadMeta()
	if err != nil {
		t.Fatalf("H1 の先を読んでいる (打ち切りが効いていない): %v", err)
	}
	if iss.Title != "099 feat: probe" {
		t.Fatalf("H1 が取れていない: %q", iss.Title)
	}
	if iss.Declared != "open" {
		t.Fatalf("front matter の status を取り落とした: %q", iss.Declared)
	}
}

// H1 がファイルの深い位置にあっても取れること (打ち切りに行数上限を設けていないこと)。
//
// 🚨 「行数上限は設けない」は明示的な決定。実データに H1 が 239 行目にある
// issue が存在し (別 repo の 559 行のファイル)、上限を入れるとそのタイトルが無言で消える。
// 決定を守るテストが無いと、後から「先頭 N 行だけ読む」最適化で静かに壊れる
// (R3 レビューで上限 5 行の変異が全 green だったため追加)。
func TestLoadMetaFindsH1DeepInFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "097-feat-deep.md")
	var b strings.Builder
	b.WriteString("---\nstatus: open\n---\n")
	for range 300 {
		b.WriteString("前置きの本文行\n")
	}
	b.WriteString("# 097 feat: 深い位置の H1\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	iss := newIssue(dir, "097-feat-deep.md")
	if err := iss.LoadMeta(); err != nil {
		t.Fatal(err)
	}
	if iss.Title != "097 feat: 深い位置の H1" {
		t.Fatalf("深い位置の H1 を取れていない (行数上限が入った?): %q", iss.Title)
	}
	if iss.Declared != "open" {
		t.Fatalf("front matter の status を取り落とした: %q", iss.Declared)
	}
}

// H1 が無いファイルは打ち切り条件が成立しないので EOF まで読む (意図した挙動)。
// front matter だけは取れること。
func TestLoadMetaWithoutH1StillReadsFrontMatter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "098-feat-noh1.md")
	body := "---\nstatus: pending\n---\n本文だけで H1 が無い\n\n## 見出し 2 は H1 ではない\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	iss := newIssue(dir, "098-feat-noh1.md")
	if err := iss.LoadMeta(); err != nil {
		t.Fatal(err)
	}
	if iss.Title != "" {
		t.Fatalf("H1 が無いのにタイトルが付いた: %q", iss.Title)
	}
	if iss.Declared != "pending" {
		t.Fatalf("front matter の status が取れていない: %q", iss.Declared)
	}
}

func TestStatusLabelShowsContradictionInsteadOfMerging(t *testing.T) {
	iss := &Issue{Status: StatusDone, Declared: "ongoing"}
	label := iss.StatusLabel()
	if !strings.Contains(label, "done") || !strings.Contains(label, "ongoing") {
		t.Fatalf("矛盾が両方表示されていない: %q", label)
	}
	// 宣言とパスが一致していれば 1 つだけ
	if got := (&Issue{Status: StatusDone, Declared: "Done"}).StatusLabel(); got != "done" {
		t.Fatalf("一致時に余計な表示が出た: %q", got)
	}
	if got := (&Issue{Status: StatusOpen}).StatusLabel(); got != "open" {
		t.Fatalf("宣言なしの表示が違う: %q", got)
	}
}

func TestDisplayFallsBackToSlug(t *testing.T) {
	iss := newIssue("/d", "028-refactor-box-args.md")
	if got := iss.Display(); got != "box args" {
		t.Fatalf("スラッグ由来の表示が想定と違う: %q", got)
	}
	// H1 が番号で始まるときは番号を落とす (番号は一覧の別の列に出るため)
	iss.Title = "028 refactor: 引数の整理"
	if got := iss.Display(); got != "refactor: 引数の整理" {
		t.Fatalf("H1 の先頭番号が落ちていない: %q", got)
	}
	iss.Title = "引数の整理"
	if got := iss.Display(); got != "引数の整理" {
		t.Fatalf("番号で始まらない H1 を削ってしまった: %q", got)
	}
}

// epic/<name>/ の 2 段は open の issue (Group = <name>)。group 内 next は claim として残し、
// done/pending は規約外の迷子として Unknown のまま見せる。epic/ 直下も Unknown。
func TestScanReadsEpicSubdirsAsGroupMembers(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "001-feat-a.md")
	mkFiles(t, filepath.Join(dir, "epic", "google-drive"), "README.md", "393-feat-gd-phase3.md", "casa-assessment.md")
	mkFiles(t, filepath.Join(dir, "epic", "google-drive", "next"), "394-feat-gd-claim.md")
	mkFiles(t, filepath.Join(dir, "epic", "google-drive", "done"), "395-feat-gd-finished.md")
	mkFiles(t, filepath.Join(dir, "epic", "google-drive", "pending"), "396-feat-gd-held.md")
	// 綴りの揺れは状態へ写さない (EpicChildStatus)。ただし迷子として一覧には出す (消さない)
	mkFiles(t, filepath.Join(dir, "epic", "google-drive", "closed"), "397-feat-gd-unknown-dir.md")
	mkFiles(t, filepath.Join(dir, "epic", "cloud"), "700-design-backend.md")
	mkFiles(t, filepath.Join(dir, "epic"), "999-bug-lost.md")
	got, warns := Scan([]string{dir})
	if len(warns) != 0 {
		t.Fatalf("想定外の警告: %q", warns)
	}
	type want struct {
		status Status
		group  string
		kind   GroupKind
		key    string
	}
	wants := map[string]want{
		"001-feat-a.md": {StatusOpen, "", GroupNone, ""},
		"epic/google-drive/393-feat-gd-phase3.md":             {StatusOpen, "google-drive", GroupEpic, filepath.Join(dir, "epic", "google-drive")},
		"epic/google-drive/casa-assessment.md":                {StatusOpen, "google-drive", GroupEpic, filepath.Join(dir, "epic", "google-drive")},
		"epic/google-drive/next/394-feat-gd-claim.md":         {StatusNext, "google-drive", GroupEpic, filepath.Join(dir, "epic", "google-drive")},
		"epic/google-drive/done/395-feat-gd-finished.md":      {StatusDone, "google-drive", GroupEpic, filepath.Join(dir, "epic", "google-drive")},
		"epic/google-drive/pending/396-feat-gd-held.md":       {StatusPending, "google-drive", GroupEpic, filepath.Join(dir, "epic", "google-drive")},
		"epic/google-drive/closed/397-feat-gd-unknown-dir.md": {StatusUnknown, filepath.Join("google-drive", "closed"), GroupUnknown, filepath.Join(dir, "epic", "google-drive")},
		"epic/cloud/700-design-backend.md":                    {StatusOpen, "cloud", GroupEpic, filepath.Join(dir, "epic", "cloud")},
		"epic/999-bug-lost.md":                                {StatusUnknown, "epic", GroupUnknown, ""},
	}
	if len(got) != len(wants) {
		names := make([]string, 0, len(got))
		for _, iss := range got {
			names = append(names, iss.Rel)
		}
		t.Fatalf("件数が違う: got %d want %d (%q)", len(got), len(wants), names)
	}
	for _, iss := range got {
		w, ok := wants[filepath.ToSlash(iss.Rel)]
		if !ok {
			t.Fatalf("想定外の issue: %q", iss.Rel)
		}
		if iss.Status != w.status || iss.Group != w.group || iss.GroupKind != w.kind || iss.GroupKey != w.key {
			t.Errorf("%s: status=%v group=%q kind=%v key=%q, want status=%v group=%q kind=%v key=%q", iss.Rel, iss.Status, iss.Group, iss.GroupKind, iss.GroupKey, w.status, w.group, w.kind, w.key)
		}
	}
}

func TestScanAcceptsSkipDirNameAsEpicGroup(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, filepath.Join(dir, EpicDirName, "build"), "710-feat-build.md")

	got, _ := Scan([]string{dir})
	if len(got) != 1 || got[0].Rel != filepath.Join(EpicDirName, "build", "710-feat-build.md") {
		t.Fatalf("skipDirs と同名の Epic group が走査されない: %+v", got)
	}
}

func TestScanExcludesMetaFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "README.md", "INDEX.md", "TEMPLATE.md", "001-feat-a.md")
	mkFiles(t, filepath.Join(dir, "done"), "readme.md", "002-feat-b.md")
	issues, _ := Scan([]string{dir})
	if len(issues) != 2 {
		names := make([]string, 0, len(issues))
		for _, iss := range issues {
			names = append(names, iss.Rel)
		}
		t.Fatalf("付随ファイルを除外できていない: %q", names)
	}
}

func TestScanRealRepoIssuesDirIfPresent(t *testing.T) {
	// 実データでの smoke test (この repo の issues/)。内容に依存する断定はしない
	dir := filepath.Join("..", "..", "..", "issues") // outside-ref: allow 件数と拡張子だけを見る smoke で、issue を足す push のたびに glogx の CI を起こすほどの検査ではない
	if _, err := os.Stat(dir); err != nil {
		testenv.SkipEnv(t, "issues/ が無い")
	}
	issues, warns := Scan([]string{dir})
	if len(issues) < 10 {
		t.Fatalf("実 repo の走査結果が少なすぎる: %d 件", len(issues))
	}
	for _, w := range warns {
		t.Logf("警告: %s", w)
	}
	for _, iss := range issues {
		if !isMarkdown(iss.Path) {
			t.Fatalf(".md 以外を拾った: %s", iss.Path)
		}
		if iss.Status == StatusUnknown {
			t.Logf("未知サブディレクトリ: %s (group=%s)", iss.Rel, iss.Group)
		}
	}
	t.Logf("タブ: %+v", Tabs(issues, TabMinCount))
}

func TestNextNumberUsesMaxAcrossAllStatusDirs(t *testing.T) {
	// 状態ディレクトリを見落とすと番号を再利用する (README の採番コマンドの失敗モード)。
	// done/ や未知サブディレクトリに最大番号があっても拾うことを固定する。
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "003-feat-a.md")
	mkFiles(t, filepath.Join(dir, "pending"), "015-feat-b.md")
	mkFiles(t, filepath.Join(dir, "done"), "028-refactor-c.md")
	mkFiles(t, filepath.Join(dir, "mid-long-term"), "031-research-d.md")
	list, _ := Scan([]string{dir})
	if got := NextNumber(list); got != "032" {
		t.Fatalf("次番号が想定と違う: %q (want 032)", got)
	}
	// 番号付きが 1 つも無ければ 001
	if got := NextNumber([]*Issue{{Slug: "no-number"}}); got != "001" {
		t.Fatalf("番号なしのみのときの次番号: %q (want 001)", got)
	}
	// 桁数は観測した最大桁に合わせる
	if got := NextNumber([]*Issue{{Number: "0042"}}); got != "0043" {
		t.Fatalf("4 桁運用の次番号: %q (want 0043)", got)
	}
}

func TestReferenceAndPathFrom(t *testing.T) {
	iss := &Issue{
		Path: "/repo/issues/pending/028-refactor-box.md", Dir: "/repo/issues",
		Rel: "pending/028-refactor-box.md", Number: "028", Category: "refactor", Slug: "box",
		Title: "028 refactor: 引数の整理",
	}
	// 番号が先頭 (rename も move も生き残る唯一安定した参照形式)、パスは repo 相対
	want := "issue 028 refactor: 引数の整理 (issues/pending/028-refactor-box.md)"
	if got := iss.Reference("/repo"); got != want {
		t.Fatalf("参照が想定と違う:\n got  %q\n want %q", got, want)
	}
	// root 不明なら絶対パスのまま
	if got := iss.PathFrom(""); got != iss.Path {
		t.Fatalf("root 空のときのパス: %q", got)
	}
	// 番号なしは "issue " を付けない
	noNum := &Issue{Path: "/repo/issues/x.md", Rel: "x.md", Slug: "resource-leaks"}
	if got := noNum.Reference("/repo"); got != "resource leaks (issues/x.md)" {
		t.Fatalf("番号なしの参照: %q", got)
	}
}

// human タブは件数に依らず常に先頭に居る。人間待ちのタスクは件数が少ないうちに minCount で
// other へ沈むと見落とすため (見落とすのは、まさに件数が少ない = 忘れやすい局面)。
func TestTabsPinHumanFirstRegardlessOfCount(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	// human は 1 件だけ = TabMinCount(2) 未満。feat は 2 件で独立タブになる
	mkFiles(t, dir, "010-human-verify-thing.md", "009-feat-a.md", "008-feat-b.md", "007-docs-solo.md")
	list, _ := Scan([]string{dir})

	tabs := Tabs(list, TabMinCount)
	if tabs[0].Name != HumanTab || tabs[0].Count != 1 {
		t.Fatalf("1 件の human が other へ沈んだ / 先頭でない: %+v", tabs)
	}
	// other に二重計上されていない (human は count から抜いてから寄せ集めを数える)
	for _, tb := range tabs[1:] {
		if tb.Name == HumanTab {
			t.Fatalf("human タブが 2 つある: %+v", tabs)
		}
		if tb.Name == OtherTab && tb.Count != 1 { // docs 1 件だけが other へ
			t.Fatalf("other の件数に human が混ざっている: %+v", tabs)
		}
	}
	// human タブを選ぶと human の issue だけが出る (other へ落ちていない証跡)
	if got := Filter(list, HumanTab, FilterAll); len(got) != 1 || got[0].Category != HumanTab {
		t.Fatalf("human タブの中身が違う: %+v", got)
	}
	// 0 件でも席は残る
	root2 := t.TempDir()
	dir2 := filepath.Join(root2, "issues")
	mkFiles(t, dir2, "001-feat-a.md", "002-feat-b.md")
	only, _ := Scan([]string{dir2})
	if t2 := Tabs(only, TabMinCount); t2[0].Name != HumanTab || t2[0].Count != 0 {
		t.Fatalf("human 0 件で席が消えた: %+v", t2)
	}
}

// 段階の名前は往復すること。
//
// 🚨 名前は保存形式そのもの。ParseStatusFilter が引けない段階は ok=false で既定 (open) へ落ち、
// 「開き直したら伏せていたはずの段階に戻っている」という、原因が保存形式だと気づけない形で出る。
func TestStatusFilterNameRoundTrip(t *testing.T) {
	// 名前そのものを literal で固定する (production の String() から作ると自己言及になる)
	for _, tc := range []struct {
		name string
		want StatusFilter
	}{
		{"open", FilterOpen},
		{"pending", FilterPending},
		{"all", FilterAll},
	} {
		got, ok := ParseStatusFilter(tc.name)
		if !ok || got != tc.want {
			t.Errorf("ParseStatusFilter(%q) = (%v, %v) (期待 (%v, true))", tc.name, got, ok, tc.want)
		}
		if s := tc.want.String(); s != tc.name {
			t.Errorf("%v.String() = %q (期待 %q)", tc.want, s, tc.name)
		}
	}
}

// 🚨 **全段階**が引けること。段階を増やしたとき、String() 側は default 無しの switch なので
// exhaustive linter が強制するが、ParseStatusFilter 側は強制されない。ここで範囲を走ることで
// 「String() には足したが引く側に足し忘れた」を検出する。
func TestStatusFilterEveryStageIsParseable(t *testing.T) {
	n := 0
	for f := FilterOpen; f <= FilterAll; f++ {
		got, ok := ParseStatusFilter(f.String())
		if !ok {
			t.Errorf("段階 %d (%q) を引けない (String() には在るが引く側に無い)", f, f.String())
			continue
		}
		if got != f {
			t.Errorf("段階 %d (%q) が %d として引かれた", f, f.String(), got)
		}
		n++
	}
	// 走査対象 0 件を緑にしない (範囲の書き方が壊れたら赤にする)
	if n < 3 {
		t.Fatalf("段階を %d 件しか走査していない (範囲が壊れている)", n)
	}
}

// 未知の名前は既定 (open) + ok=false へ倒す (見えすぎるより見えなさすぎる方を選ぶ契約)。
func TestStatusFilterUnknownNameFallsBackToOpen(t *testing.T) {
	got, ok := ParseStatusFilter("no-such-stage")
	if ok {
		t.Error("未知の名前を受理した")
	}
	if got != FilterOpen {
		t.Errorf("未知の名前が %v へ落ちた (期待 FilterOpen)", got)
	}
}

// TestFilterExemptsEpicChildrenFromStatusFilter は「global の done/pending は既定で伏せる」を
// 保ったまま、epic group の子だけが状態フィルタの対象外になることを固定する。
func TestFilterExemptsEpicChildrenFromStatusFilter(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	mkFiles(t, dir, "001-feat-open.md")
	mkFiles(t, filepath.Join(dir, "done"), "002-feat-global-done.md")
	mkFiles(t, filepath.Join(dir, "pending"), "003-feat-global-held.md")
	mkFiles(t, filepath.Join(dir, "epic", "cloud"), "004-feat-child-open.md")
	mkFiles(t, filepath.Join(dir, "epic", "cloud", "done"), "005-feat-child-done.md")
	mkFiles(t, filepath.Join(dir, "epic", "cloud", "pending"), "006-feat-child-held.md")
	all, _ := Scan([]string{dir})

	// 🚨 可視性だけでなく状態も見る。done な子が (変更前のように) StatusUnknown に落ちても
	// 「常に見える」ので可視性の assert だけでは素通りする
	wantStatus := map[string]Status{"004": StatusOpen, "005": StatusDone, "006": StatusPending}
	got := make(map[string]bool, len(all))
	for _, iss := range Filter(all, "", FilterOpen) {
		got[iss.Number] = true
		if want, ok := wantStatus[iss.Number]; ok && iss.Status != want {
			t.Errorf("%s の状態が違う: got %v want %v", iss.Number, iss.Status, want)
		}
	}
	want := map[string]bool{"001": true, "004": true, "005": true, "006": true}
	for _, n := range []string{"001", "002", "003", "004", "005", "006"} {
		if got[n] != want[n] {
			t.Errorf("既定 (open) の可視性が違う: %s visible=%v want=%v (all=%v)", n, got[n], want[n], got)
		}
	}
	// a を全開にしても、見える集合が広がるのは global 側だけ (epic の子は既に全部見えている)
	if n := len(Filter(all, "", FilterAll)); n != 6 {
		t.Errorf("FilterAll で 6 件見えない: %d", n)
	}
}

// TestVisibleBadgesMarksFilterBypass はタブ行右端のバッジが「実際に見えている状態」を出すことを
// 固定する。段階 (○/○⏸◌/○⏸◌✓) を迂回して見えるもの (epic の子 / 番号フィルタ) は括弧で足す。
// 括弧の外と中を分けるのは `a` の手応えを残すため。
func TestVisibleBadgesMarksFilterBypass(t *testing.T) {
	epicChild := func(status Status) *Issue {
		return &Issue{Number: "700", Status: status, Group: "cloud", GroupKind: GroupEpic, GroupKey: "/repo/issues/epic/cloud"}
	}
	global := func(status Status) *Issue { return &Issue{Number: "900", Status: status} }
	for _, tc := range []struct {
		name   string
		filter StatusFilter
		rows   []*Issue
		want   string
	}{
		{"迂回なし", FilterOpen, []*Issue{global(StatusOpen)}, "○"},
		{"epic の done が見えている", FilterOpen, []*Issue{global(StatusOpen), epicChild(StatusDone)}, "○(✓)"},
		{"epic の done と pending", FilterOpen, []*Issue{epicChild(StatusPending), epicChild(StatusDone)}, "○(⏸✓)"},
		{"a を 1 段進めた (pending は括弧の外へ)", FilterPending, []*Issue{epicChild(StatusPending), epicChild(StatusDone)}, "○⏸◌(✓)"},
		{"全部見せる段階なら括弧は出ない", FilterAll, []*Issue{epicChild(StatusPending), epicChild(StatusDone)}, "○⏸◌✓"},
		// 番号フィルタは状態を問わず拾うので、global の done でも括弧が付く
		{"番号フィルタで global の done が出ている", FilterOpen, []*Issue{global(StatusDone)}, "○(✓)"},
		// waiting は pending と同じ段で見せる (shows)。段階の外で見えていれば括弧に ◌ が付き、
		// 段階が見せていれば括弧の外に出る (どちらにも出ない状態を作らない)
		{"番号フィルタで global の waiting が出ている", FilterOpen, []*Issue{global(StatusWaiting)}, "○(◌)"},
		{"epic の waiting が見えている", FilterOpen, []*Issue{epicChild(StatusWaiting)}, "○(◌)"},
		{"pending の段階は waiting も見せる", FilterPending, []*Issue{global(StatusWaiting)}, "○⏸◌"},
		{"next は段階に関わらず見えるのでバッジには出さない", FilterOpen, []*Issue{epicChild(StatusNext)}, "○"},
		{"unknown も出さない (状態へ写像しない契約)", FilterOpen, []*Issue{epicChild(StatusUnknown)}, "○"},
	} {
		if got := VisibleBadges(tc.filter, tc.rows); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

// TestStatusFilterBadgesFollowShows は段階のバッジ (Badges) と hint の「a で増えるもの」
// (AddedBadges) が shows と一致することを、全段階 × 全状態で固定する (Badges が
// 状態を手で並べると、waiting を足したときに shows だけが直る)。
func TestStatusFilterBadgesFollowShows(t *testing.T) {
	// 🚨 状態は badgeOrder から取らず、定義されている全状態を回す。badgeOrder を回すと、そこへ足し忘れた
	// 状態が検査に現れない (badgeOrder から waiting を消してもこのループは黙る)。
	// バッジに並べないのは unknown (と未定義の値。Badge が "?") と next (段階で伏せない目印) だけ
	var all []Status
	for s := range Status(255) {
		if s.Badge() != "?" && s != StatusNext {
			all = append(all, s)
		}
	}
	if len(all) < 4 {
		t.Fatalf("状態の列挙が壊れている: %v", all)
	}
	for _, f := range []StatusFilter{FilterOpen, FilterPending, FilterAll} {
		for _, s := range all {
			if got := strings.Contains(f.Badges(), s.Badge()); got != f.shows(s) {
				t.Errorf("%v: Badges=%q が %v (%s) を含むか=%v, shows=%v", f, f.Badges(), s, s.Badge(), got, f.shows(s))
			}
			added := f.Next().shows(s) && !f.shows(s)
			if got := strings.Contains(f.AddedBadges(), s.Badge()); got != added {
				t.Errorf("%v: AddedBadges=%q が %v を含むか=%v, want %v", f, f.AddedBadges(), s, got, added)
			}
		}
	}
	if got := FilterOpen.AddedBadges(); got != "⏸◌" {
		t.Errorf("open → pending で増えるもの=%q want %q", got, "⏸◌")
	}
	if got := FilterAll.AddedBadges(); got != "" {
		t.Errorf("全部 → open (先頭へ戻る) で増えるもの=%q want 空", got)
	}
}

// TestFilterHidesClosedEpicUntilDoneIsShown は「終わった epic (open な子が無い) は既定の一覧から
// 消え、`a` を進めたときだけ出る」ことを固定する。進行中の epic の子は done でも
// 既定で見える ので、例外の射程が「終わっていない器」に限られることを見る。
func TestFilterHidesClosedEpicUntilDoneIsShown(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "issues")
	// 終わった epic (子 2 件とも done)。番号は他より大きい = 並び順でも先頭に来る位置
	mkFiles(t, filepath.Join(dir, "epic", "closed-epic", "done"), "999-feat-a.md", "998-feat-b.md")
	// 進行中の epic (done と open が混在)
	mkFiles(t, filepath.Join(dir, "epic", "live"), "700-feat-open.md")
	mkFiles(t, filepath.Join(dir, "epic", "live", "done"), "701-feat-done.md")
	mkFiles(t, dir, "100-feat-global.md")
	all, _ := Scan([]string{dir})

	visible := func(f StatusFilter) map[string]bool {
		out := make(map[string]bool)
		for _, iss := range Filter(all, "", f) {
			out[iss.Number] = true
		}
		return out
	}
	got := visible(FilterOpen)
	for _, n := range []string{"999", "998"} {
		if got[n] {
			t.Errorf("終わった epic の子 %s が既定で見えている: %v", n, got)
		}
	}
	for _, n := range []string{"700", "701", "100"} {
		if !got[n] {
			t.Errorf("%s が既定で見えていない (進行中の epic と global): %v", n, got)
		}
	}
	if got := visible(FilterAll); !got["999"] || !got["998"] {
		t.Errorf("a を全開にしても終わった epic が出ない: %v", got)
	}

	// 🚨 「終わったか」の判定は**絞り込む前の全件**から作る。タブで絞った後から作ると、
	// 別カテゴリの open な子が見えず、進行中の epic を終わったものと誤判定する。
	// fixture は「その epic の open な子が、見るタブとは別カテゴリにしか居ない」形にする
	// (同じカテゴリにも open な子が居ると、絞った後から作っても終わっていないと分かってしまう)
	mkFiles(t, filepath.Join(dir, "epic", "mixed", "done"), "800-feat-done.md")
	mkFiles(t, filepath.Join(dir, "epic", "mixed"), "801-bug-open.md")
	all, _ = Scan([]string{dir})
	feat := make(map[string]bool)
	for _, iss := range Filter(all, "feat", FilterOpen) {
		feat[iss.Number] = true
	}
	if !feat["800"] {
		t.Errorf("feat タブで、進行中 epic の done な子が消えた (bug の子が open なのに終わった扱い): %v", feat)
	}
}

// TestFilterShowsRetiredEpicOnlyWhenDoneIsShown は「親 issue を done へ送った終わった epic は、`a` で全部を
// 見せる段階でだけ出る」ことを固定する (2026-11-22 ユーザー要望)。親の形のうち、番号と名前の 2 つを見る (見出しの形は TestIsGroupParentForms と viewer のテスト)。
// 親の無い epic・親だけ先に閉じて open な子が残る epic は従来どおり出る。
func TestFilterShowsRetiredEpicOnlyWhenDoneIsShown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "issues")
	// 名前付きの group の親 (obaket の形) を done へ送った epic
	mkFiles(t, filepath.Join(dir, "epic", "pane-perf", "done"), "956-epic-pane-perf.md", "962-perf-relayout.md")
	// 番号の group の親を done へ送った epic
	mkFiles(t, filepath.Join(dir, "epic", "467", "done"), "467-epic-numbered.md", "460-feat-a.md")
	// 親の無い終わった epic: 閉じたと宣言する手段が無いので a の全開で出る (従来どおり)
	mkFiles(t, filepath.Join(dir, "epic", "no-parent", "done"), "500-feat-a.md")
	// 親だけ先に done へ送ったが open な子が残る epic: 隠すと残りの仕事が消える
	mkFiles(t, filepath.Join(dir, "epic", "contradict", "done"), "600-epic-contradict.md")
	mkFiles(t, filepath.Join(dir, "epic", "contradict"), "601-feat-open.md")
	// 親が open (位置が group 直下なだけ) で子が全部 done の epic: 終わった epic なので全開でだけ出る
	mkFiles(t, filepath.Join(dir, "epic", "parent-open"), "700-epic-parent-open.md")
	mkFiles(t, filepath.Join(dir, "epic", "parent-open", "done"), "701-feat-done.md")
	// 親を pending (保留) にした epic: 保留は閉じた宣言ではない。既定の一覧には出る子が無いので
	// 終わった epic として扱われ、a の全開でだけ出る (親が done のときだけ全段階で隠す)
	mkFiles(t, filepath.Join(dir, "epic", "frozen", "pending"), "800-epic-frozen.md")
	mkFiles(t, filepath.Join(dir, "epic", "frozen", "done"), "801-feat-done.md")
	// 親は done だが子が pending (保留) の epic: 残りの仕事があるので隠さない。既定の一覧に出る子は
	// 無いので終わった epic として扱われ、通常の状態フィルタどおり
	mkFiles(t, filepath.Join(dir, "epic", "held", "done"), "900-epic-held.md")
	mkFiles(t, filepath.Join(dir, "epic", "held", "pending"), "901-feat-held.md")
	// 子の居ない親だけを done へ送った epic: done の親は子と同じく数えられ、終わった epic として全開でだけ出る
	mkFiles(t, filepath.Join(dir, "epic", "lonely", "done"), "1000-epic-lonely.md")
	all, _ := Scan([]string{dir})

	for _, f := range []StatusFilter{FilterOpen, FilterPending, FilterAll} {
		got := make(map[string]bool)
		for _, iss := range Filter(all, "", f) {
			got[iss.Number] = true
		}
		for _, n := range []string{"956", "962", "467", "460", "1000"} {
			if got[n] != (f == FilterAll) {
				t.Errorf("%s: 親を done へ送った epic の %s の表示 got %v want %v", f, n, got[n], f == FilterAll)
			}
		}
		for _, n := range []string{"600", "601"} {
			if !got[n] {
				t.Errorf("%s: %s が見えていない (open な子が残る epic): %v", f, n, got)
			}
		}
		// 親の無い / 親を保留にした終わった epic は、通常の状態フィルタどおり (done は全開で、pending の親は ⏸ の段から)
		for n, want := range map[string]bool{
			"500": f == FilterAll, "801": f == FilterAll, "800": f >= FilterPending,
			"900": f == FilterAll, "901": f >= FilterPending,
			"700": f == FilterAll, "701": f == FilterAll,
		} {
			if got[n] != want {
				t.Errorf("%s: 終わった epic (親が無い / 保留を含む / 親が open なだけ) の %s の表示 got %v want %v", f, n, got[n], want)
			}
		}
	}
}

// TestIsGroupParentForms は親 issue の 3 つの形と、似ているが親ではない形を固定する。
func TestIsGroupParentForms(t *testing.T) {
	epic := func(name, group string) *Issue {
		iss := newIssue("/r/issues", filepath.Join("epic", group, name))
		iss.Group, iss.GroupKind = group, GroupEpic
		return iss
	}
	titled := func(iss *Issue, title string) *Issue {
		iss.Title = title
		return iss
	}
	for _, tc := range []struct {
		name string
		iss  *Issue
		want bool
	}{
		{"番号の group", epic("467-feat-x.md", "467"), true},
		{"名前付きの group", epic("956-epic-pane-perf.md", "pane-perf"), true},
		{"epic だが別の group 名", epic("956-epic-other.md", "pane-perf"), false},
		{"group 名と同じ slug だが epic でない", epic("956-perf-pane-perf.md", "pane-perf"), false},
		{"番号の無い README", epic("README.md", "pane-perf"), false},
		{"group に属さない epic 種別", newIssue("/r/issues", "956-epic-pane-perf.md"), false},
		{"見出しで epic と宣言した親", titled(epic("440-feat-smart-playback-subscription.md", "smart-playback"), "440 (epic): スマート再生"), true},
		{"見出しの番号がファイルと違う", titled(epic("441-feat-x.md", "smart-playback"), "440 (epic): スマート再生"), false},
		{"見出しの種別が epic でない", titled(epic("441-feat-x.md", "smart-playback"), "441 (feat): x"), false},
	} {
		if got := IsGroupParent(tc.iss); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

// TestGroupParentRankOrdersForms は 1 つの group に親の候補が並んだときの強さ (番号 > 名前 > 見出し) を固定する。
// 見出しの形が弱くないと、見出しに (epic) を残したまま吸収した旧 epic が本物の親を子へ落とす。
func TestGroupParentRankOrdersForms(t *testing.T) {
	epic := func(name, group, title string) *Issue {
		iss := newIssue("/r/issues", filepath.Join("epic", group, name))
		iss.Group, iss.GroupKind, iss.Title = group, GroupEpic, title
		return iss
	}
	number := epic("467-feat-x.md", "467", "467 (epic): x")
	named := epic("470-epic-467.md", "467", "")
	titled := epic("480-feat-y.md", "467", "480 (epic): y")
	child := epic("481-feat-z.md", "467", "481 (feat): z")
	ranks := []int{GroupParentRank(number), GroupParentRank(named), GroupParentRank(titled), GroupParentRank(child)}
	if ranks[0] <= ranks[1] || ranks[1] <= ranks[2] || ranks[2] <= ranks[3] || ranks[3] != 0 {
		t.Fatalf("強さの順が崩れた: number=%d named=%d titled=%d child=%d", GroupParentRank(number),
			GroupParentRank(named), GroupParentRank(titled), GroupParentRank(child))
	}
}

// TestPreferGroupParentBreaksTieByDone は同じ強さの候補どうしでは done の外のものを優先し、強さの差は状態より勝つことを固定する。
func TestPreferGroupParentBreaksTieByDone(t *testing.T) {
	epic := func(name, title string, st Status) *Issue {
		iss := newIssue("/r/issues", filepath.Join("epic", "sp", name))
		iss.Group, iss.GroupKind, iss.Title, iss.Status = "sp", GroupEpic, title, st
		return iss
	}
	live := epic("440-feat-x.md", "440 (epic): x", StatusOpen)
	old := epic("453-feat-old.md", "453 (epic): old", StatusDone)
	if !PreferGroupParent(live, old) || PreferGroupParent(old, live) {
		t.Fatal("同じ強さで done の外の候補が優先されない")
	}
	named := epic("460-epic-sp.md", "", StatusDone)
	if !PreferGroupParent(named, live) || PreferGroupParent(live, named) {
		t.Fatal("強い形 (名前) が状態に負けた")
	}
	other := epic("441-feat-y.md", "441 (epic): y", StatusOpen)
	if PreferGroupParent(other, live) || PreferGroupParent(live, other) {
		t.Fatal("同じ強さ・同じ状態では並び (今の候補) のまま")
	}
}

// TestClosedGroupKeysCountsParentAndIgnoresStrays は「終わった epic」の数え方を固定する。
// 親 issue は数えない (親が open でも子に open が無ければ終わり。親だけの group は終わらない) /
// 予約外ディレクトリの迷子は数に入れない (迷子を 1 件
// 置いただけで epic が永久に終わらなくなるのを避ける)。
func TestClosedGroupKeysCountsParentAndIgnoresStrays(t *testing.T) {
	key := "/repo/issues/epic/467"
	child := func(number string, status Status, kind GroupKind) *Issue {
		return &Issue{Number: number, Status: status, Group: "467", GroupKind: kind, GroupKey: key}
	}
	for _, tc := range []struct {
		name string
		list []*Issue
		want bool
	}{
		{"全部 done", []*Issue{child("460", StatusDone, GroupEpic), child("459", StatusDone, GroupEpic)}, true},
		{"親 issue が open でも子は全部 done", []*Issue{child("467", StatusOpen, GroupEpic), child("460", StatusDone, GroupEpic)}, true},
		{"親 issue だけ (子が居ない)", []*Issue{child("467", StatusOpen, GroupEpic)}, false},
		{"親 issue が open で子に open が残る", []*Issue{child("467", StatusOpen, GroupEpic), child("460", StatusOpen, GroupEpic)}, false},
		{"親を next へ置いた (着手の宣言)", []*Issue{child("467", StatusNext, GroupEpic), child("460", StatusDone, GroupEpic)}, false},
		{"pending が残っていても完了", []*Issue{child("460", StatusDone, GroupEpic), child("459", StatusPending, GroupEpic)}, true},
		{"waiting が残っていても完了", []*Issue{child("460", StatusDone, GroupEpic), child("459", StatusWaiting, GroupEpic)}, true},
		{"子が pending だけ", []*Issue{child("459", StatusPending, GroupEpic)}, true},
		{"next が残っている", []*Issue{child("460", StatusDone, GroupEpic), child("459", StatusNext, GroupEpic)}, false},
		{"迷子は数えない", []*Issue{child("460", StatusDone, GroupEpic), child("459", StatusUnknown, GroupUnknown)}, true},
		{"子が 0 件", nil, false},
	} {
		if got := closedGroupKeys(tc.list, groupOpenParents(tc.list))[key]; got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

// TestFilterHidesFinishedEpicWithOpenParent は「親 issue が group 直下 (open) に残っていても、親以外の
// 子に open が無い epic は既定の一覧から消える」ことを固定する (2026-10-29 ユーザー要望。epic 910 の形:
// 子は done と pending だけで、親だけが open)。親は子が見える段階でだけ出る (pending の段では保留の子と並び、
// 子が合成の group 行の下へ取り残されない)。子に open が 1 件でも残れば既定の一覧に出る。
func TestFilterHidesFinishedEpicWithOpenParent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "issues")
	mkFiles(t, filepath.Join(dir, "epic", "910"), "910-design-fold.md")
	mkFiles(t, filepath.Join(dir, "epic", "910", "done"), "914-refactor-a.md")
	mkFiles(t, filepath.Join(dir, "epic", "910", "pending"), "911-test-b.md")
	// 子に open が残る epic
	mkFiles(t, filepath.Join(dir, "epic", "920"), "920-design-live.md", "921-feat-open.md")
	// 親だけの epic (起票した直後)
	mkFiles(t, filepath.Join(dir, "epic", "930"), "930-design-new.md")
	// 親の 2 つの形が並ぶ epic: viewer は番号の形 (940) を親行にし、名前付きの形 (945) を open な子として描く
	mkFiles(t, filepath.Join(dir, "epic", "940"), "940-design-x.md", "945-epic-940.md")
	mkFiles(t, filepath.Join(dir, "epic", "940", "done"), "941-feat-done.md")
	// 2 つの形が並び、選び方で結果が変わる配置 (番号の降順だと名前付きの形が先に来る):
	// 950 は番号の親が pending・名前付きの 955 が open → 955 は open な子なので epic は進行中
	mkFiles(t, filepath.Join(dir, "epic", "950", "pending"), "950-design-x.md")
	mkFiles(t, filepath.Join(dir, "epic", "950"), "955-epic-950.md")
	mkFiles(t, filepath.Join(dir, "epic", "950", "done"), "951-feat-done.md")
	// 960 は番号の親が open・名前付きの 965 が done → open な子が無いので終わった epic
	mkFiles(t, filepath.Join(dir, "epic", "960"), "960-design-y.md")
	mkFiles(t, filepath.Join(dir, "epic", "960", "done"), "965-epic-960.md", "961-feat-done.md")
	all, _ := Scan([]string{dir})

	for _, f := range []StatusFilter{FilterOpen, FilterPending, FilterAll} {
		got := make(map[string]bool)
		for _, iss := range Filter(all, "", f) {
			got[iss.Number] = true
		}
		for n, want := range map[string]bool{
			"910": f >= FilterPending, "911": f >= FilterPending, "914": f == FilterAll,
			"920": true, "921": true, "930": true, "940": true, "945": true, "941": true,
			"950": true, "955": true, "951": true, // 進行中の epic の子は状態フィルタの対象外
			"960": f == FilterAll, "965": f == FilterAll, "961": f == FilterAll,
		} {
			if got[n] != want {
				t.Errorf("%s: %s の表示 got %v want %v (%v)", f, n, got[n], want, got)
			}
		}
	}
}

// TestScanReadsWaitingFromDirectory は waiting/ がパスから状態へ写ることを Scan で確かめる。
//
// 🚨 共有 fixture (fixture) には足さない。あちらはタブの件数を固定している別テストが 2 本
// 使っており、1 ファイル足すだけで bug / other の件数が動いて落ちる (実際に落とした)。
func TestScanReadsWaitingFromDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "issues")
	mkFiles(t, dir, "010-bug-open.md")
	mkFiles(t, filepath.Join(dir, "waiting"), "011-bug-waiting-for-repro.md")
	mkFiles(t, filepath.Join(dir, "pending"), "012-bug-frozen.md")

	list, warns := Scan([]string{dir})
	if len(warns) != 0 {
		t.Fatalf("想定外の警告: %q", warns)
	}
	got := make(map[string]Status, len(list))
	for _, iss := range list {
		got[filepath.Base(iss.Rel)] = iss.Status
	}
	want := map[string]Status{
		"010-bug-open.md":              StatusOpen,
		"011-bug-waiting-for-repro.md": StatusWaiting,
		"012-bug-frozen.md":            StatusPending,
	}
	if len(got) != len(want) {
		t.Fatalf("件数が違う: got %d want %d (%v)", len(got), len(want), got)
	}
	for name, st := range want {
		if got[name] != st {
			t.Fatalf("%s の状態: want %v got %v", name, st, got[name])
		}
	}
}

// TestWaitingIsSeparateFromPending は waiting/ が pending とは別の状態として扱われることを固定する。
//
// 🚨 「別の状態」の中身は 3 つある: (1) パスから写像される Status が違う (2) バッジが違う
// (3) 既定の一覧では伏せ、`a` を 1 段進めると pending と一緒に見える。
// (1) だけを見ると、statusDirs に足しただけで Badge / shows を配り忘れても green になる。
func TestWaitingIsSeparateFromPending(t *testing.T) {
	if StatusWaiting == StatusPending {
		t.Fatal("waiting が pending と同じ値になっている (別の状態として扱えない)")
	}
	if got := StatusWaiting.String(); got != "waiting" {
		t.Fatalf("String: want waiting got %q", got)
	}
	if StatusWaiting.Badge() == StatusPending.Badge() {
		t.Fatalf("バッジが pending と同じ (%q): 一覧でどちらか読めない", StatusWaiting.Badge())
	}
	if StatusWaiting.Badge() == StatusOpen.Badge() {
		t.Fatalf("バッジが open と同じ (%q)", StatusWaiting.Badge())
	}

	// 既定 (open のみ) では伏せる。open に混ぜると「今やれること」の一覧に作業待ちが並ぶ。
	if FilterOpen.shows(StatusWaiting) {
		t.Fatal("既定の段階で waiting を見せている")
	}
	// a を 1 段進めたら pending と一緒に見える (段階は増やさない契約)。
	if !FilterPending.shows(StatusWaiting) {
		t.Fatal("FilterPending で waiting が見えない")
	}
	if !FilterAll.shows(StatusWaiting) {
		t.Fatal("FilterAll で waiting が見えない")
	}
}

// TestWaitingIsNotAcceptedInsideEpicGroup は group 内の状態ディレクトリが next / done / pending の
// 3 つに閉じたままであることを固定する (今回 waiting は global 限定で入れた)。
//
// 🚨 ok=false の配下は**走査対象外 = 一覧に出ない**ので、ここが黙って true になると
// 「epic/<name>/waiting/ に置いた issue が消える」ではなく「消えなくなる」方向の変化になる。
// 逆に、将来 group にも waiting を入れるときは EpicChildStatus だけでなく scanEpicDir /
// hasEpicMarkdown / issuesWatchDirs の 3 経路を揃える必要がある
// (TestEpicChildStatusReachedByAllThreeConsumers が守っている)。
func TestWaitingIsNotAcceptedInsideEpicGroup(t *testing.T) {
	if _, ok := EpicChildStatus("waiting"); ok {
		t.Fatal("group 内で waiting を受けている: 3 経路 (走査・発見・監視) を揃えたか確認すること")
	}
}

// 走査の後に issue のファイルが symlink や FIFO に差し替わっても、開くときにリンク先を読まない / FIFO で止まらない。
func TestOpenIssueRefusesSymlinkAndFIFOSwappedAfterScan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "001-feat-a.md")
	if err := os.WriteFile(path, []byte("# 001\n\n本文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	found, _ := Scan([]string{dir})
	if len(found) != 1 {
		t.Fatalf("前提が崩れている: %d 件", len(found))
	}
	iss := found[0]
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("# 秘密\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, path); err != nil {
		t.Fatal(err)
	}
	if _, err := iss.ReadBody(); err == nil {
		t.Error("差し替わった symlink の先を読んだ")
	}
	fresh := *iss
	fresh.loaded = false
	if err := fresh.LoadMeta(); err == nil {
		t.Error("差し替わった symlink の先からメタ情報を読んだ")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := iss.ReadBody(); err == nil { // FIFO なら止まらずにエラーで返る
		t.Error("FIFO を issue として読んだ")
	}
}

// 数字だけのトークンの判定: 0 と 9 を含む端も数字。直前・直後の文字 ('/' と ':') は数字でない。
func TestIsAllDigitsBoundaries(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{{"0", true}, {"9", true}, {"1090", true}, {"/", false}, {":", false}, {"", false}} {
		if got := isAllDigits(tc.s); got != tc.want {
			t.Errorf("isAllDigits(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

// 同名の二重化 (内容の喪失) の警告は、壊れた目印の警告より前に来る (viewer のヘッダーは先頭の 1 本を出す)。
func TestScanPutsConflictsFirst(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "issues")
	mkFiles(t, dir, "001-a.md")
	mkFiles(t, filepath.Join(dir, "done"), "001-a.md")
	symlink(t, "../999-gone.md", filepath.Join(dir, "next", "999-gone.md")) // 指す先の無い目印 (警告になる)
	_, warns := Scan([]string{dir})
	if len(warns) < 2 {
		t.Fatalf("前提: 警告が 2 本以上出る: %q", warns)
	}
	if !strings.Contains(warns[0], "同じファイル名") {
		t.Fatalf("先頭の警告が二重化でない: %q", warns)
	}
}

// 読めない状態のフォルダは警告に出す (黙って空にすると「全部消えた」と見分けられない)。
func TestScanWarnsUnreadableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限で読めなくならない")
	}
	dir := filepath.Join(t.TempDir(), "issues")
	mkFiles(t, dir, "001-a.md")
	mkFiles(t, filepath.Join(dir, "done"), "002-b.md")
	mkFiles(t, filepath.Join(dir, "epic", "g", "done"), "003-c.md")
	for _, d := range []string{filepath.Join(dir, "done"), filepath.Join(dir, "epic", "g", "done")} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	}
	_, warns := Scan([]string{dir})
	n := 0
	for _, w := range warns {
		if strings.Contains(w, "読めないフォルダ") {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("読めないフォルダの警告が %d 本 (done と epic の done の 2 本のはず): %q", n, warns)
	}
}

// FIFO の NNN-x.md は issue として拾わない (読むと戻らない)。
func TestScanSkipsFIFO(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "issues")
	mkFiles(t, dir, "001-a.md")
	if err := syscall.Mkfifo(filepath.Join(dir, "002-fifo.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := Scan([]string{dir})
	if len(got) != 1 || filepath.Base(got[0].Rel) != "001-a.md" {
		t.Fatalf("FIFO を拾った: %d 件", len(got))
	}
}

// 日付の名前 (20260101-notes.md) や桁あふれする数字は採番の番号と見なさない。
func TestNextNumberIgnoresDateLikeNames(t *testing.T) {
	list := []*Issue{{Number: "041"}, {Number: "20260101"}, {Number: "9223372036854775807"}, {Number: "123456"}}
	if got := NextNumber(list); got != "123457" {
		t.Fatalf("次番号 = %q (6 桁までを番号と見て 123457 のはず)", got)
	}
	// 接頭辞付きの形式は別の列なので数えない
	if got := NextNumber([]*Issue{{Number: "005"}, {Number: "120", Prefix: "UI"}}); got != "006" {
		t.Fatalf("次番号 = %q (接頭辞付きの 120 に引きずられず 006 のはず)", got)
	}
	// 境界: 7 桁は番号と見なさない (上限の比較を 1 つずらしても緑だった)
	if got := NextNumber([]*Issue{{Number: "041"}, {Number: "1234567"}}); got != "042" {
		t.Fatalf("次番号 = %q (7 桁は番号と見なさず 042 のはず)", got)
	}
	if got := NextNumber([]*Issue{{Number: "041"}, {Number: "20260101"}}); got != "042" {
		t.Fatalf("次番号 = %q (日付を番号と読んでいる)", got)
	}
}
