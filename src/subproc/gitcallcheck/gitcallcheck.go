// Package gitcallcheck は「src/ の Go が git を起こすのに subproc.GitArgs 系を通し忘れる」を止める検査の本体。
// 入口は tests/scripts/test_git_calls_hardened.sh (cmd/gitcallcheck を起こす)。
//
// なぜ: 開いた repo の `.git/config` の `core.fsmonitor=<cmd>` などは、status のたびにそのコマンドを走らせる。
// GitArgs がそれを止める引数を付けるので、git の起動はすべてそれを通す。
//
// なぜ字句 (grep) でなく構文木で見るか: 起動口 (exec.Command) だけでなく、コマンド名を受け取る helper
// (tmpclean の runOK(ctx, d, okRC, "git", args...)) に "git" を渡す形もある。そこでは GitArgs の結果を
// 別の行で変数に受けてから展開するので、行の中に GitArgs( があるかでは決まらない。
//
// 脅威モデル: うっかりの通し忘れを止める。意図的な迂回は対象外。
//
// 変数の判定は保守的な側に倒す: 外側の関数 (FuncDecl か、関数リテラルを入れた package の変数の宣言 1 つ。中の関数リテラルも含む) の中の、
// 同じ名前への代入・引数・名前付きの返り値を、スコープを区別せずに全部集め、全部が守られた値か自分自身 (`b = append(b, x)`) で、守られた値が 1 つ以上あるときだけ通す。
// 引数・名前付きの返り値は値を決められないので「通していない」に数える (条件つきで GitArgs に通した引数を通さないため)。
// 値の無い宣言 (`var a []string`) は後の代入で決めるが、自分自身への append と組むと素の値を積めるので「通していない」に数える。
// 同じ package の変数と同じ名前は「通していない」に数える (代入が別の関数・別のファイルにありうる)。
//
// 通しているのに赤になる形 (書き換えて通す):
//   - GitArgs の結果の前に足す (`append([]string{"-C", dir}, a...)`) → 足す引数を GitArgs に渡す (`GitArgs("-C", dir, ...)`)
//   - GitArgs を自前の関数で包む → 呼び出しの側で subproc.GitArgs を通す
//   - 別の関数・別の goroutine の引数で受けた値を使う、または同じ外側の関数の別の場所 (別のブロック・関数リテラルの引数) で
//     同じ名前を素の値に使う (`var out []string; out = append(out, n)` の積み上げを含む) → どちらかに別の名前を付ける
//   - subproc を dot import する (呼び出し先を import の path で照合するため)
//   - GitArgs の結果を package の変数に入れて使う、または局所変数の名前が同じ package の変数と同じ → 局所変数に別の名前を付ける
//   - `var a []string` で宣言した変数に `a = append(a, …)` がある (GitArgs・GitRepoArgs の結果に後から足す形も含む) →
//     宣言を GitArgs 系の呼び出しで初期化する (`a := subproc.GitArgs(…)`)。足す引数は GitArgs に渡すか、初期化の後に append する
//
// git を起こさないのに赤になる形: "git" で始まり、後ろに変数の値か `[]string` のリテラルが続く呼び出し
// (`fs.String("git", def, …)`・`wrapErr("git", err)`・`allow("git", []string{"status"})`)。slice で引数を受ける runner と字面で区別できない。
// "git" を変数に入れて渡す
//
// 検出しない形 (字面で決まらない。review で見る):
//   - コマンド名を変数・定数で渡す (`exec.Command(gitBin, ...)`・ja-writing の oracle の LookPath で取った絶対パス)
//   - シェル経由の起動 (`exec.Command("sh", "-c", "git status")`)
//   - "git" より前に文字列の引数がある呼び出し (`exec.Command("env", "X=1", "git", ...)`・`exec.Command("nice", "git", ...)` の
//     ラッパーを含む)。ログ (`logger.Warn("…", "cmd", "git")`)・別のコマンドの引数 (`runOK(ctx, "brew", "info", "git")`) と区別できない
//   - helper に "git" を渡すが、後ろに引数を続けない形 (`run("git")`。引数をどこから取るかが見えない)
//   - `append(argv, "git", ...)` で argv を組んでから起動する形・`exec.Cmd{Path: …}` の複合リテラル・os.StartProcess / syscall
//   - 起動の後の `cmd.Args` の書き換え・GitArgs の結果の要素の書き換え・ポインタ越しの置き換え (`*p = raw`・`addRepo(&args, dir)`)・
//     括弧つきの左辺 (`(args) = raw`)
//   - 素の値を別の変数を経由して入れる (`tmp := append(args, …)` の後に条件つきで GitArgs に通し、`args = tmp`)。
//     値の無い宣言と自分自身への append の組は、同じ変数の上でだけ見る
//   - testdata の下 (テストが build して走らせる fake を含む)・_test.go
//   - 差分を出す呼び出しの --no-textconv / --no-ext-diff の付け忘れ
package gitcallcheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Violation は GitArgs を通さずに git を起こしている呼び出し 1 件。
type Violation struct {
	Pos  token.Position
	Call string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s:%d: %s", v.Pos.Filename, v.Pos.Line, v.Call)
}

// Result は走査の結果。Files と Calls は空振りの検出 (呼び出し側の下限) に使う。
type Result struct {
	Files      int
	Calls      int
	Violations []Violation
}

// subprocPath は GitArgs 系を持つ package の import path。
const subprocPath = "subproc"

// hardenedFuncs は git の引数に GitArgs の守りを付けて返す subproc の関数。
var hardenedFuncs = map[string]bool{"GitArgs": true, "GitRepoArgs": true, "GitArgsLazyFetch": true}

// hardenedCommands は GitArgs を内蔵した subproc の起動口。数には入れるが判定しない。
var hardenedCommands = map[string]bool{"GitCommand": true, "GitRepoCommand": true, "GitCommandLazyFetch": true}

// launchers はコマンド名を受け取る起動口 (import path.名前) と、コマンド名の引数の位置。
var launchers = map[string]int{
	"os/exec.Command": 0, "os/exec.CommandContext": 1,
	subprocPath + ".Command": 0, subprocPath + ".CommandContext": 1, subprocPath + ".Output": 1,
}

// notLaunch は "git" を引数に取っても git を起こさない package。
var notLaunch = map[string]bool{
	"fmt": true, "errors": true, "path/filepath": true, "path": true, "strings": true,
	"log": true, "log/slog": true, "flag": true,
}

// Scan は root の下の非テストの .go を走査する。skip に挙げた root からの相対の dir (subproc 自身など) は見ない。
func Scan(root string, skip ...string) (Result, error) {
	var res Result
	fset := token.NewFileSet()
	byDir := map[string][]*ast.File{}
	var dirs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			name := d.Name()
			if p != root && (name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".") || contains(skip, rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		res.Files++
		// 同じ dir でも package 名が違うファイル (`//go:build ignore` の package main の生成スクリプト) は別の package として数える
		key := filepath.Dir(p) + "\x00" + f.Name.Name
		if _, ok := byDir[key]; !ok {
			dirs = append(dirs, key)
		}
		byDir[key] = append(byDir[key], f)
		return nil
	})
	for _, dir := range dirs {
		vars := packageVars(byDir[dir])
		for _, f := range byDir[dir] {
			checkFile(fset, f, vars, &res)
		}
	}
	sort.Slice(res.Violations, func(i, j int) bool {
		a, b := res.Violations[i].Pos, res.Violations[j].Pos
		if a.Filename != b.Filename {
			return a.Filename < b.Filename
		}
		return a.Line < b.Line
	})
	return res, err
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if filepath.Clean(x) == s {
			return true
		}
	}
	return false
}

// packageVars は同じ dir・同じ package 名の .go が宣言する package の変数の名前 (同じ package。_test.go は走査しないので含まない)。
func packageVars(files []*ast.File) map[string]bool {
	vars := map[string]bool{}
	for _, f := range files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, sp := range gd.Specs {
				for _, id := range sp.(*ast.ValueSpec).Names {
					vars[id.Name] = true
				}
			}
		}
	}
	return vars
}

// file は 1 ファイルの import の名前 (別名を含む) → import path と、同じ package の変数の名前。
type file struct {
	fset    *token.FileSet
	imports map[string]string
	pkgVars map[string]bool
}

func checkFile(fset *token.FileSet, f *ast.File, pkgVars map[string]bool, res *Result) {
	fl := file{fset: fset, imports: map[string]string{}, pkgVars: pkgVars}
	for _, im := range f.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		name := p[strings.LastIndex(p, "/")+1:]
		if im.Name != nil {
			name = im.Name.Name
		}
		fl.imports[name] = p
	}
	for _, decl := range f.Decls {
		// 変数を集める範囲: 関数はその FuncDecl。package の変数に入れた関数リテラルは、その変数の宣言 (ValueSpec) だけ
		scopes := []ast.Node{decl}
		if gd, ok := decl.(*ast.GenDecl); ok {
			scopes = scopes[:0]
			for _, sp := range gd.Specs {
				scopes = append(scopes, sp)
			}
		}
		for _, scope := range scopes {
			fl.inspectCalls(scope, res)
		}
	}
}

func (fl file) inspectCalls(scope ast.Node, res *Result) {
	ast.Inspect(scope, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		pkg, name := fl.callee(call.Fun)
		switch {
		case pkg == subprocPath && hardenedCommands[name]:
			res.Calls++
		case pkg == subprocPath && hardenedFuncs[name]:
			// 直下の引数 (pathspec の "git" など) は git の引数で、起動ではない。引数の中の呼び出しは見る
		default:
			fl.checkCall(scope, call, pkg, name, res)
		}
		return true
	})
}

// callee は呼び出し先を (import path, 名前) で返す。package の関数でないもの (メソッド・ローカルの関数) は path が空。
func (fl file) callee(e ast.Expr) (string, string) {
	switch e := e.(type) {
	case *ast.Ident:
		return "", e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			if p, ok := fl.imports[x.Name]; ok {
				return p, e.Sel.Name
			}
		}
		return "", e.Sel.Name
	case *ast.IndexExpr:
		return fl.callee(e.X)
	case *ast.ParenExpr:
		return fl.callee(e.X)
	}
	return "", ""
}

func (fl file) checkCall(scope ast.Node, call *ast.CallExpr, pkg, name string, res *Result) {
	i := gitArgIndex(call)
	if i < 0 || !fl.isLaunch(call, pkg, name, i) {
		return
	}
	res.Calls++
	if !fl.hardenedRest(scope, call, i) {
		res.Violations = append(res.Violations, Violation{Pos: fl.fset.Position(call.Pos()), Call: exprString(call.Fun)})
	}
}

// gitArgIndex は "git" (か "/…/git") の文字列リテラルの引数の位置。無ければ -1。
func gitArgIndex(call *ast.CallExpr) int {
	for i, a := range call.Args {
		if s, ok := stringLit(a); ok && (s == "git" || strings.HasPrefix(s, "/") && strings.HasSuffix(s, "/git")) {
			return i
		}
	}
	return -1
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// isLaunch は "git" がコマンド名として渡っているか。起動口ならコマンド名の位置か。helper なら、前に文字列の引数が無く、
// 後ろに引数が続き、その引数がコマンドの引数に見える (関数リテラル・複合リテラル・文字列でないリテラルを含まない) か。
func (fl file) isLaunch(call *ast.CallExpr, pkg, name string, i int) bool {
	if pos, ok := launchers[pkg+"."+name]; ok && pkg != "" {
		return i == pos
	}
	if notLaunch[pkg] || pkg == "os/exec" || pkg == "" && name == "append" {
		return false
	}
	if i == len(call.Args)-1 {
		return false
	}
	for _, a := range call.Args[:i] {
		if _, ok := stringLit(a); ok {
			return false
		}
	}
	for _, a := range call.Args[i+1:] {
		switch a := a.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CompositeLit:
			if !isStringSlice(a.Type) {
				return false
			}
		case *ast.BasicLit:
			if a.Kind != token.STRING {
				return false
			}
		}
	}
	return true
}

// hardenedRest は "git" の後ろが、GitArgs 系の結果 1 つ (展開するか slice のまま渡すか) だけか。
func (fl file) hardenedRest(scope ast.Node, call *ast.CallExpr, i int) bool {
	if len(call.Args) != i+2 {
		return false
	}
	return fl.hardenedExpr(scope, call.Args[i+1], map[string]bool{}) == guarded
}

// verdict は式の値が守られているか。self は解決中の変数そのもの (`b = append(b, x)` の右辺の b)。
type verdict int

const (
	unguarded verdict = iota
	guarded
	self
)

// hardenedExpr は式が GitArgs 系の呼び出しの結果か。append は先頭の値で決める。変数の決め方はパッケージの doc。
func (fl file) hardenedExpr(scope ast.Node, e ast.Expr, resolving map[string]bool) verdict {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return fl.hardenedExpr(scope, e.X, resolving)
	case *ast.CallExpr:
		pkg, name := fl.callee(e.Fun)
		if pkg == subprocPath && hardenedFuncs[name] {
			return guarded
		}
		if pkg == "" && name == "append" && len(e.Args) > 0 {
			return fl.hardenedExpr(scope, e.Args[0], resolving)
		}
	case *ast.Ident:
		if resolving[e.Name] {
			return self
		}
		resolving[e.Name] = true
		defer delete(resolving, e.Name)
		sawGuarded := false
		if fl.pkgVars[e.Name] {
			return unguarded // package の変数への代入は別の関数・別のファイルにもありうるので追わない
		}
		vals := assignedValues(scope, e.Name)
		sawZero, sawSelf := false, false
		for _, v := range vals {
			if v == nil {
				return unguarded
			}
			if v == zeroValue {
				sawZero = true
				continue
			}
			switch fl.hardenedExpr(scope, v, resolving) {
			case unguarded:
				return unguarded
			case guarded:
				sawGuarded = true
			case self:
				sawSelf = true
			}
		}
		// 値の無い宣言に自分自身への append で素の値を積める (`var a []string; a = append(a, "-C", dir)`)。守った代入が
		// 条件つきかは流れを見ないと決まらないので、この組は通さない
		if sawZero && sawSelf {
			return unguarded
		}
		if sawGuarded {
			return guarded
		}
	}
	return unguarded
}

// zeroValue は値の無い宣言 (`var a []string`) の値。扱いはパッケージの doc の変数の判定。
var zeroValue ast.Expr = &ast.Ident{Name: "zero value"}

// isStringSlice は複合リテラルの型が []string か (コマンドの引数の slice。map・構造体のリテラルは起動の引数と見ない)。
func isStringSlice(t ast.Expr) bool {
	at, ok := t.(*ast.ArrayType)
	if !ok || at.Len != nil {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	return ok && id.Name == "string"
}

// assignedValues は scope の中で name に入る値。多値の代入 (`a, err := f()`) の右辺 1 つは、先頭の変数への代入だけを f() とみなす。
// 値を決められないもの (多値の 2 つ目以降・range・引数・名前付きの返り値・受け手) は nil で返す (呼び出し側が「通していない」と数える)。
func assignedValues(scope ast.Node, name string) []ast.Expr {
	var vals []ast.Expr
	add := func(lhs []ast.Expr, rhs []ast.Expr) {
		for k, l := range lhs {
			id, ok := l.(*ast.Ident)
			if !ok || id.Name != name {
				continue
			}
			switch {
			case len(lhs) == len(rhs):
				vals = append(vals, rhs[k])
			case len(rhs) == 1 && k == 0:
				vals = append(vals, rhs[0])
			case len(rhs) == 0:
				vals = append(vals, zeroValue)
			default:
				vals = append(vals, nil)
			}
		}
	}
	fields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, id := range f.Names {
				if id.Name == name {
					vals = append(vals, nil)
				}
			}
		}
	}
	visit := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			fields(n.Recv)
		case *ast.FuncType:
			fields(n.Params)
			fields(n.Results)
		case *ast.AssignStmt:
			add(n.Lhs, n.Rhs)
		case *ast.ValueSpec:
			lhs := make([]ast.Expr, len(n.Names))
			for k, id := range n.Names {
				lhs[k] = id
			}
			add(lhs, n.Values)
		case *ast.RangeStmt:
			add([]ast.Expr{n.Key, n.Value}, []ast.Expr{nil, nil})
		}
		return true
	}
	ast.Inspect(scope, visit)
	return vals
}

// exprString は違反の表示に使う呼び出し先の字面 (`exec.CommandContext`・`runOK`・`r.Run`)。
func exprString(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprString(e.X) + "." + e.Sel.Name
	case *ast.IndexExpr:
		return exprString(e.X)
	case *ast.ParenExpr:
		return exprString(e.X)
	}
	return "?"
}
