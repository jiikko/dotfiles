package proctree

import (
	"strconv"
	"strings"
)

// ps と lsof は、名前の中の字を書き換えて返すことがある。LANG も LC_* も無い環境 (デスクトップアプリから起こした Claude Code の Bash など) では、
// ASCII 以外の字が全部書き換わる。返った行をそのまま path や名前と比べると、動いているもの・開かれているものを見落とす。
// lsof の行は元の字に戻せる (UnescapeLsofName)。ps の行は戻せないので、locale を渡して起こす (PSLocale)。

// PSLocale は、名前の列 (comm・args・command) を読むために ps を起こすとき、/usr/bin/env で渡す環境変数。
//
// 出力から戻す形にしないのは、書き換えた形 (`M-c` など) を、元からその字の並びを含む名前と見分けられないため。
// 渡しても書き換わるもの: 見えない字 (U+200B・U+200D など)・制御文字・OS の表にまだ無い字 (新しい絵文字)。
// ucomm の列は、locale によらず元のバイトで返る (macOS 27 で実測)。
const PSLocale = "LC_ALL=en_US.UTF-8"

// UnescapeLsofName は、lsof が名前に施した書き換えを元の字に戻す。
//
// lsof に UTF-8 の locale を渡して起こす形にしないのは、渡しても `\` は `\\`、タブは `\t`、見えない字は `\xNN` で返るため (lsof 4.91 で実測)。
// 戻さないもの: 他の制御文字の `^X` の形。`^` そのものは書き換えられないので、元から `^` を含む名前と見分けられない
// (ESC などを名前に含むものは、戻した名前で探しても見つからない)。
// UTF-8 でも C でもない locale (SJIS など) は想定しない: `\` が 1 つのまま返ることがあり、戻すと別の名前になる。
func UnescapeLsofName(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	simple := map[byte]byte{'\\': '\\', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		if c, ok := simple[s[i+1]]; ok {
			b.WriteByte(c)
			i++
			continue
		}
		if s[i+1] == 'x' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
