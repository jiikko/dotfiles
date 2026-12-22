package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"doctor/exitcode"
	"doctor/svc"
)

// 「診断できず」を exit code で落とさない。特に BrewErr を見ないと
// (画面に「🚨 診断できず (brew)」と「壊れた登録は見つかりませんでした」が同時に出て exit 0 になる)。
func TestSvcExitCode(t *testing.T) {
	finding := svc.Finding{}
	for _, tc := range []struct {
		name string
		rep  svc.Report
		want int
	}{
		{"候補なし", svc.Report{}, exitcode.NoFindings},
		{"候補あり", svc.Report{Findings: []svc.Finding{finding}}, exitcode.Findings},
		{"brew 台帳が取れない", svc.Report{BrewErr: `exec: "brew": executable file not found in $PATH`}, exitcode.Undiagnosed},
		{"中断", svc.Report{Interrupted: true}, exitcode.Undiagnosed},
		{"launchctl の失敗", svc.Report{StatusErr: "exit 1"}, exitcode.Undiagnosed},
		{"未診断あり", svc.Report{Undiagnosed: []svc.Undiagnosed{{}}}, exitcode.Undiagnosed},
		{"読めないディレクトリ", svc.Report{DirErrs: []string{"permission denied"}}, exitcode.Undiagnosed},
		// 2 が 1 より優先する: 「候補が 1 件あった」より「一部を検査できなかった」の方が重い
		{"候補あり + brew 台帳が取れない", svc.Report{Findings: []svc.Finding{finding}, BrewErr: "x"}, exitcode.Undiagnosed},
	} {
		if got := svcExitCode(tc.rep); got != tc.want {
			t.Errorf("%s: got=%d want=%d", tc.name, got, tc.want)
		}
	}
}

// text と -json の**どちらの経路でも**同じ終了コードを返す。
// -json が return で判定を飛ばすと困る。emit は出力の分岐の外で終了コードを決めるので、
// この性質は構造で守られている (この test はそれが崩れたら red になる)。
func TestSvcEmitReturnsSameExitCodeForBothOutputs(t *testing.T) {
	for _, rep := range []svc.Report{
		{},
		{Findings: []svc.Finding{{}}},
		{BrewErr: `exec: "brew": executable file not found in $PATH`},
		{Interrupted: true, Findings: []svc.Finding{{}}},
	} {
		var text, js, errBuf bytes.Buffer
		gotText := emit(rep, false, &text, &errBuf)
		gotJSON := emit(rep, true, &js, &errBuf)
		if gotText != gotJSON {
			t.Errorf("text=%d json=%d で食い違う: %+v", gotText, gotJSON, rep)
		}
		if want := svcExitCode(rep); gotText != want {
			t.Errorf("emit が判定を通っていない: got=%d want=%d", gotText, want)
		}
		if text.Len() == 0 || js.Len() == 0 {
			t.Errorf("出力が空: text=%d json=%d", text.Len(), js.Len())
		}
	}
	// エンコードに失敗したら 3 (出力先が書けない)
	if got := emit(svc.Report{}, true, failWriter{}, io.Discard); got != exitcode.EnvFailure {
		t.Errorf("JSON のエンコード失敗が %d (want %d)", got, exitcode.EnvFailure)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// 無害化が Finding を落としたら「診断できず」へ倒す (diskdoctor と同じ規律)。
// 落とす理由は「提示するコマンドが別のファイルを指すのを避ける」ことなので、**落としたことが
// 呼び出し側に見えなければ、候補が消えたのと区別できない**。
func TestSvcEmitCountsSanitizerDropsAsUndiagnosed(t *testing.T) {
	const esc, bel = "\x1b", "\a"
	rep := svc.Report{Scanned: 1, Findings: []svc.Finding{{
		Label: "com.evil" + esc + "]52;c;cHduZWQ=" + bel, Domain: "gui/501",
		PlistPath: "/Library/LaunchAgents/evil.plist", Reasons: []string{"実行ファイルが無い"},
	}}}
	if got := svcExitCode(rep); got != exitcode.Findings {
		t.Fatalf("前提が作れていない: 無害化前の rc=%d (want %d)", got, exitcode.Findings)
	}
	var out, errBuf bytes.Buffer
	if got := emit(rep, false, &out, &errBuf); got != exitcode.Undiagnosed {
		t.Errorf("落とした Finding があるのに rc=%d (want %d)", got, exitcode.Undiagnosed)
	}
	if !strings.Contains(out.String(), "制御文字") {
		t.Errorf("落としたことが出力に残っていない: %q", out.String())
	}
	out.Reset()
	if got := emit(rep, true, &out, &errBuf); got != exitcode.Undiagnosed {
		t.Errorf("-json で落とした対象があるのに rc=%d (want %d)", got, exitcode.Undiagnosed)
	}
	// JSON に現れる失敗は stderr に重ねない。JSON は無害化する前の Finding を持つ
	out.Reset()
	errBuf.Reset()
	rep.DirErrs = []string{"元からある失敗"}
	emit(rep, true, &out, &errBuf)
	if s := errBuf.String(); !strings.HasPrefix(s, "svcdoctor: ") || !strings.Contains(s, "制御文字") || strings.Count(s, "\n") != 1 {
		t.Errorf("-json の rc=2 の理由が stderr に 1 行で出ていない: %q", s)
	}
	if s := out.String(); !strings.Contains(s, "元からある失敗") || !strings.Contains(s, `com.evil\u001b`) {
		t.Errorf("-json が無害化する前の結果を出していない: %q", s)
	}
}
