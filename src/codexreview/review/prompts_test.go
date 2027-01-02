package review

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const templatesDir = "../../../_claude/skills/codex-review/templates"

func sampleBrief() brief {
	return brief{
		Round: "s1", Label: "main..HEAD の差分", From: "FROM", To: "TO", Base: "BASE", Commits: "git log BASE..TO",
		Files: []string{"a.go", "dir/b.go"}, Checkout: "/checkout", Main: "/main", Temps: []string{"/hold", "/lab"}, Minutes: 40,
	}
}

func TestEveryPromptRenders(t *testing.T) {
	t.Parallel()
	p, err := loadPrompts(templatesDir)
	must(t, err)
	dump := os.Getenv("CODEX_REVIEW_DUMP_PROMPTS") // 人が読んで確かめるときの書き出し先
	for _, mode := range []Mode{Normal, Strict, Adversarial} {
		for _, again := range []bool{false, true} {
			for name, tt := range map[string]struct {
				tmpl   string
				change func(*brief)
			}{
				"s1":  {tmplDetect, func(b *brief) { b.Entry = 1 }},
				"s2":  {tmplDetect, func(b *brief) { b.Entry = 2 }},
				"s3":  {tmplDetect, func(b *brief) { b.Entry = 3 }},
				"s1a": {tmplDetect, func(b *brief) { b.Entry, b.Only = 1, []string{"a.go"} }},
				"gap": {tmplDetect, func(b *brief) { b.Entry, b.Only, b.Gap = 1, []string{"a.go"}, true }},
				"m1":  {tmplMutate, func(*brief) {}},
				"e1":  {tmplVerify, func(b *brief) { b.Outputs, b.IDs = []string{"/o1", "/o2"}, []string{"s1-1", "s2-1"} }},
				"e1a": {tmplVerify, func(b *brief) { b.Outputs, b.IDs, b.Others = []string{"/o1", "/o2"}, []string{"s1-1"}, true }},
				"v1": {tmplReread, func(b *brief) {
					b.Outputs, b.IDs, b.Progress = []string{"/o1"}, []string{"s1-1"}, []string{"/progress"}
				}},
				"sol":   {tmplReread, func(b *brief) { b.Outputs = []string{"/o1", "/o2"} }},
				"light": {tmplLight, func(*brief) {}},
			} {
				b := sampleBrief()
				b.Round, b.Strict, b.Adversarial = name, mode == Strict, mode == Adversarial
				if again {
					b.Narrow, b.Notes, b.Focus = true, "- [s1-1] 直した: 境界を足した", "取り消しの順\n二重実行"
				}
				tt.change(&b)
				got, err := p.render(tt.tmpl, b)
				must(t, err)
				if dump != "" {
					must(t, os.WriteFile(filepath.Join(dump, fmt.Sprintf("%s.%s.%v.md", name, mode, again)), []byte(got), 0o644))
				}
				if strings.Contains(got, "<no value>") || strings.Contains(got, "{{") || strings.Contains(got, "\n\n\n") {
					t.Errorf("%s (%s, 2 回目 = %v) が崩れている:\n%s", name, mode, again, got)
				}
				if first := firstLine(got); name != "light" && first != "この周の名前: "+name {
					t.Errorf("%s の 1 行目 = %q", name, first)
				}
				if !strings.Contains(got, "`git diff FROM TO`") || !strings.Contains(got, "\n  - dir/b.go\n") {
					t.Errorf("%s に対象の差分とファイルが無い", name)
				}
				if !strings.Contains(got, "指摘の対象にしない") {
					t.Errorf("%s が、テストや文書への指摘を止めていない", name)
				}
				if name != "light" && !strings.Contains(got, "`/checkout/tmp/`・`/main/tmp/`・`/hold/codex-review*`・`/lab/codex-review*` と、ほかの worktree は読まない") {
					t.Errorf("%s が、ほかのレビューの出力を読むのを止めていない", name)
				}
				if again && !strings.Contains(got, "境界を足した") {
					t.Errorf("%s に前の回の項目が無い", name)
				}
			}
		}
	}
}

// 読む周にだけ「書き込まない」を、書く周にだけ「書いてよい」を渡す。
func TestPromptSaysWhereWritingIsAllowed(t *testing.T) {
	t.Parallel()
	p, err := loadPrompts(templatesDir)
	must(t, err)
	for tmpl, writes := range map[string]bool{tmplDetect: false, tmplReread: false, tmplLight: false, tmplMutate: true, tmplVerify: true} {
		got, err := p.render(tmpl, sampleBrief())
		must(t, err)
		if strings.Contains(got, "自由に書き換えてよい") != writes || strings.Contains(got, "どこにも書き込まない") == writes {
			t.Errorf("%s: 書いてよい = %v のはず\n%s", tmpl, writes, got)
		}
	}
}

func TestManyFilesAreListedInAFile(t *testing.T) {
	t.Parallel()
	w := &work{state: state{Hold: t.TempDir()}}
	for i := range maxListedFiles + 1 {
		w.Target.Files = append(w.Target.Files, File{Path: fmt.Sprintf("f%d.go", i)})
	}
	b, err := newBrief(w, "/lab")
	must(t, err)
	p, err := loadPrompts(templatesDir)
	must(t, err)
	got, err := p.render(tmplDetect, b.limited(time.Minute))
	must(t, err)
	if strings.Contains(got, "  - f7.go") || !strings.Contains(got, "一覧は "+b.FilesPath+" にある") {
		t.Errorf("一覧の渡し方が違う:\n%s", got[:min(len(got), 1500)])
	}
	list, err := os.ReadFile(b.FilesPath)
	must(t, err)
	if n := strings.Count(string(list), "\n"); n != maxListedFiles+1 {
		t.Errorf("一覧は %d 行", n)
	}
}
