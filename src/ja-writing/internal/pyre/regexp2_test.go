package pyre

import "testing"

// 利用者が書いたパターンを受ける所は、Compile の誤りで断る。regexp2 に直せないパターンも、初めて使うときの panic ではなく、Compile の誤りになる。
func TestCompileReportsPatternsRegexp2CannotBuild(t *testing.T) {
	if _, err := Compile(`a{4294967294}`, 0); err == nil {
		t.Error("regexp2 が組めない繰り返しの回数を、Compile が誤りにしない")
	}
}
