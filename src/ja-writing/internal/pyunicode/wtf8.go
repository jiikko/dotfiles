package pyunicode

import (
	"unicode/utf8"

	"ja-writing/internal/pyfs"
)

// DecodeRuneInString は s の先頭の 1 字と、その字のバイト数を返す。utf8.DecodeRuneInString と同じだが、
// 単独のサロゲート (U+D800..U+DFFF を 3 バイトで書いたもの。WTF-8) も 1 字として読む。
// どちらの形でもない並びは (utf8.RuneError, 1) を返す (Python の str には無い入力なので、1 バイトずつ U+FFFD として読む)。s が空なら (utf8.RuneError, 0)。
func DecodeRuneInString(s string) (rune, int) { return pyfs.DecodeRune(s) }

// DecodeLastRuneInString は s の末尾の 1 字と、その字のバイト数を返す (DecodeRuneInString の末尾版)。
func DecodeLastRuneInString(s string) (rune, int) {
	r, n := utf8.DecodeLastRuneInString(s)
	if r == utf8.RuneError && n == 1 && len(s) >= 3 {
		if r3, n3 := DecodeRuneInString(s[len(s)-3:]); n3 == 3 && r3 != utf8.RuneError {
			return r3, 3
		}
	}
	return r, n
}

// IsSurrogate は r がサロゲート (U+D800..U+DFFF) かを返す。
func IsSurrogate(r rune) bool { return r >= 0xD800 && r <= 0xDFFF }

// AppendRune は r を UTF-8 で b の後ろに足す。サロゲートも 3 バイトの形で足す (utf8.AppendRune は U+FFFD にする)。
func AppendRune(b []byte, r rune) []byte {
	if IsSurrogate(r) {
		return pyfs.AppendSurrogate(b, r)
	}
	return utf8.AppendRune(b, r)
}

// AppendRunes は rs の全部を AppendRune と同じ形で b の後ろに足す。
// 日本語のほとんどを占める 3 バイトの字は、関数を呼ばずに書く (AppendRune を 1 字ずつ呼ぶ形の 2 倍を超えて速い)。
func AppendRunes(b []byte, rs []rune) []byte {
	for _, r := range rs {
		switch {
		case uint32(r) < utf8.RuneSelf:
			b = append(b, byte(r))
		case uint32(r) >= 0x800 && uint32(r) <= 0xFFFF: // サロゲートも同じ 3 バイトの形
			b = append(b, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
		default:
			b = AppendRune(b, r)
		}
	}
	return b
}

// Runes は s を 1 字ずつの列にする (単独のサロゲートも 1 字)。
// 列の大きさをバイト数で取ると日本語では 3 倍になり、字数を先に数えると走査が 1 回増えるので、短い文字列は stack に開いてから写す。
func Runes(s string) []rune {
	var short [256]rune
	if len(s) > len(short) {
		return decodeRunes(make([]rune, 0, len(s)), s)
	}
	rs := decodeRunes(short[:0], s)
	return append(make([]rune, 0, len(rs)), rs...)
}

// decodeRunes は s を DecodeRuneInString と同じ読み方で 1 字ずつ out に足す。
// ASCII と 3 バイトの字は、関数を呼ばずに読む (range も DecodeRuneInString も、ASCII の外の字ごとに関数を呼ぶ)。
func decodeRunes(out []rune, s string) []rune {
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			out = append(out, rune(c))
			i++
			continue
		}
		// E1〜EF の後ろに 80〜BF が 2 つ続けば、どの組も 1 字 (サロゲートを含む)。E0 は、続く字によっては正しい形ではないので外す
		if c > 0xE0 && c < 0xF0 && i+2 < len(s) && s[i+1]&0xC0 == 0x80 && s[i+2]&0xC0 == 0x80 {
			out = append(out, rune(c&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, n := DecodeRuneInString(s[i:])
		out = append(out, r)
		i += n
	}
	return out
}

// FromRunes は Runes の逆。
func FromRunes(rs []rune) string {
	var short [384]byte
	b := short[:0]
	if 3*len(rs) > len(short) {
		b = make([]byte, 0, 3*len(rs))
	}
	return string(AppendRunes(b, rs))
}

// RuneCount は s の字数 (Python の len(str))。
func RuneCount(s string) int {
	n := 0
	for i := 0; i < len(s); {
		_, w := DecodeRuneInString(s[i:])
		i += w
		n++
	}
	return n
}

// ValidUTF8 は s が厳密な UTF-8 (サロゲートの形を含まない) かを返す。Python の bytes.decode("utf-8") が通る入力と同じ。
func ValidUTF8(s string) bool { return utf8.ValidString(s) }
