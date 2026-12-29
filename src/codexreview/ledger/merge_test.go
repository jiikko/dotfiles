package ledger

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func item(id string) string {
	return "- [" + id + "] src/a.go:1 / 見出し " + id + " / P2 / 指摘 / 根拠 " + id
}

// build は「周の名前, 項目, 判定」の組から台帳を組む。
func build(t *testing.T, in Input, rounds ...[3]string) *Ledger {
	t.Helper()
	for _, r := range rounds {
		in.Outputs = append(in.Outputs, Parse(r[0], round(r[1], r[2])))
	}
	return Build(in)
}

func find(t *testing.T, l *Ledger, id string) *Entry {
	t.Helper()
	i := slices.IndexFunc(l.Entries, func(e *Entry) bool { return e.ID == id })
	if i < 0 {
		t.Fatalf("%s が台帳に無い", id)
	}
	return l.Entries[i]
}

func TestBuildFinalStatus(t *testing.T) {
	const s = "s1"
	for _, c := range []struct {
		name    string
		later   [][3]string
		design  bool
		want    Status
		split   bool
		refused bool
	}{
		{name: "判定が無ければ挙げたときのまま", want: Reported},
		{name: "最後の判定", later: [][3]string{{"e1", "なし", "- [s1-1] 確定 / a.go:1"}, {"sol", "なし", "- [s1-1] 要確認 / x"}}, want: Suspected},
		{name: "実験での確定は、読んだだけの却下で変えない", later: [][3]string{{"e1", "なし", "- [s1-1] 確定 (実験) / rc=1"}, {"sol", "なし", "- [s1-1] 却下 / a.go:1"}},
			want: Proven, split: true, refused: true},
		{name: "再現せずは状態を変えない", later: [][3]string{{"e1", "なし", "- [s1-1] 再現せず (実験。試した入力 2 本) / rc=0"}}, want: Reported},
		{name: "実験できずは状態を変えない", later: [][3]string{{"e1", "なし", "- [s1-1] 組めなかった (時計)"}}, want: Reported},
		{name: "根拠の無い確定は採らない", later: [][3]string{{"e1", "なし", "- [s1-1] 確定"}}, want: Reported, refused: true},
		{name: "根拠の無い、実験での確定は採らない", later: [][3]string{{"e1", "なし", "- [s1-1] 確定 (実験)"}}, want: Reported, refused: true},
		{name: "場所の無い却下は採らない", later: [][3]string{{"e1", "なし", "- [s1-1] 却下 / 起こらない"}}, want: Reported, refused: true},
		{name: "場所のある却下", later: [][3]string{{"e1", "なし", "- [s1-1] 却下 / src/a.go:9 が防ぐ"}}, want: Rejected},
		{name: "設計の節を根拠にした却下は、設計の反証でだけ採る", later: [][3]string{{"e1", "なし", "- [s1-1] 却下 / 設計の「失敗モード」の節で吸収する"}}, design: true, want: Rejected},
		{name: "設計の節だけでは、差分のレビューの却下にならない", later: [][3]string{{"e1", "なし", "- [s1-1] 却下 / 設計の「失敗モード」の節で吸収する"}}, want: Reported, refused: true},
		{name: "確定と却下に割れた", later: [][3]string{{"e1", "なし", "- [s1-1] 確定 / a.go:1"}, {"sol", "なし", "- [s1-1] 却下 / a.go:2"}}, want: Rejected, split: true},
		{name: "代表が台帳に無い重複は採らない", later: [][3]string{{"e1", "なし", "- [s1-1] 重複 ([s9-9]) / x"}}, want: Reported, refused: true},
		{name: "自分を代表にした重複は採らない", later: [][3]string{{"e1", "なし", "- [s1-1] 重複 ([s1-1]) / x"}}, want: Reported, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := build(t, Input{Design: c.design}, append([][3]string{{s, item("s1-1"), "なし"}}, c.later...)...)
			e := find(t, l, "s1-1")
			refused := slices.ContainsFunc(e.Steps, func(s Step) bool { return s.Refused != "" })
			if e.Final != c.want || e.Split != c.split || refused != c.refused {
				t.Fatalf("状態 %v 割れ %v 不採用 %v / want %v %v %v (%+v)", e.Final, e.Split, refused, c.want, c.split, c.refused, e.Steps)
			}
		})
	}
}

func TestBuildDuplicates(t *testing.T) {
	items := strings.Join([]string{item("s1-1"), item("s1-2"), item("s1-3")}, "\n")
	t.Run("鎖は先の 1 件へまとめる", func(t *testing.T) {
		l := build(t, Input{}, [3]string{"s1", items, "なし"}, [3]string{"e1", "なし", "- [s1-1] 重複 ([s1-2])\n- [s1-2] 重複 ([s1-3])\n- [s1-3] 確定 / a.go:1"})
		root := find(t, l, "s1-3")
		if len(root.Dups) != 2 || find(t, l, "s1-1").Rep != root || find(t, l, "s1-2").Rep != root {
			t.Fatalf("代表 %+v", root.Dups)
		}
	})
	// e1a と e1b は互いの出力を読まないので、互いの項目を代表に選び合うことがある。両方が重複のままだと、指摘が台帳から消える
	t.Run("互いを代表にしたら、1 件は残す", func(t *testing.T) {
		l := build(t, Input{}, [3]string{"s1", items, "なし"}, [3]string{"e1a", "なし", "- [s1-1] 重複 ([s1-2])"}, [3]string{"e1b", "なし", "- [s1-2] 重複 ([s1-1])"})
		a, b := find(t, l, "s1-1"), find(t, l, "s1-2")
		if a.Final != Reported || b.Final != Duplicate || b.Rep != a || len(a.Dups) != 1 {
			t.Fatalf("s1-1 %v / s1-2 %v", a.Final, b.Final)
		}
	})
	t.Run("残した 1 件は、裏取りを通っていない", func(t *testing.T) {
		in := Input{Verify: true, Verifiers: []string{"e1a", "e1b"}}
		l := build(t, in, [3]string{"s1", items, "なし"}, [3]string{"e1a", "なし", "- [s1-1] 重複 ([s1-2])"}, [3]string{"e1b", "なし", "- [s1-2] 重複 ([s1-1])"})
		if a := find(t, l, "s1-1"); a.Final != Suspected || !a.Unverified {
			t.Fatalf("状態 %v 裏取りなし %v", a.Final, a.Unverified)
		}
	})
	t.Run("輪の外から輪へ入る鎖", func(t *testing.T) {
		l := build(t, Input{}, [3]string{"s1", items, "なし"}, [3]string{"e1", "なし", "- [s1-1] 重複 ([s1-2])\n- [s1-2] 重複 ([s1-3])\n- [s1-3] 重複 ([s1-2])"})
		if got := find(t, l, "s1-2"); got.Final != Reported || len(got.Dups) != 2 {
			t.Fatalf("%v %v", got.Final, got.Dups)
		}
	})
}

func TestBuildUnverified(t *testing.T) {
	in := Input{Verify: true, Verifiers: []string{"e1a", "e1b"}}
	l := build(t, in, [3]string{"s1", item("s1-1") + "\n" + item("s1-2") + "\n" + item("s1-3"), "なし"},
		[3]string{"s2", "なし", "- [s1-2] 確定 / a.go:1"}, // 裏取りの周ではない
		[3]string{"e1a", "なし", "- [s1-1] 却下 / 根拠の場所を書き忘れた"})
	for _, id := range []string{"s1-1", "s1-2", "s1-3"} { // s1-1 は、採らなかった判定しか無い
		if e := find(t, l, id); e.Final != Suspected || !e.Unverified {
			t.Errorf("%s: 状態 %v 裏取りなし %v", id, e.Final, e.Unverified)
		}
	}
	// 実験で確かめた項目は、裏取りの周を通っていなくても確定のまま
	l = build(t, in, [3]string{"m1", "- [m1-1] a.go:1 / x / P1 / 確定 (実験) / rc=1", "なし"})
	if e := find(t, l, "m1-1"); e.Final != Proven || e.Unverified {
		t.Errorf("%+v", e)
	}
	l = build(t, Input{Verify: true, ReadOnly: []string{"s1"}}, [3]string{"s1", "- [s1-1] a.go:1 / x / P1 / 確定 (実験) / rc=1", "なし"})
	if e := find(t, l, "s1-1"); e.Final != Suspected || !e.Unverified {
		t.Errorf("読むだけの周の「確定 (実験)」: %+v", e)
	}
	l = build(t, Input{Verify: true, Mutating: []string{"m1"}}, [3]string{"m1", "- [m1-1] a.go:1 / x / P3 / 要確認 / 緑", "なし"})
	if e := find(t, l, "m1-1"); e.Final != Suspected || e.Unverified {
		t.Errorf("%+v", e)
	}
	// 裏取りの周が自分で挙げた項目は、その周の判定だけでは裏を取ったことにならない
	l = build(t, in, [3]string{"e1a", "- [e1a-1] a.go:1 / x / P1 / 確定 / a.go:2", "- [e1a-1] 確定 / a.go:3"})
	if e := find(t, l, "e1a-1"); e.Final != Suspected || !e.Unverified {
		t.Errorf("%+v", e)
	}
	// 同じ番号を 2 つの項目に付けた周では、判定がどちらのものか分からないので、番号を付け直した方は裏取りを通っていない
	l = build(t, in, [3]string{"s1", item("s1-1") + "\n- [s1-1] src/b.go:2 / 番号の重なり / P1 / 指摘 / x", "なし"}, [3]string{"e1a", "なし", "- [s1-1] 確定 / a.go:1"})
	if e := find(t, l, "s1-1"); e.Final != Confirmed || e.Unverified {
		t.Errorf("%+v", e)
	}
	if e := find(t, l, "s1-1@s1"); e.Final != Suspected || !e.Unverified {
		t.Errorf("%+v", e)
	}
	// 周の出力を手で渡す ledger では、どの周が裏取りかを知らない
	l = build(t, Input{}, [3]string{"s1", item("s1-1"), "なし"})
	if e := find(t, l, "s1-1"); e.Final != Reported || e.Unverified {
		t.Errorf("%+v", e)
	}
}

// 並列の検出の周どうしは互いの出力を渡されていないので、ほかの周の ID への判定は、番号を取り違えたもの。
func TestBuildRefusesVerdictFromBlindRound(t *testing.T) {
	l := build(t, Input{Blind: []string{"s1", "s2"}},
		[3]string{"s1", item("s1-1") + "\n" + item("s1-2"), "- [s1-2] 却下 / a.go:1 を見直した"},
		[3]string{"s2", "なし", "- [s1-1] 却下 / a.go:1\n- [k1s1-1] 確定 / a.go:2"})
	if e := find(t, l, "s1-1"); e.Final != Reported || !strings.Contains(e.Steps[1].Refused, "取り違え") {
		t.Errorf("ほかの周の項目: %+v", e.Steps)
	}
	if e := find(t, l, "s1-2"); e.Final != Rejected {
		t.Errorf("自分の項目の見直しは採る: %v", e.Final)
	}
	if len(l.Outside) != 1 || l.Outside[0].ID != "k1s1-1" {
		t.Errorf("前の回の項目への判定: %+v", l.Outside)
	}
}

func TestBuildIDCollisions(t *testing.T) {
	l := build(t, Input{},
		[3]string{"s1", item("s1-1") + "\n- [s1-1] src/b.go:2 / 番号の重なり / P1 / 指摘 / x", "なし"},
		[3]string{"e1", "- [s1-1] src/a.go:1 / 挙げ直し / P2 / 確定 (実験) / rc=1", "- [k1s1-4] 却下 / a.go:1"})
	if e := find(t, l, "s1-1"); e.Title != "見出し s1-1" || e.Final != Proven {
		t.Errorf("前の周の項目の挙げ直しは、判定として扱う: %+v", e)
	}
	if e := find(t, l, "s1-1@s1"); e.Loc != "src/b.go:2" {
		t.Errorf("同じ番号の別の項目: %+v", e)
	}
	if len(l.Entries) != 2 || len(l.Outside) != 1 || l.Outside[0].ID != "k1s1-4" {
		t.Errorf("項目 %d 件 / 今回に無い ID への判定 %+v", len(l.Entries), l.Outside)
	}
}

// どの項目の ID も、台帳にちょうど 1 度だけ、項目か重複の行として出る。
func TestMarkdownShowsEveryIDOnce(t *testing.T) {
	l := build(t, Input{Files: []string{"src/a.go"}, Verify: true, Verifiers: []string{"e1"}},
		[3]string{"s1", strings.Join([]string{item("s1-1"), item("s1-2"), item("s1-3"), item("s1-4"), item("s1-5"), item("s1-6")}, "\n"), "なし"},
		[3]string{"e1", "- [e1-1] src/a.go:7 / 新しい / P1 / 確定 (実験) / rc=1", "- [s1-1] 確定 / a.go:1\n- [s1-2] 重複 ([s1-1])\n- [s1-3] 却下 / src/a.go:4\n- [s1-5] 却下 / 起こらない\n- [s1-6] 重複 ([s1-3])"})
	md := l.Markdown(true)
	ids := regexp.MustCompile(`(?m)^(?:- |  - 重複 )\[([^\]]+)\]`).FindAllStringSubmatch(md, -1)
	var got []string
	for _, m := range ids {
		got = append(got, m[1])
	}
	if want := []string{"e1-1", "s1-1", "s1-2", "s1-4", "s1-5", "s1-3", "s1-6"}; !slices.Equal(got, want) {
		t.Errorf("行の並び %v want %v\n%s", got, want, md)
	}
	for _, want := range []string{
		"扱いを決める項目 4 件 / 却下 1 件 / 重複 2 件",
		"- [s1-4] src/a.go:1 / 見出し s1-4 / P2 / 要確認 / s1 指摘\n  - 🚨 裏取りの周の判定が無い\n",
		"🚨 e1 の「却下」は採っていない: 却下の根拠に file:line が無い",
		"- 重複 [s1-2] src/a.go:1 / 見出し s1-2: 根拠 s1-2",
		"- 🚨 src/a.go: どの周も読んだと書いていない",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("台帳に %q が無い\n%s", want, md)
		}
	}
}

func TestMarkdownShowsUnreadableOutput(t *testing.T) {
	l := Build(Input{Outputs: []Output{Parse("s1", "指摘はありません"), Parse("s2", round("a.go が変", "なし")), Parse("s3", FailedText)}})
	md := l.Markdown(true)
	for _, want := range []string{"- s1: 「新しい項目」の見出しが無い", "- s2: a.go が変", "- s3: 本文が無い (失敗した周)"} {
		if !strings.Contains(md, want) {
			t.Errorf("台帳に %q が無い\n%s", want, md)
		}
	}
}
