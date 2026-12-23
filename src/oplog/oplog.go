// Package oplog は、画面を占有する道具 (glogx・treefiler・pro-con・mac-lan-manager) の運用のログを ~/Library/Logs/<道具>.log へ書く。
//
// 画面を描いている間は stdout / stderr へ出せない (表示が崩れる) ので、想定外の失敗はここへ残す。
// 書けなくても道具の操作は止めず、知らせもしない (ログは調べるための写しで、失敗を知らせると操作のたびに知らせが出る)。
package oplog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"atomicfile"
)

// Max はログのファイルの上限 (超えたら新しい方の半分だけを残す)。
const Max = 1 << 20

// Path は道具 app のログの置き場所。
func Path(app string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Logs", app+".log"), nil
}

// File は path へ 1 行ずつ追記する口。自分だけが読める権限で作る (パス・ホスト名・外部コマンドのエラーを含む)。
// 受容: 2 つのプロセスが同時に書き、片方が切り詰めた瞬間に、もう片方の行が消えることがある (調べるための写しなので)。
func File(path string) func(string) {
	var mu sync.Mutex
	return func(line string) {
		mu.Lock()
		defer mu.Unlock()
		if fi, err := os.Stat(path); err == nil && fi.Size() > Max {
			trim(path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		_ = f.Chmod(0o600) // 既に在るファイルが 0644 でも自分だけが読める形にする (O_CREATE の権限は作るときにしか効かない)
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

// trim はログの新しい方の半分 (行の頭から) だけを残す (別のファイルへ回すと、名前の変更を safefs に通す手間に見合わない)。
func trim(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if len(b) <= Max/2 { // 別のプロセスが先に切り詰めた: 添字が負になって panic し、TUI ごと落ちる
		return
	}
	keep := b[len(b)-Max/2:]
	if i := bytes.IndexByte(keep, '\n'); i >= 0 {
		keep = keep[i+1:]
	}
	_ = atomicfile.Write(path, keep, 0o600)
}

// warnMax は 1 つのプロセスが書く警告の上限。描画のたびに文面の変わる失敗が続いても、ログを溢れさせない。
const warnMax = 200

// reasonMax は理由と識別子の長さの上限 (文字数)。
const reasonMax = 500

// warner は同じ警告を 1 回だけ書く。
type warner struct {
	mu   sync.Mutex
	log  func(string)
	seen map[string]bool
}

func (w *warner) warn(now time.Time, where, reason, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.log == nil || len(w.seen) >= warnMax {
		return
	}
	// %q は制御文字と改行を escape する (1 件を 1 行に保ち、cat で読んでも端末を操作させない)
	line := fmt.Sprintf("warn %s: %q", where, clip(reason))
	if id != "" {
		line += fmt.Sprintf(" id=%q", clip(id))
	}
	if w.seen[line] {
		return
	}
	w.seen[line] = true
	stamp := now.Format("2006-01-02 15:04:05.000") + " "
	w.log(stamp + line)
	if len(w.seen) == warnMax {
		w.log(stamp + fmt.Sprintf("warn oplog: 警告が %d 件に達したので、このプロセスではこれ以上書かない", warnMax))
	}
}

func clip(s string) string {
	if r := []rune(s); len(r) > reasonMax {
		return string(r[:reasonMax]) + "…"
	}
	return s
}

// std は画面の部品 (glogx が取り込む treefiler など) が道具の名前を知らずに書くための、プロセスに 1 つの口。
var std warner

// Start は Warn の書き先を道具 app のログにする。道具の main から呼ぶ。
// 🚨 テストが通る関数 (run など) から呼ばない: 呼ばれるまで Warn は何も書かないので、テストが利用者のログを汚さない。
func Start(app string) {
	path, err := Path(app)
	if err != nil {
		return
	}
	std.start(File(path))
}

// StartTo は Warn の書き先を log にする (nil で止める)。警告が出ることを確かめるテストが、終わりに nil へ戻して使う。
func StartTo(log func(string)) { std.start(log) }

func (w *warner) start(log func(string)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log, w.seen = log, map[string]bool{}
}

// Warn は想定外の失敗を 1 行残す。where は処理の名前、reason は理由、id は追うための識別子 (パス・言語名など。無ければ "")。
// 認証情報と、開いているファイルの中身を渡さない。
func Warn(where, reason, id string) { std.warn(time.Now(), where, reason, id) }

// Failure は、部品が失敗の原因 (recover した値か error) を渡す口を、where の警告として残す関数にする。
func Failure(where string) func(id string, cause any) {
	return func(id string, cause any) { Warn(where, describe(cause), id) }
}

// describe は recover した値と、文面に入力を含みうる error を、中身を漏らさない理由の文にする。
// regexp2 の時間切れの error は照合していた入力をそのまま文面に入れるので、文面を使うのは runtime の panic だけにする。
func describe(v any) string {
	if err, ok := v.(error); ok {
		var re runtime.Error
		if errors.As(err, &re) {
			return re.Error()
		}
	}
	return fmt.Sprintf("%T", v)
}
