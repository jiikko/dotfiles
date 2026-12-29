package review

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"
)

// brief は templates/ のひな形に渡す値。
type brief struct {
	Round    string // この周の名前 (項目の ID の頭)
	Label    string
	From, To string
	Base     string
	Commits  string
	Files    []string
	// FilesPath は、変更したファイルが多すぎてプロンプトに並べないときの、一覧のファイル
	FilesPath   string
	Checkout    string   // 対象の元の checkout (git が無視するファイルはここにだけある)
	Main        string   // 本体の checkout。Checkout が worktree でも、レビューの出力はこちらの tmp/ にある
	Temps       []string // 周の出力と実験の worktree が並ぶ一時領域
	Adversarial bool
	Strict      bool
	Narrow      bool // 直した差分だけを見る回
	Focus       string
	Notes       string

	Entry    int      // 検出の入口 (1 差分から外へ / 2 外から差分へ / 3 壊れ方から)
	Only     []string // この周が見るファイル。空なら全部
	Gap      bool     // ほかの周が読まなかったファイルを拾う周
	Outputs  []string // 前の周の出力
	Progress []string // 打ち切られた実験の途中の記録
	IDs      []string // 裏取りの担当
	Others   bool     // 担当でない項目を、同時に走る別の周が見ている
	Minutes  int      // 打ち切られるまでの時間
}

// ひな形の名前。
const (
	tmplDetect = "round-detect.md"
	tmplMutate = "round-mutate.md"
	tmplVerify = "round-verify.md"
	tmplReread = "round-reread.md"
	tmplLight  = "round-light.md"
)

// maxListedFiles を超えたら、変更したファイルの一覧をプロンプトに並べず、ファイルに書いてパスを渡す。
const maxListedFiles = 300

type prompts struct{ t *template.Template }

func loadPrompts(dir string) (prompts, error) {
	t, err := template.ParseGlob(filepath.Join(dir, "*.md"))
	return prompts{t}, err
}

// blankLines は、使わなかった部品の跡に残る空行。
var blankLines = regexp.MustCompile(`\n{3,}`)

func (p prompts) render(name string, b brief) (string, error) {
	var s strings.Builder
	err := p.t.ExecuteTemplate(&s, name, b)
	return blankLines.ReplaceAllString(s.String(), "\n\n"), err
}

// newBrief は、どの周にも同じ値を入れたもの。
func newBrief(w *work, labTmp string) (brief, error) {
	t, o := w.Target, w.Options
	b := brief{
		Label: t.Label, From: t.From, To: t.To, Base: t.Base, Commits: t.Commits, Files: t.paths(), Checkout: t.Tree, Main: t.Repo, Temps: []string{filepath.Dir(w.Hold), labTmp},
		Adversarial: o.Mode == Adversarial, Strict: o.Mode == Strict, Narrow: t.From != t.Base, Focus: o.Focus, Notes: o.Notes,
	}
	if len(b.Files) > maxListedFiles {
		b.FilesPath = filepath.Join(w.Hold, "files.txt")
		if err := os.WriteFile(b.FilesPath, []byte(strings.Join(b.Files, "\n")+"\n"), 0o644); err != nil {
			return b, err
		}
	}
	return b, nil
}

// OffLimits は、周に読ませない場所。
func (b brief) OffLimits() string {
	places := []string{filepath.Join(b.Checkout, "tmp") + "/"}
	if b.Main != b.Checkout {
		places = append(places, filepath.Join(b.Main, "tmp")+"/")
	}
	for _, t := range b.Temps {
		places = append(places, filepath.Join(t, tmpPrefix+"*"))
	}
	return "`" + strings.Join(places, "`・`") + "`"
}

func (b brief) limited(d time.Duration) brief {
	b.Minutes = int(d.Minutes())
	return b
}
