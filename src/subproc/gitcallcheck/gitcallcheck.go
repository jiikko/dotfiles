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
// 検出しない形 (字面で決まらない。review で見る):
//   - コマンド名を変数・定数で渡す (`exec.Command(gitBin, ...)`・ja-writing の oracle の LookPath で取った絶対パス)
//   - helper に "git" を渡すが、後ろに引数を続けない形 (`run("git")`。引数をどこから取るかが見えない)
//   - os.StartProcess / syscall
//   - 変数の判定は同じ関数の中の、同じ名前への代入だけを見る (別の関数・package の変数・引数で受けた値は「通していない」と数える)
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

// hardenedFuncs は git の引数に GitArgs の守りを付けて返す関数。
var hardenedFuncs = map[string]bool{"GitArgs": true, "GitRepoArgs": true, "GitArgsLazyFetch": true}

// hardenedCommands は GitArgs を内蔵した起動口。数には入れるが判定しない。
var hardenedCommands = map[string]bool{"GitCommand": true, "GitRepoCommand": true, "GitCommandLazyFetch": true}

// launchers はコマンド名を受け取る起動口と、コマンド名の引数の位置。
var launchers = map[string]int{
	"exec.Command": 0, "exec.CommandContext": 1,
	"subproc.Command": 0, "subproc.CommandContext": 1, "subproc.Output": 1,
}

// notLaunch は "git" を引数に取っても git を起こさない package。helper の判定 (後ろに引数が続く) が
// `filepath.Join(home, ".config", "git", "ignore")` や `fmt.Errorf("%s: %w", "git", err)` を拾わないように外す。
var notLaunch = map[string]bool{"fmt": true, "errors": true, "filepath": true, "path": true, "strings": true, "log": true, "slog": true}

// Scan は root の下の非テストの .go を走査する。skip に挙げた root からの相対の dir (subproc 自身など) は見ない。
func Scan(root string, skip ...string) (Result, error) {
	var res Result
	fset := token.NewFileSet()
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
		checkFile(fset, f, &res)
		return nil
	})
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

// checkFile は関数ごとに呼び出しを見る (変数の代入を同じ関数の中で探すため)。関数の外 (package の変数の初期化) の呼び出しも見る。
func checkFile(fset *token.FileSet, f *ast.File, res *Result) {
	var scopes []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			scopes = append(scopes, n)
		}
		return true
	})
	seen := map[*ast.CallExpr]bool{}
	visit := func(scope ast.Node) {
		ast.Inspect(scope, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || seen[call] {
				return true
			}
			seen[call] = true
			checkCall(fset, scope, call, res)
			return true
		})
	}
	// 内側の関数 (FuncLit) を先に見る: 外側の関数から見ると、FuncLit の中の代入まで同じ関数の代入に数えてしまう
	for i := len(scopes) - 1; i >= 0; i-- {
		visit(scopes[i])
	}
	visit(f)
}

func checkCall(fset *token.FileSet, scope ast.Node, call *ast.CallExpr, res *Result) {
	name := funcName(call.Fun)
	if hardenedCommands[lastPart(name)] && strings.Contains(name, ".") || hardenedCommands[name] {
		res.Calls++
		return
	}
	i := gitArgIndex(call)
	if i < 0 || !isLaunch(name, call, i) {
		return
	}
	res.Calls++
	if !hardenedRest(scope, call, i) {
		res.Violations = append(res.Violations, Violation{Pos: fset.Position(call.Pos()), Call: name})
	}
}

// gitArgIndex は "git" (か "/…/git") の文字列リテラルの引数の位置。無ければ -1。
func gitArgIndex(call *ast.CallExpr) int {
	for i, a := range call.Args {
		lit, ok := a.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			continue
		}
		if s == "git" || strings.HasPrefix(s, "/") && strings.HasSuffix(s, "/git") {
			return i
		}
	}
	return -1
}

// isLaunch は "git" がコマンド名として渡っているか。起動口ならコマンド名の位置か、helper なら後ろに引数が続き、
// その引数がコマンドの引数に見える (関数リテラル・複合リテラル・文字列でないリテラルを含まない) か。
func isLaunch(name string, call *ast.CallExpr, i int) bool {
	if pos, ok := launchers[name]; ok {
		return i == pos
	}
	if name == "exec.LookPath" || notLaunch[firstPart(name)] && strings.Contains(name, ".") {
		return false
	}
	if i == len(call.Args)-1 {
		return false
	}
	for _, a := range call.Args[i+1:] {
		switch a := a.(type) {
		case *ast.FuncLit, *ast.CompositeLit:
			return false
		case *ast.BasicLit:
			if a.Kind != token.STRING {
				return false
			}
		}
	}
	return true
}

// hardenedRest は "git" の後ろが、GitArgs 系の結果の展開 1 つだけか。
func hardenedRest(scope ast.Node, call *ast.CallExpr, i int) bool {
	if !call.Ellipsis.IsValid() || len(call.Args) != i+2 {
		return false
	}
	return hardenedExpr(scope, call.Args[i+1], map[string]bool{}) == guarded
}

// verdict は式の値が守られているか。self は解決中の変数そのもの (`b = append(b, x)` の右辺の b)。
type verdict int

const (
	unguarded verdict = iota
	guarded
	self
)

// hardenedExpr は式が GitArgs 系の呼び出しの結果か。append は先頭の値で決める。
// 変数は、同じ関数の中の同じ名前への代入がすべて守られた値か自分自身で、守られた値が 1 つ以上あるときだけ守られている
// (自分自身だけでは決めない: 引数で受けた値に `args = append(args, x)` と足しただけの変数を通さないため)。
func hardenedExpr(scope ast.Node, e ast.Expr, resolving map[string]bool) verdict {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return hardenedExpr(scope, e.X, resolving)
	case *ast.CallExpr:
		n := funcName(e.Fun)
		if hardenedFuncs[lastPart(n)] {
			return guarded
		}
		if n == "append" && len(e.Args) > 0 {
			return hardenedExpr(scope, e.Args[0], resolving)
		}
	case *ast.Ident:
		if resolving[e.Name] {
			return self
		}
		resolving[e.Name] = true
		defer delete(resolving, e.Name)
		sawGuarded := false
		for _, v := range assignedValues(scope, e.Name) {
			if v == nil {
				return unguarded
			}
			switch hardenedExpr(scope, v, resolving) {
			case unguarded:
				return unguarded
			case guarded:
				sawGuarded = true
			case self:
			}
		}
		if sawGuarded {
			return guarded
		}
	}
	return unguarded
}

// assignedValues は scope の中で name に代入される値。多値の代入 (`a, err := f()`) の右辺 1 つは、先頭の変数への代入だけを f() とみなす。
// 値を決められない代入 (多値の 2 つ目以降・range) は nil で返す (呼び出し側が「通していない」と数える)。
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
			default:
				vals = append(vals, nil)
			}
		}
	}
	ast.Inspect(scope, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return n == scope
		case *ast.AssignStmt:
			add(n.Lhs, n.Rhs)
		case *ast.ValueSpec:
			lhs := make([]ast.Expr, len(n.Names))
			for k, id := range n.Names {
				lhs[k] = id
			}
			add(lhs, n.Values)
		case *ast.RangeStmt:
			add([]ast.Expr{n.Key, n.Value}, nil)
		}
		return true
	})
	return vals
}

// funcName は呼び出し先を `pkg.Name` か `Name` で返す (メソッドは受け手の式を落として `.Name`)。
func funcName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			return x.Name + "." + e.Sel.Name
		}
		return "." + e.Sel.Name
	case *ast.IndexExpr:
		return funcName(e.X)
	}
	return ""
}

func lastPart(n string) string { return n[strings.LastIndex(n, ".")+1:] }

func firstPart(n string) string {
	if i := strings.Index(n, "."); i >= 0 {
		return n[:i]
	}
	return n
}
