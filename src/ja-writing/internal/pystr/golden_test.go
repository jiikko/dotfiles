package pystr

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"testing"

	"ja-writing/internal/pyunicode"
	"ja-writing/oracle"
)

const goldenDir = "../../testdata/golden"

// decode は記録の文字列 (JSON の文字列か、サロゲートを含むときの {"ws": [cp...]}) を WTF-8 の文字列にする。
func decode(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var ws struct {
		WS []rune `json:"ws"`
	}
	if err := json.Unmarshal(raw, &ws); err != nil || ws.WS == nil {
		t.Fatalf("記録の文字列を読めません: %s", raw)
	}
	return pyunicode.FromRunes(ws.WS)
}

func decodeAll(t *testing.T, raws []json.RawMessage) []string {
	out := make([]string, len(raws))
	for i, r := range raws {
		out[i] = decode(t, r)
	}
	return out
}

func TestMatchesPythonStr(t *testing.T) {
	var g oracle.PystrGolden
	if err := oracle.ReadGolden(goldenDir, oracle.PystrFile, &g); err != nil {
		t.Fatalf("make golden で記録を作る: %v", err)
	}
	if len(g.Cases) < 1000 {
		t.Fatalf("記録が %d 件しかない", len(g.Cases))
	}
	var withChars, withSurrogate, multiLine, blank int
	for _, c := range g.Cases {
		s := decode(t, c.S)
		q := func(name string) string { return name + "(" + string(c.S) + ")" }
		if got := Len(s); got != c.Len {
			t.Fatalf("%s = %d、Python は %d", q("Len"), got, c.Len)
		}
		for _, p := range []struct {
			name      string
			got, want bool
		}{
			{"IsSpace", IsSpace(s), c.IsSpace}, {"IsAlpha", IsAlpha(s), c.IsAlpha}, {"IsAlnum", IsAlnum(s), c.IsAlnum},
			{"IsDecimal", IsDecimal(s), c.IsDecimal}, {"IsDigit", IsDigit(s), c.IsDigit}, {"IsNumeric", IsNumeric(s), c.IsNumeric},
			{"IsBlank", IsBlank(pyunicode.Runes(s)), decode(t, c.Strip) == ""},
		} {
			if p.got != p.want {
				t.Fatalf("%s = %v、Python は %v", q(p.name), p.got, p.want)
			}
		}
		for _, p := range []struct {
			name      string
			got, want string
		}{{"Strip", Strip(s), decode(t, c.Strip)}, {"LStrip", LStrip(s), decode(t, c.LStrip)}, {"RStrip", RStrip(s), decode(t, c.RStrip)}} {
			if p.got != p.want {
				t.Fatalf("%s = %q、Python は %q", q(p.name), p.got, p.want)
			}
		}
		if got, want := SplitLines(s, false), decodeAll(t, c.Lines); !slices.Equal(got, want) {
			t.Fatalf("%s = %q、Python は %q", q("SplitLines"), got, want)
		}
		if got, want := SplitLines(s, true), decodeAll(t, c.LinesKeep); !slices.Equal(got, want) {
			t.Fatalf("%s = %q、Python は %q", q("SplitLines(keepends)"), got, want)
		}
		if len(c.Lines) > 1 {
			multiLine++
		}
		if c.IsSpace {
			blank++
		}
		if len(pyunicode.Runes(s)) != c.Len {
			t.Fatalf("記録の len %d と文字列の字数 %d が違う", c.Len, len(pyunicode.Runes(s)))
		}
		for _, r := range pyunicode.Runes(s) {
			if r >= 0xD800 && r <= 0xDFFF {
				withSurrogate++
				break
			}
		}
		if c.Chars != nil {
			withChars++
			chars := decode(t, c.Chars)
			for _, p := range []struct {
				name      string
				got, want string
			}{
				{"StripChars", StripChars(s, chars), decode(t, c.StripChars)},
				{"LStripChars", LStripChars(s, chars), decode(t, c.LStripChars)},
				{"RStripChars", RStripChars(s, chars), decode(t, c.RStripChars)},
			} {
				if p.got != p.want {
					t.Fatalf("%s(%q) = %q、Python は %q", q(p.name), chars, p.got, p.want)
				}
			}
		}
	}
	// 記録が空振り (全部が 1 行・chars なし・サロゲートなし・空白だけの列なし) でないこと
	if withChars < 500 || withSurrogate < 20 || multiLine < 100 || blank < 20 {
		t.Fatalf("記録の偏り: chars つき %d・サロゲートを含む %d・複数行 %d・空白だけ %d", withChars, withSurrogate, multiLine, blank)
	}
}

func TestSplitLinesSeparators(t *testing.T) {
	// \x1f は isspace だが行の区切りではなく、\x1c〜\x1e は区切り (Python の str.splitlines の定義)。
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"a\x1fb", []string{"a\x1fb"}}, {"a\x1cb", []string{"a", "b"}}, {"a\r\nb", []string{"a", "b"}}, {"a\n\rb", []string{"a", "", "b"}},
		{"", nil}, {"\n", []string{""}}, {"a\n", []string{"a"}}, {"a\u2028b\u2029c\u0085d", []string{"a", "b", "c", "d"}},
	} {
		if got := SplitLines(c.in, false); !slices.Equal(got, c.want) {
			t.Errorf("SplitLines(%q) = %q、期待 %q", c.in, got, c.want)
		}
	}
}

func TestFloatMatchesPythonFloat(t *testing.T) {
	var g oracle.PystrGolden
	if err := oracle.ReadGolden(goldenDir, oracle.PystrFile, &g); err != nil {
		t.Fatalf("make golden で記録を作る: %v", err)
	}
	var accepted, rejected, special int
	for _, c := range g.Floats {
		s := pyunicode.FromRunes(c.S)
		got, ok := Float(s)
		if ok != (c.Result != nil) {
			t.Fatalf("Float(%q) の受け入れ %v、Python は %v", s, ok, c.Result != nil)
		}
		if !ok {
			rejected++
			continue
		}
		accepted++
		var want float64
		switch *c.Result {
		case "inf":
			want = math.Inf(1)
		case "-inf":
			want = math.Inf(-1)
		case "nan":
			if !math.IsNaN(got) {
				t.Fatalf("Float(%q) = %v、Python は nan", s, got)
			}
			special++
			continue
		default:
			v, err := strconv.ParseFloat(*c.Result, 64)
			if err != nil {
				t.Fatalf("記録の %q を読めません: %v", *c.Result, err)
			}
			want = v
		}
		if math.IsInf(want, 0) {
			special++
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("Float(%q) = %v、Python は %v", s, got, want)
		}
	}
	if accepted < 400 || rejected < 1000 || special < 10 {
		t.Fatalf("記録の偏り: 受けた %d・受けない %d・inf と nan %d (空振り)", accepted, rejected, special)
	}
}

func TestDecimalIntReadsOnlyDecimalDigits(t *testing.T) {
	for in, want := range map[string]int{"0": 0, "12": 12, "٢٠٢٦": 2026, "１０": 10, "𝟏𝟐": 12, "007": 7} {
		if got, ok := DecimalInt(in); !ok || got != want {
			t.Errorf("DecimalInt(%q) = %d, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "-1", "+1", " 1", "1_0", "1.5", "²", "日", "99999999999999999999"} {
		if _, ok := DecimalInt(in); ok {
			t.Errorf("DecimalInt(%q) を受けた", in)
		}
	}
}
