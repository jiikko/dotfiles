package review

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// Mode はレビューの強さ。
type Mode string

const (
	Normal      Mode = "通常"
	Strict      Mode = "厳しめ"
	Adversarial Mode = "敵対的"
)

// Options は run の指定。run.json に残し、--resume が同じ指定で続きを回す。
type Options struct {
	Target      string `json:"target,omitempty"`       // 空なら未コミットの変更
	Dir         string `json:"dir"`                    // 対象の checkout (その中のどこでもよい)
	Mode        Mode   `json:"mode"`                   //
	Focus       string `json:"focus,omitempty"`        // 重点観点
	Detect      int    `json:"detect,omitempty"`       // 検出の本数。0 なら差分の大きさで決める
	NotCritical bool   `json:"not_critical,omitempty"` // 認証・削除・並行処理などに触れないと、呼び出し側が確かめた
	Prepare     string `json:"prepare,omitempty"`      // 実験の worktree で最初に打つ、依存の取得のコマンド
	SharedTests bool   `json:"shared_tests,omitempty"` // テストが worktree の外の固定のパスを取り合うので、実験の周を並べない
	NoMutate    string `json:"no_mutate,omitempty"`    // 変異の周を起こさない理由
	Sol         bool   `json:"sol,omitempty"`          // 上位モデルの反証を足す
	LabelOnly   bool   `json:"label_only,omitempty"`   // 文言だけの変更を 1 本で見る
	Round       int    `json:"round,omitempty"`        // 同じ変更の何回目か (2 回目から)
	Prev        string `json:"prev,omitempty"`         // 前の回の <始点>..<見た木>
	OnlyFixes   bool   `json:"only_fixes,omitempty"`   // 前の回の見た木からの差分だけを見る。NotCritical も兼ねる
	Notes       string `json:"notes,omitempty"`        // 前の回の項目をどうしたか
	Force       bool   `json:"force,omitempty"`        // 枠の超過を承知で起こす
	DryRun      bool   `json:"-"`                      // 周を起こさずに、見る差分だけを出す
}

const maxDetect = 3

// ParseOptions は run の引数を読む。resume は `--resume <run>` の値で、あれば opts は Force だけを使う (ほかの指定は run.json にある)。
func ParseOptions(args []string) (opts Options, resume string, err error) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var strict, adversarial, uncommitted bool
	var focusFile, notesFile string
	fs.StringVar(&opts.Dir, "C", ".", "")
	fs.BoolVar(&uncommitted, "uncommitted", false, "")
	fs.BoolVar(&strict, "strict", false, "")
	fs.BoolVar(&adversarial, "adversarial", false, "")
	fs.StringVar(&opts.Focus, "focus", "", "")
	fs.StringVar(&focusFile, "focus-file", "", "")
	fs.IntVar(&opts.Detect, "detect", 0, "")
	fs.BoolVar(&opts.NotCritical, "not-critical", false, "")
	fs.StringVar(&opts.Prepare, "prepare", "", "")
	fs.BoolVar(&opts.SharedTests, "shared-tests", false, "")
	fs.StringVar(&opts.NoMutate, "no-mutate", "", "")
	fs.BoolVar(&opts.Sol, "sol", false, "")
	fs.BoolVar(&opts.LabelOnly, "label-only", false, "")
	fs.IntVar(&opts.Round, "round", 0, "")
	fs.StringVar(&opts.Prev, "prev", "", "")
	fs.BoolVar(&opts.OnlyFixes, "only-fixes", false, "")
	fs.StringVar(&notesFile, "notes", "", "")
	fs.BoolVar(&opts.Force, "force", false, "")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "")
	fs.StringVar(&resume, "resume", "", "")

	targets, err := parseMixed(fs, args)
	if err != nil {
		return opts, "", err
	}
	given := givenNames(fs)
	if given["resume"] {
		alone := len(given) == 1 || len(given) == 2 && given["force"]
		if resume == "" || !alone || len(targets) > 0 {
			return opts, "", errors.New("--resume <run> と併せて渡せるのは --force だけ (ほかの指定は、前の run のものを使う)")
		}
		return opts, resume, nil
	}

	switch {
	case len(targets) > 1:
		return opts, "", fmt.Errorf("対象は 1 つだけ渡す (重点観点は --focus): %s", strings.Join(targets, " "))
	case len(targets) == 1 && uncommitted:
		return opts, "", errors.New("--uncommitted と対象を同時に渡せない")
	case len(targets) == 1:
		opts.Target = targets[0]
	}
	opts.Mode = Normal
	if strict {
		opts.Mode = Strict
	}
	if adversarial {
		opts.Mode = Adversarial
	}
	if err := readInto(&opts.Focus, focusFile, "--focus"); err != nil {
		return opts, "", err
	}
	if err := readInto(&opts.Notes, notesFile, "--notes"); err != nil {
		return opts, "", err
	}
	if given["no-mutate"] && strings.TrimSpace(opts.NoMutate) == "" {
		return opts, "", errors.New("--no-mutate には、変異の周を起こさない理由を渡す (報告に出る)")
	}
	if given["detect"] && (opts.Detect < 1 || opts.Detect > maxDetect) {
		return opts, "", fmt.Errorf("--detect は 1〜%d", maxDetect)
	}
	return opts, "", opts.validate(given)
}

// dupscan:allow intentional 標準の flag から、渡された指定の名前を集めるだけで、どちらの CLI の規則も含まない
func givenNames(fs *flag.FlagSet) map[string]bool {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	return given
}

func (o Options) validate(given map[string]bool) error {
	if o.LabelOnly {
		for _, f := range []string{"strict", "adversarial", "focus", "focus-file", "detect", "prepare", "shared-tests", "no-mutate", "sol", "only-fixes"} {
			if given[f] {
				return fmt.Errorf("--label-only (1 本だけの簡易) と --%s は同時に渡せない", f)
			}
		}
	}
	if given["round"] && o.Round < 2 {
		return errors.New("--round は 2 以上 (1 回目には付けない)")
	}
	// 回を付けないと、周の名前が前の回と同じになり、前の回の項目への判定を今回の項目への判定と取り違える
	if o.Round == 0 && (o.Prev != "" || o.Notes != "") {
		return errors.New("--prev と --notes には --round <何回目か> も要る")
	}
	if o.OnlyFixes {
		if o.Prev == "" {
			return errors.New("--only-fixes には --prev <前の回の始点>..<前の回の見た木> が要る")
		}
		if o.Mode != Normal || o.Focus != "" {
			return errors.New("--only-fixes は通常モードだけ (--strict・--adversarial・--focus のときは、変更の全体を見る)")
		}
	}
	return nil
}

// parseMixed は指定と対象が混ざった並びを読む (flag は最初の対象で読むのをやめる)。
func parseMixed(fs *flag.FlagSet, args []string) (positional []string, err error) {
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func readInto(dst *string, path, flagName string) error {
	if path == "" {
		return nil
	}
	if *dst != "" {
		return fmt.Errorf("%s と %s-file は片方だけ渡す", flagName, flagName)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if *dst = strings.TrimSpace(string(b)); *dst == "" {
		return fmt.Errorf("%s は空", path)
	}
	return nil
}
