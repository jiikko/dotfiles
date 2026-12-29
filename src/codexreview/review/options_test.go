package review

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseOptions(t *testing.T) {
	t.Parallel()
	focus := filepath.Join(t.TempDir(), "focus")
	must(t, os.WriteFile(focus, []byte("取り消しの順\n二重実行\n"), 0o600))
	for args, want := range map[string]Options{
		"":                                    {Dir: ".", Mode: Normal},
		"--uncommitted":                       {Dir: ".", Mode: Normal},
		"main..HEAD --strict":                 {Dir: ".", Target: "main..HEAD", Mode: Strict},
		"--adversarial abc123 -C /x":          {Dir: "/x", Target: "abc123", Mode: Adversarial},
		"--strict --adversarial":              {Dir: ".", Mode: Adversarial},
		"--focus-file " + focus:               {Dir: ".", Mode: Normal, Focus: "取り消しの順\n二重実行"},
		"--round 2 --prev a..b --only-fixes":  {Dir: ".", Mode: Normal, Round: 2, Prev: "a..b", OnlyFixes: true},
		"--round 3 --label-only --prev a..b":  {Dir: ".", Mode: Normal, Round: 3, Prev: "a..b", LabelOnly: true},
		"--detect 3 --not-critical --sol abc": {Dir: ".", Mode: Normal, Target: "abc", Detect: 3, NotCritical: true, Sol: true},
	} {
		got, resume, err := ParseOptions(strings.Fields(args))
		if err != nil || resume != "" || got != want {
			t.Errorf("%q: %+v (%v)、期待 = %+v", args, got, err, want)
		}
	}
}

func TestParseResume(t *testing.T) {
	t.Parallel()
	for args, ok := range map[string]bool{
		"--resume /run": true, "--resume /run --force": true,
		"--resume /run --strict": false, "--resume /run --dry-run": false, "--resume /run abc": false, "--resume=": false,
	} {
		_, resume, err := ParseOptions(strings.Fields(args))
		if (err == nil) != ok || ok && resume != "/run" {
			t.Errorf("%q: resume = %q, 誤り = %v", args, resume, err)
		}
	}
}

func TestParseOptionsRefuses(t *testing.T) {
	t.Parallel()
	blank := filepath.Join(t.TempDir(), "blank")
	must(t, os.WriteFile(blank, []byte("\n"), 0o600))
	for args, want := range map[string]string{
		"--quick":                         "quick",
		"a b":                             "対象は 1 つだけ",
		"--uncommitted abc":               "同時に渡せない",
		"--detect 0":                      "--detect は 1〜3",
		"--detect 4":                      "--detect は 1〜3",
		"--no-mutate=":                    "理由を渡す",
		"--round 1":                       "2 以上",
		"--prev a..b":                     "--round",
		"--notes " + blank + " --round 2": "は空",
		"--round 2 --only-fixes":          "--prev",
		"--round 2 --prev a..b --only-fixes --strict":      "通常モードだけ",
		"--round 2 --prev a..b --only-fixes --adversarial": "通常モードだけ",
		"--round 2 --prev a..b --only-fixes --focus x":     "通常モードだけ",
		"--label-only --adversarial":                       "--label-only",
		"--label-only --sol":                               "--label-only",
		"--focus x --focus-file " + blank:                  "片方だけ",
	} {
		if _, _, err := ParseOptions(strings.Fields(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: 誤り = %v、期待は %q を含む", args, err, want)
		}
	}
	if _, _, err := ParseOptions([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: %v", err)
	}
}
