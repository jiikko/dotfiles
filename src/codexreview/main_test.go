package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codexreview/review"
)

func call(t *testing.T, args ...string) (rc int, stdout, stderr string) {
	t.Helper()
	var out, err bytes.Buffer
	rc = run(t.Context(), args, &out, &err)
	return rc, out.String(), err.String()
}

func TestUsage(t *testing.T) {
	if rc, out, _ := call(t, "help"); rc != review.RCOK || out != review.Usage {
		t.Errorf("help: rc = %d, %q", rc, out)
	}
	for _, args := range [][]string{nil, {"review"}, {"ledger"}, {"ledger", "--nope"}} {
		if rc, out, _ := call(t, args...); rc != review.RCUsage || out != "" {
			t.Errorf("%v: rc = %d, 標準出力 = %q", args, rc, out)
		}
	}
}

func TestToolNeedsItsCheckout(t *testing.T) {
	t.Setenv(rootEnv, "")
	if rc, _, msg := call(t, "ping"); rc != review.RCError || !strings.Contains(msg, rootEnv) {
		t.Errorf("rc = %d, %q", rc, msg)
	}
}

func TestLedgerMergesRoundsGivenByPath(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("s1/review.out.md", "### 新しい項目\n- [s1-1] a.go:3 / 落ちる / P1 / 指摘 / nil を渡す\n### 判定\nなし\n### 見た範囲\n- a.go: 指摘 1 件\n### 壊せなかった箇所\nなし\n")
	design := write("r2/review.out.md", "### 新しい項目\nなし\n### 判定\n- [s1-1] 却下 / a.go:1 が防ぐ\n### 見た範囲\n- a.go: 候補なし\n### 壊せなかった箇所\n- 並行に呼ぶ\n")

	rc, out, msg := call(t, "ledger", filepath.Join(dir, "s1"), "d1r2="+design)
	if rc != review.RCOK || msg != "" {
		t.Errorf("rc = %d, %q", rc, msg)
	}
	for _, want := range []string{"[s1-1]", "s1 指摘 → d1r2 却下", "並行に呼ぶ"} {
		if !strings.Contains(out, want) {
			t.Errorf("台帳に %q が無い\n%s", want, out)
		}
	}

	if err := os.Mkdir(filepath.Join(dir, "r3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rc, out, msg = call(t, "ledger", filepath.Join(dir, "s1"), filepath.Join(dir, "r3")); rc != review.RCPartial || !strings.Contains(msg, "r3: 本文が無い") || !strings.Contains(out, "[s1-1]") {
		t.Errorf("本文の無い周: rc = %d, %q\n%s", rc, msg, out)
	}
	odd := write("r4/review.out.md", "### 新しい項目\na.go:3 が落ちる\n### 判定\nなし\n")
	if rc, _, msg = call(t, "ledger", odd); rc != review.RCPartial || !strings.Contains(msg, "読み取れなかった行が 1 行ある") {
		t.Errorf("読み取れない行: rc = %d, %q", rc, msg)
	}
	if rc, _, _ = call(t, "ledger", filepath.Join(dir, "nope")); rc != review.RCError {
		t.Errorf("無いパス: rc = %d", rc)
	}
}
