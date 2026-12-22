//go:build !race

package check

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"ja-writing/cmdenv"
)

// 照合が通った後、登録を書く前に最終稿が書き換わる・消えると、照合した本文のハッシュで checked を残さない。
func TestStopRereadsFinalAfterVerify(t *testing.T) {
	for name, tc := range map[string]struct {
		after             func(path string) error
		status, last, out string
	}{
		"そのまま":  {func(string) error { return nil }, "checked", "checked", ""},
		"書き換わる": {func(path string) error { return os.WriteFile(path, []byte("別の文です。\n"), 0o644) }, "active", "block:final_changed", `"decision": "block"`},
		"消える":   {os.Remove, "active", "final_missing", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := manageFixture(t)
			for _, argv := range [][]string{
				{"start", "--source", "src.md", "--run-id", "v1", "--host", "claude-code", "--session", "s1"},
				{"run", "--source", "src.md", "--final", "final.md"},
			} {
				if r := startProcesses(t, dir, 1, argv...); r[0].rc != 0 {
					t.Fatalf("%v: %+v", argv, r[0])
				}
			}
			called := 0
			hookVerified = func() {
				called++
				if err := tc.after(dir + "/final.md"); err != nil {
					t.Error(err)
				}
			}
			t.Cleanup(func() { hookVerified = func() {} })
			data, err := json.Marshal(map[string]any{"session_id": "s1", "hook_event_name": "Stop", "cwd": dir})
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			env := cmdenv.Env{Args: []string{"--host", "claude-code"}, Stdin: bytes.NewReader(data), Stdout: &stdout, Stderr: &stderr, Cwd: dir, Environ: isolatedEnviron(t)}
			if rc := HookMainWith(context.Background(), env, DefaultRuntime()); rc != 0 || called != 1 {
				t.Fatalf("rc=%d 照合が通った回数=%d stdout=%q stderr=%q", rc, called, stdout.String(), stderr.String())
			}
			if (tc.out == "") != (stdout.Len() == 0) || !strings.Contains(stdout.String(), tc.out) {
				t.Errorf("stdout=%q", stdout.String())
			}
			entries, err := ArmedEntries(dir + "/.yomiyasu")
			if err != nil || len(entries) != 1 {
				t.Fatalf("登録: %v %v", entries, err)
			}
			if got := entries[0].Field("status"); got != tc.status {
				t.Errorf("登録の状態 %v", got)
			}
			if last := lastLogItem(entries[0]).Field("result"); last != tc.last {
				t.Errorf("登録の log の最後 %v", last)
			}
		})
	}
}
