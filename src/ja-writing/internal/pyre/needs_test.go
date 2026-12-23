package pyre

import (
	"strings"
	"testing"

	"ja-writing/internal/pyunicode"
)

// 当たる文字列は、必ず含む字の絞り込みで落とさない。1 行が 1 つの規則で、規則が余分な字を「必ず要る」に数えると当たらなくなる。
func TestNeedsNeverDropsAMatch(t *testing.T) {
	for _, c := range []struct{ name, pattern, text string }{
		{"0 回でもよい字", `漢?字`, "字"},
		{"0 回からの繰り返し", `(?:漢の){0,3}字`, "字"},
		{"選択肢の片方", `漢|字`, "字"},
		{"空の選択肢", `(?:漢|)字`, "字"},
		{"字の範囲の選択肢", `(?:漢|[一-龥])だ`, "字だ"},
		{"集合のどれか", `[漢字]だ`, "字だ"},
		{"字と範囲の混ざった集合", `[漢あ-ん]だ`, "のだ"},
		{"否定の集合", `[^漢仮]だ`, "字だ"},
		{"1 字だけの否定", `[^漢]だ`, "字だ"},
		{"否定の先読み", `(?!漢)字`, "字"},
		{"否定の後読み", `(?<!漢)字`, "字"},
		{"大小を無視する字", `(?i)a漢`, "A漢"},
		{"大小を無視する集合", `(?i)[ab]漢`, "B漢"},
		{"ASCII の外の字の大小を無視する集合", `(?i)[éà]漢`, "É漢"},
		{"グループの中だけ大小を無視する", `(?i:a)漢`, "A漢"},
		{"グループの中だけ大小を区別する", `(?i)b(?-i:a)漢`, "Ba漢"},
		{"0 回からの繰り返しの両側の字", `漢の*字`, "漢のの字"},
		{"任意の字の両側の字", `漢.字`, "漢の字"},
		{"集合の両側の字", `漢\w字`, "漢の字"},
		{"グループの両側の字", `漢(の|な)字`, "漢の字"},
		{"大小を無視する字の両側の字", `(?i)漢a字`, "漢A字"},
		{"行末の位置をはさむ 2 字", `(?m)漢$\n字`, "漢\n字"},
		{"先読みをはさむ 2 字", `漢(?=字)字`, "漢字"},
		{"先読みの中の字", `漢(?=字)`, "漢字"},
		{"後読みの中の字", `(?<=漢字)だ`, "漢字だ"},
		{"atomic の中の選択肢", `(?>漢|字)だ`, "字だ"},
		{"条件付きグループ", `(漢)?(?(1)字|仮)`, "仮"},
		{"片方だけの条件付きグループ", `(漢)?(?(1)字)だ`, "だ"},
		{"参加しなかったグループへの参照", `(?:(漢)|字)(?:\1|だ)`, "字だ"},
		{"選択肢が 2 か所", `(?:漢|字)(?:だ|です)`, "字です"},
		{"持てる数より長い語", `あいうえおかきくけこ`, "あいうえおかきくけこ"},
	} {
		m, err := MustCompile(c.pattern, 0).Search(NewText(c.text), 0, NoEnd)
		if err != nil {
			t.Fatal(err)
		}
		if m == nil {
			t.Errorf("%s: %q が %q に当たらない", c.name, c.pattern, c.text)
		}
	}
}

// 必ず含む字が無い文字列は、照合せずに外す。外さなくても答えは同じなので、照合の記録との突き合わせでは、絞り込みが外れたことに気づけない。
func TestNeedsSkipsTextsWithoutTheRequiredCharacters(t *testing.T) {
	for _, c := range []struct {
		name, pattern string
		texts         []string
	}{
		{"続く字は隣り合っている必要がある", `漢字`, []string{"", "漢", "字漢", "漢の字"}},
		{"1 回からの繰り返し", `漢+だ`, []string{"だ", "漢"}},
		{"どの選択肢の字も無い", `漢字|仮名`, []string{"漢", "名仮", "だ"}},
		{"選択肢と、その外の字", `(?:漢|仮)だ`, []string{"だ", "漢"}},
		{"集合のどの字も無い", `[漢字]だ`, []string{"だ", "字"}},
		{"先読みの字", `\w(?=漢)`, []string{"字だ"}},
		{"後読みの字", `(?<=漢)\w`, []string{"字だ"}},
		{"グループと atomic の中の字", `(漢)(?>字)`, []string{"漢", "字"}},
		{"大小を無視しても、大小の無い字は要る", `(?i)a漢`, []string{"a", "A"}},
	} {
		for _, text := range c.texts {
			p := MustCompile(c.pattern, 0)
			if m, err := p.Search(NewText(text), 0, NoEnd); err != nil || m != nil {
				t.Fatalf("%s: %q が %q に当たった (%v, %v)", c.name, c.pattern, text, m, err)
			}
			if p.forms[formSearch].re != nil {
				t.Errorf("%s: %q を %q に照合した", c.name, c.pattern, text)
			}
		}
	}
}

// 含まれるものを「含まれない」と言わない。短い文字列の全部の組で strings.Contains と比べる (\xed\xa0\x80 は 1 つだけのサロゲート)。
func TestMayContainNeverMissesASubstring(t *testing.T) {
	all := []string{""}
	for i := 0; i < len(all); i++ {
		if len(pyunicode.Runes(all[i])) == 4 {
			break
		}
		for _, r := range []string{"漢", "字", "a", "\xed\xa0\x80"} {
			all = append(all, all[i]+r)
		}
	}
	for _, whole := range all {
		text := NewText(whole)
		for _, s := range all {
			if strings.Contains(whole, s) && !text.MayContain(s) {
				t.Fatalf("%q は %q を含むのに、含まれないと言う", whole, s)
			}
		}
	}
}

// 字か、隣り合う 2 字のどれかが無い文字列は、全文を探さずに落とす。
func TestMayContainRejectsWithoutReadingTheText(t *testing.T) {
	text := NewText("設定を変える。保存する。")
	for _, s := range []string{"書", "定設", "変更", "保存しない", "設定する"} {
		if text.MayContain(s) {
			t.Errorf("%q を含みうると言う", s)
		}
	}
}
