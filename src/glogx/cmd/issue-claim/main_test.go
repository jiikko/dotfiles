package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glogx/internal/testenv"
)

// TestMain は隔離した環境でテストを走らせる (前処理の中身と理由は internal/testenv の Main が正本)。
func TestMain(m *testing.M) { testenv.Main(m, "glogx-issue-claim", nil) }

// 制御文字を含むパスの issue は claim しない (stdout は git add に渡る実パスなので書き換えられず、端末にも出せない)。
// stderr に出すパスは無害化する。
func TestRunRefusesPathWithControlCharacters(t *testing.T) {
	dir := t.TempDir()
	name := "001-feat-a\x1b]0;evil\x07.md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("# 001\n\n本文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw strings.Builder
	rc := run([]string{dir, "001"}, &out, &errw)
	if rc != 1 {
		t.Fatalf("rc = %d (1 = 拒否のはず)。stdout=%q stderr=%q", rc, out.String(), errw.String())
	}
	if out.String() != "" {
		t.Errorf("拒否したのに stdout にパスを出した: %q", out.String())
	}
	if testenv.HasControlExceptNewline(errw.String()) {
		t.Errorf("stderr に制御文字が残った: %q", errw.String())
	}
	if _, err := os.Lstat(filepath.Join(dir, "next", name)); err == nil {
		t.Error("拒否したのに目印を置いた")
	}
}

// ふつうのパスは今までどおり claim し、stdout に本文と目印のパスを出す。
func TestRunClaimsPlainPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "002-feat-b.md"), []byte("# 002\n\n本文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw strings.Builder
	if rc := run([]string{dir, "002"}, &out, &errw); rc != 0 {
		t.Fatalf("rc = %d stderr=%q", rc, errw.String())
	}
	if out.String() != "002-feat-b.md\nnext/002-feat-b.md\n" {
		t.Errorf("stdout = %q", out.String())
	}
}

// 無いディレクトリの名前も無害化して出す (引数の ESC が端末を操作しない)。
func TestRunSanitizesMissingDirectoryName(t *testing.T) {
	var stdout, stderr strings.Builder
	if rc := run([]string{"missing\x1b]0;evil\x07", "001"}, &stdout, &stderr); rc == 0 {
		t.Fatal("無いディレクトリで成功した")
	}
	if strings.ContainsAny(stderr.String(), "\x1b\x07") {
		t.Errorf("stderr に制御文字がそのまま出た: %q", stderr.String())
	}
}

// 番号はゼロ埋めの有無を問わず同じ数として引く (新規は 4 桁にゼロ埋めし、既存の 3 桁はそのまま。どちらの書き方で渡しても claim できる)。
// 同じ数の 2 つの実体 (`316-` と `0316-`) は番号の衝突として断る。
func TestRunMatchesNumberRegardlessOfZeroPadding(t *testing.T) {
	cases := []struct {
		name, file, arg string
		wantRC          int
	}{
		{"3 桁で 4 桁のファイル", "0316-bug-a.md", "316", 0},
		{"4 桁で 3 桁のファイル", "316-bug-a.md", "0316", 0},
		{"違う数", "0316-bug-a.md", "3160", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, c.file), []byte("# x\n\n本文\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errw strings.Builder
			if rc := run([]string{dir, c.arg}, &out, &errw); rc != c.wantRC {
				t.Fatalf("rc = %d, want %d stderr=%q", rc, c.wantRC, errw.String())
			}
			if c.wantRC == 0 && out.String() != c.file+"\nnext/"+c.file+"\n" {
				t.Errorf("stdout = %q", out.String())
			}
		})
	}
	dir := t.TempDir()
	for _, f := range []string{"316-bug-a.md", "0316-bug-b.md"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("# x\n\n本文\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out, errw strings.Builder
	if rc := run([]string{dir, "316"}, &out, &errw); rc != 1 || !strings.Contains(errw.String(), "番号の衝突") {
		t.Errorf("同じ数の 2 件を衝突として断らない: rc=%d stderr=%q", rc, errw.String())
	}
}
