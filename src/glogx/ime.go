// 対話ブラウズ中はキー操作 (j/k/q/b 等) が主なので、起動時に IME を英数 (ABC) へ
// 切り替え、終了時に元へ戻す。現在ソースの取得・切替・反映確認はすべて macOS の
// Text Input Source Services (TIS) を直接呼び出して行う。
package main

import (
	"time"

	"oplog"
)

// macOS 標準の英数キーボードレイアウト。TIS は ID で、最後に選ばれた入力ソースの設定は名前で表す。
const (
	asciiInputSource = "com.apple.keylayout.ABC"
	asciiLayout      = "ABC"
)

// imeSwitch は TUI 起動前に取得した入力ソースを保持する。取得は read-only なので、対話表示に
// なる可能性がある時点で先に済ませても安全。ok=false は TIS が利用できない環境を表す。
type imeSwitch struct {
	prev string
	ok   bool
}

// テストで実マシンの入力ソースを変更しないための差し替え点。
var (
	lastSelectedLayout = hiToolboxLastSelectedLayout
	currentInputSource = tisCurrentSourceID
	selectInputSource  = tisSelectSourceID
)

// beginIMESwitch は現在の入力ソースを調べる。
//
// 最後に選ばれたのが英数なら、切り替えるものが無いので TIS を呼ばない。TIS の最初の呼び出しは、このプロセスを GUI のアプリとして
// LaunchServices とウィンドウサーバへ登録し終わるまで戻らず、起動の問い合わせの中で一番長い。設定の答えが TIS の答えと同じになることは
// 公開された契約ではないので、TestLastSelectedLayoutAgreesWithTIS が走ったマシンの上で見比べる。
//
// 🚨 TIS は複数の thread から同時に呼べない (TextInputSources.h の threading の節)。goroutine へ出すなら、切り替えと復元の前に終わりを待つ。
func beginIMESwitch() *imeSwitch {
	if lastSelectedLayout() == asciiLayout {
		return &imeSwitch{prev: asciiInputSource, ok: true}
	}
	prev, ok := currentInputSource()
	return &imeSwitch{prev: prev, ok: ok && prev != ""}
}

// switchInputSource は TIS で入力ソースを選択し、現在ソース ID が実際に変わったことを確認する。
// TISSelectInputSource は要求発行後すぐ返り、OS 側の反映が数 ms 遅れうるため、確認できるまで
// 最大 50ms 待つ。TIS の選択結果と現在ソース ID だけを成功判定に使う。
func switchInputSource(id string) bool {
	if !selectInputSource(id) {
		return false
	}
	for range 50 {
		if cur, ok := currentInputSource(); ok && cur == id {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

// finish は TUI 開始前に入力ソースを英数へ切り替え、終了時に元へ戻す関数を返す。
// TIS が使えない、または切替結果を確認できない場合も glogx 本体は継続し、警告だけを返す。
func (s *imeSwitch) finish() (restore func(), warn string) {
	noop := func() {}
	if s == nil {
		// 非 TTY / --no-pager では入力ソースを触らない。
		return noop, ""
	}
	if !s.ok {
		return noop, "TIS で現在の入力ソースを取得できませんでした"
	}
	if s.prev == asciiInputSource {
		return noop, ""
	}
	if !switchInputSource(asciiInputSource) {
		return noop, "TIS で英数への切替を確認できませんでした"
	}
	return func() {
		if !switchInputSource(s.prev) { // TUI は既に閉じていて画面には出せない
			oplog.Warn("入力ソース", "終了時に入力ソースが元へ戻ったことを確認できない", s.prev)
		}
	}, ""
}
