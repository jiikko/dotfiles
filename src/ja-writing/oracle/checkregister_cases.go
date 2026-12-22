package oracle

// 登録と原文のつながりの case (check-manage.json と check-hook.json に入る): 登録の後に変わった原文・途中で失敗した start・
// 検査の途中のほかの run・状態フォルダが決まった場所と違うときの案内・同じ原稿の 2 度目の頼み。

// manageChangedCase は、登録の後に変わった原文の run: 断る文 (--state-dir の案内・セッションにつながった登録)・--run-id・--new-run・
// 登録し直した後・改行の形だけ違う写し・別のパスの写し・記録のある実行の --run-id。
func manageChangedCase() VisCase {
	f := newFixtureCase("manage-changed")
	f.write("src.md", vSource).write("final.md", vFinal).write("copy.md", vSource).write("other.md", vOther)
	chdir(f)
	start(f, "--source", "src.md", "--run-id", "g1")
	run(f, "--source", "copy.md", "--final", "final.md")
	run(f, "--source", "other.md", "--final", "final.md", "--run-id", "g1")
	f.write("src.md", vSourceB)
	both(f, "run", "--source", "src.md", "--final", "final.md")
	run(f, "--source", "src.md", "--final", "final.md", "--run-id", "g1")
	run(f, "--source", "src.md", "--final", "final.md", "--no-record")
	run(f, "--source", "src.md", "--final", "final.md", "--new-run")
	start(f, "--source", "src.md", "--run-id", "g2")
	run(f, "--source", "other.md", "--final", "final.md", "--run-id", "g2")
	f.write("src.md", crlf(vSourceB))
	run(f, "--source", "src.md", "--final", "final.md", "--run-id", "g2")
	run(f, "--source", "src.md", "--final", "final.md")
	snapshot(f)
	// 壊れた start.json (digest が合わない) の実行 ID は、登録した原文と照らさない
	f.write(".yomiyasu/runs/g3/start.json", `{"format": "yomiyasu-check-start", "record_digest": "x", "inputs": {"source": null}}`)
	run(f, "--source", "src.md", "--final", "final.md", "--run-id", "g3")
	for _, given := range []string{"my state", "plain"} {
		f.write("doc.md", vSource)
		start(f, "--source", "doc.md", "--run-id", "h1", "--state-dir", given)
		f.write("doc.md", vOther)
		run(f, "--source", "doc.md", "--final", "final.md", "--state-dir", given)
	}
	setenv(f, "YOMIYASU_STATE_DIR", f.dir("plain"))
	run(f, "--source", "doc.md", "--final", "final.md")
	unsetenv(f, "YOMIYASU_STATE_DIR")
	f.write("doc2.md", vSource)
	start(f, "--source", "doc2.md", "--run-id", "h2", "--host", "codex", "--session", "s")
	f.write("doc2.md", vOther)
	run(f, "--source", "doc2.md", "--final", "final.md")
	snapshot(f)
	return f.done()
}

// crlf は text の改行を CRLF にしたもの (本文のハッシュは同じで、バイト列だけが違う)。
func crlf(text string) string {
	out := make([]byte, 0, len(text)+8)
	for i := range len(text) {
		if text[i] == '\n' {
			out = append(out, '\r')
		}
		out = append(out, text[i])
	}
	return string(out)
}

// manageFailedStartCase は途中で失敗した start: 写しの置き場・索引・前の登録のロックで止まっても、前の登録は有効なまま残り、
// この start が作ったものは残らず、同じ実行 ID でやり直せる。
func manageFailedStartCase() VisCase {
	f := newFixtureCase("manage-failed-start")
	f.write("src.md", vSource).write("final.md", vFinal)
	chdir(f)
	start(f, "--source", "src.md", "--run-id", "p1")
	again := func() {
		both(f, "start", "--source", "src.md", "--run-id", "p2")
		snapshot(f)
	}
	for _, blocked := range []string{".yomiyasu/inputs", ".yomiyasu/index"} {
		f.op(Op{Kind: "remove", Path: f.dir(blocked)})
		f.write(blocked, "x")
		again()
		f.op(Op{Kind: "remove", Path: f.dir(blocked)})
		f.mkdir(blocked)
	}
	f.op(Op{Kind: "monotonic", Value: "step"})
	f.write(".yomiyasu/armed/p1.lock", "")
	start(f, "--source", "src.md", "--run-id", "p2")
	f.op(Op{Kind: "monotonic"})
	f.op(Op{Kind: "remove", Path: f.dir(".yomiyasu/armed/p1.lock")})
	snapshot(f)
	run(f, "--source", "src.md", "--final", "final.md")
	again()
	return f.done()
}

// manageBusyCase は、検査の途中のほかの run (中身の無い新しい予約) で回数に空きが無い run: この run だけを断り、登録は変えない。
// 予約が消えれば通り、書き終えた記録が上限に届けば run_limit になる。
func manageBusyCase() VisCase {
	f := newFixtureCase("manage-busy")
	f.write("src.md", vSource).write("final.md", vFinal)
	chdir(f)
	start(f, "--source", "src.md", "--run-id", "y1", "--max-runs", "2")
	run(f, "--source", "src.md", "--final", "final.md")
	f.write(".yomiyasu/runs/y1/attempt-2.json", "")
	both(f, "run", "--source", "src.md", "--final", "final.md")
	hook(f, "armed_entries", []any{f.dir(".yomiyasu")}, nil)
	f.op(Op{Kind: "remove", Path: f.dir(".yomiyasu/runs/y1/attempt-2.json")})
	run(f, "--source", "src.md", "--final", "final.md")
	f.write(".yomiyasu/runs/y1/attempt-3.json", "")
	run(f, "--source", "src.md", "--final", "final.md")
	snapshot(f)
	return f.done()
}

// hookGuideCase は、登録を見つけた状態フォルダが、--state-dir を省いた check の選ぶフォルダと違うときの案内 (登録・続けさせる・未確認・
// 投稿を止める・取り出せない本文)。語の一覧の引数との順も見る。
func hookGuideCase() VisCase {
	f := newFixtureCase("hook-guide")
	f.write("src.md", vSource).write("final.md", vFinal).write("src2.md", vSourceB).write("words/allow.txt", "語\n")
	chdir(f)
	clock(f, "2026-01-01T00:00:00Z")
	args := []string{"--host", "claude-code", "--state-dir", "my state", "--words", "words"}
	event := func(name string, extra map[string]any) { hookMain(f, hookEvent(f, name, "s1", "", extra), "", args...) }
	bash := func(command string) {
		event("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	}
	hookSubmit(f, "s1", "/yomiyasu src.md", args...)
	bash("gh pr create --body \"$(cat src.md)\"")
	bash("gh pr create --body-file src.md")
	f.write("src.md", vFinal)
	event("Stop", nil)
	run(f, "--source", "src.md", "--final", "src.md", "--state-dir", "my state")
	f.write("src.md", vFinal2)
	event("Stop", nil)
	event("Stop", nil)
	snapshot(f)
	// 環境変数で同じフォルダを選ぶなら、案内に付けない
	setenv(f, "YOMIYASU_STATE_DIR", f.dir("my state"))
	hookSubmit(f, "s1", "/yomiyasu src2.md", args...)
	bash("gh pr create --body-file src2.md")
	f.op(Op{Kind: "restoreenv"})
	return f.done()
}

// hookReasonCase は続けさせる文 (_reason) を、照合の状態ごとに、状態フォルダが違うとき・同じときで直接呼ぶ (道具が変わった記録は、
// 記録の書き換えを写せない hook の再生では作れない)。
func hookReasonCase() VisCase {
	f := newFixtureCase("hook-reason")
	f.write("src.md", vSource)
	chdir(f)
	entry := map[string]any{"run_id": "r1", "targets": map[string]any{"source": map[string]any{"path": f.dir("src.md")}},
		"limits": map[string]any{"max_stop_blocks": 2}, "counters": map[string]any{"stop_blocks": 1}}
	missing := func(names ...string) []any {
		var out []any
		for _, name := range names {
			out = append(out, map[string]any{"code": "missing_check", "detail": name + " の結果がありません"})
		}
		return out
	}
	for _, v := range []map[string]any{
		{"status": "no_record"}, {"status": "final_changed"}, {"status": "tool_changed"}, {"status": "record_damaged", "message": "記録が壊れています。"},
		{"status": "incomplete", "problems": missing("diff", "lint")}, {"status": "incomplete", "problems": []any{map[string]any{"code": "check_target", "detail": "materials の target"}}},
	} {
		for _, state := range []string{"my state", ".yomiyasu"} {
			for _, replaced := range []bool{false, true} {
				f.call(Call{Module: HookModule, Function: "_reason", Args: []any{entry, f.dir("final.md"), v, f.dir()},
					Kwargs: map[string]any{"state": f.dir(state), "replaced": replaced}, Digest: true, Keep: true})
			}
		}
	}
	return f.done()
}

// hookSameFinalCase は、start --final に原稿と同じパスを渡した登録: 照合を終えた後に原稿を直しても、登録し直さない。
func hookSameFinalCase() VisCase {
	f := newFixtureCase("hook-same-final")
	f.write("src.md", vSource)
	chdir(f)
	writeArmed(f, "e1", "src.md", vSource, map[string]any{"host": "claude-code", "session_id": "s1", "status": "checked",
		"targets": map[string]any{"source": map[string]any{"path": f.dir("src.md"), "sha256": sha256Hex(vSource), "text_sha256": sha256Hex(vSource),
			"snapshot": "inputs/" + sha256Hex(vSource) + ".bin"}, "final": f.dir("src.md")}})
	f.write("src.md", vFinal)
	hookSubmit(f, "s1", "/yomiyasu src.md", "--host", "claude-code")
	snapshot(f)
	return f.done()
}

// hookAgainCase は同じ原稿をもう一度頼まれたとき: 照合を終えた登録で原稿が変わっていれば登録し直す・変わっていなければそのまま・
// 照合の途中と、原稿を直接直した登録はそのまま・別の候補のフォルダの登録はそのまま。変わった原稿のまま最終稿が書き換わった Stop は start を案内する。
func hookAgainCase() VisCase {
	f := newFixtureCase("hook-again")
	f.write("src.md", vSource).write("final.md", vFinal).write("doc.md", vSource).write("act.md", vSourceB).write("far.md", vSource).mkdir("proj/.git")
	chdir(f)
	clock(f, "2026-01-01T00:00:00Z")
	again := func(name string) { hookSubmit(f, "s1", "/yomiyasu "+name, "--host", "claude-code") }
	stop := func(session string) {
		hookMain(f, hookEvent(f, "Stop", session, "", nil), "", "--host", "claude-code")
	}
	again("src.md")
	run(f, "--source", "src.md", "--final", "final.md")
	stop("s1")
	again("src.md")
	f.write("src.md", vOther)
	f.write("final.md", vFinal2)
	stop("s1") // 原稿も最終稿も変わった: start を案内する
	again("src.md")
	snapshot(f)
	f.write("final.md", vFinal)
	stop("s1") // 検査した最終稿に戻した: checked に戻る
	again("src.md")
	snapshot(f)
	again("doc.md")
	f.write("doc.md", vFinal)
	again("doc.md")
	run(f, "--source", "doc.md", "--final", "doc.md")
	stop("s1")
	f.write("doc.md", vOther)
	again("doc.md")
	snapshot(f)
	// 上限で未確認になった登録も、変わった原稿なら登録し直す
	writeArmed(f, "u1", "act.md", vSourceB, map[string]any{"host": "claude-code", "session_id": "s1", "status": "unverified", "status_reason": "deadline", "notified": true})
	again("act.md")
	f.write("act.md", vRichSource)
	again("act.md")
	setenv(f, "CLAUDE_PROJECT_DIR", f.dir("proj"))
	writeArmedIn(f, "proj/.yomiyasu", "z1", "far.md", vSourceB, map[string]any{"host": "claude-code", "session_id": "s1", "status": "checked"})
	again("far.md")
	f.op(Op{Kind: "restoreenv"})
	snapshot(f)
	return f.done()
}

// hookLineEndCase は、改行の形だけが変わった原稿: 変わった原稿に数えない (同じ原稿をもう一度頼まれても登録し直さず、最終稿が書き換わった Stop も start を案内しない)。
func hookLineEndCase() VisCase {
	f := newFixtureCase("hook-line-end")
	f.write("src.md", vSource).write("final.md", vFinal)
	chdir(f)
	clock(f, "2026-01-01T00:00:00Z")
	stop := func() { hookMain(f, hookEvent(f, "Stop", "s1", "", nil), "", "--host", "claude-code") }
	hookSubmit(f, "s1", "/yomiyasu src.md", "--host", "claude-code")
	run(f, "--source", "src.md", "--final", "final.md")
	stop()
	f.write("src.md", crlf(vSource))
	hookSubmit(f, "s1", "/yomiyasu src.md", "--host", "claude-code")
	snapshot(f)
	f.write("final.md", vFinal2)
	stop()
	snapshot(f)
	return f.done()
}

// hookExportCase は export の写しの投稿: 自分の登録の写しは照合し、ほかの登録の写しでは止めない。
func hookExportCase() VisCase {
	f := newFixtureCase("hook-export")
	f.write("src.md", vSource).write("final.md", vFinal).write("src2.md", vSourceB)
	chdir(f)
	clock(f, "2026-01-01T00:00:00Z")
	hookSubmit(f, "s1", "/yomiyasu src2.md", "--host", "claude-code")
	start(f, "--source", "src.md", "--run-id", "e1", "--host", "claude-code", "--session", "s1")
	run(f, "--source", "src.md", "--final", "final.md")
	export(f, "--final", "final.md")
	f.write(".yomiyasu/exports/e1/hand.md", "手で書いた写し\n")
	f.write(".yomiyasu/exports/none/hand.md", "手で書いた写し\n")
	for _, name := range []string{"e1/attempt-1-" + sha256Hex(vFinal)[:12] + ".md", "e1/hand.md", "none/hand.md"} {
		hookMain(f, hookEvent(f, "PreToolUse", "s1", "", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "gh pr create --body-file .yomiyasu/exports/" + name}}), "", "--host", "claude-code")
	}
	snapshot(f)
	return f.done()
}
