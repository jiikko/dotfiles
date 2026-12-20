package gitcallcheck

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// fixture の `// want` を付けた行だけが違反になり、それ以外 (通している起動・git を起こさない呼び出し・走査から外す dir と _test.go) は出ない。
func TestScanReportsExactlyTheWantLines(t *testing.T) {
	root := filepath.Join("testdata", "src")
	res, err := Scan(root, "subproc")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range res.Violations {
		got = append(got, fmt.Sprintf("%s:%d", v.Pos.Filename, v.Pos.Line))
	}
	want := wantLines(t, filepath.Join(root, "a", "a.go"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("違反の行が fixture の want と違う\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res.Files != 1 {
		t.Errorf("走査したファイルが %d 件 (a.go の 1 件だけのはず。_test.go と subproc/ は外す)", res.Files)
	}
	// 起動と数えるのは want の行と、通している起動 (GitCommand を含む) 9 件
	if wantCalls := len(want) + 9; res.Calls != wantCalls {
		t.Errorf("git の起動を %d 件と数えた (%d 件のはず)", res.Calls, wantCalls)
	}
}

func TestScanFailsOnUnparsableFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\nfunc {"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(dir); err == nil {
		t.Error("読めない .go を飛ばして緑にした")
	}
}

func wantLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for n := 1; sc.Scan(); n++ {
		if strings.HasSuffix(strings.TrimSpace(sc.Text()), "// want") {
			out = append(out, fmt.Sprintf("%s:%d", path, n))
		}
	}
	if len(out) == 0 {
		t.Fatal("fixture に want が 1 件も無い")
	}
	sort.Strings(out)
	return out
}
