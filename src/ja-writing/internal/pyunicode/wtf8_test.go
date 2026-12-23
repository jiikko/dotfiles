package pyunicode

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSurrogatesRoundTripThroughWTF8(t *testing.T) {
	for _, r := range []rune{0xD7FF, 0xD800, 0xDBFF, 0xDC00, 0xDFFF, 0xE000, 0x10000, 0x10FFFF, 'a', 0} {
		b := AppendRune(nil, r)
		got, n := DecodeRuneInString(string(b))
		if got != r || n != len(b) {
			t.Errorf("U+%04X を書いて読むと U+%04X (%d バイト中 %d)", r, got, len(b), n)
		}
		last, ln := DecodeLastRuneInString(string(b))
		if last != r || ln != len(b) {
			t.Errorf("U+%04X を末尾から読むと U+%04X (%d バイト中 %d)", r, last, len(b), ln)
		}
	}
	if got := AppendRune(nil, 0xD800); string(got) != "\xed\xa0\x80" {
		t.Errorf("U+D800 の書き方 % x", got)
	}
}

func TestRunesTreatsLoneSurrogatesAsSingleCharacters(t *testing.T) {
	s := FromRunes([]rune{'a', 0xD83D, 0xDE00, 'b'})
	if utf8.ValidString(s) {
		t.Fatal("単独のサロゲートが厳密な UTF-8 として通った")
	}
	if ValidUTF8(s) {
		t.Error("ValidUTF8 がサロゲートの形を通した")
	}
	if got := Runes(s); !slices.Equal(got, []rune{'a', 0xD83D, 0xDE00, 'b'}) {
		t.Errorf("Runes = %U (2 つの単独のサロゲートは 1 つの絵文字に合わさらない)", got)
	}
	if RuneCount(s) != 4 {
		t.Errorf("RuneCount = %d、期待 4", RuneCount(s))
	}
	if RuneCount("日本語😀") != 4 {
		t.Errorf("RuneCount(日本語😀) = %d", RuneCount("日本語😀"))
	}
}

func TestInvalidBytesAreReadOneByteAtATime(t *testing.T) {
	for _, s := range []string{"\xff", "\xed\xa0", "\xed\xa0\x40", "\xc0\xaf", "\xf4\x90\x80\x80"} {
		r, n := DecodeRuneInString(s)
		if r != utf8.RuneError || n != 1 {
			t.Errorf("% x を読むと U+%04X・%d バイト", s, r, n)
		}
	}
	if r, n := DecodeRuneInString(""); r != utf8.RuneError || n != 0 {
		t.Errorf("空文字列を読むと %U・%d", r, n)
	}
}

// 断片を 2 つずつ並べて繰り返した文字列を、1 字ずつ読む DecodeRuneInString・1 字ずつ書く AppendRune と突き合わせる。
func TestRunesAndFromRunesMatchOneCharacterAtATime(t *testing.T) {
	pieces := []string{"", "a", "\x7f", "\u0080", "é", "\u07ff", "\u0800", "\u0fff", "\u1000", "日", "\ud7ff", "\ue000", "\uffff", "\U00010000", "😀", "\U0010ffff", "\uFFFD",
		"\xed\xa0\x80", "\xed\xbf\xbf", "\xed\xa0", "\xed", "\xa0", "\xff", "\xe0\x9f\xbf", "\xe6", "\xe6\x97", "\xe6\x97\xc0", "\xe6\xc0\x97", "\xf0\x9f\x98", "\xf0\x8f\xbf\xbf", "\xf4\x90\x80\x80"}
	for _, a := range pieces {
		for _, b := range pieces {
			for _, repeat := range []int{1, 40, 400} {
				s := strings.Repeat(a+b, repeat)
				var want []rune
				for i := 0; i < len(s); {
					r, n := DecodeRuneInString(s[i:])
					want = append(want, r)
					i += n
				}
				got := Runes(s)
				if !slices.Equal(got, want) {
					t.Fatalf("Runes(% x を %d 回) = %U、期待 %U", a+b, repeat, got[:min(len(got), 9)], want[:min(len(want), 9)])
				}
				var text []byte
				for _, r := range want {
					text = AppendRune(text, r)
				}
				if FromRunes(got) != string(text) {
					t.Fatalf("FromRunes(%U を %d 回) が 1 字ずつ書いた形と違う", want[:min(len(want), 9)], repeat)
				}
			}
		}
	}
}

// 文字列からは作れない値も、AppendRunes と AppendRune で同じ形になる。
func TestAppendRunesMatchesAppendRune(t *testing.T) {
	for _, r := range []rune{-1, 0, 0x7F, 0x80, 0x7FF, 0x800, 0xD7FF, 0xD800, 0xDFFF, 0xE000, 0xFFFF, 0x10000, 0x10FFFF, 0x110000, 0x7FFFFFFF} {
		if got, want := AppendRunes([]byte("前"), []rune{r, 'a'}), append(AppendRune([]byte("前"), r), 'a'); string(got) != string(want) {
			t.Errorf("AppendRunes(%#x) = % x、期待 % x", r, got, want)
		}
	}
}

func TestNormalizeKeepsLoneSurrogates(t *testing.T) {
	s := FromRunes([]rune{0xD800, 'A', 0x0300, 0xDC00})
	want := FromRunes([]rune{0xD800, 0xC0, 0xDC00})
	if got := Normalize(NFC, s); got != want {
		t.Errorf("Normalize(NFC) = %U、期待 %U", Runes(got), Runes(want))
	}
}
