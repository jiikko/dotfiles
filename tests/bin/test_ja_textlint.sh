#!/usr/bin/env bash
# src/ を丸ごと symlink する場面があるが、起こすのは ja-writing だけ (scripts/test_scope.py が次の行を読み、src/ 全体の数え上げより優先する)。
# textlint の置き場と語の一覧は、起こす bin/ja-textlint が読む。ここでは名指さないので、書かないと make test-unit がこのテストを選ばない
# test-scope: reads src/ja-writing _claude/skills/ja-writing/textlint _claude/skills/ja-writing/words
# bin/ja-textlint の自作の規則 (_claude/skills/ja-writing/textlint/rules/) を、本物の textlint を通して固定する。
#
# - ja-ai-vocabulary: 当たる語と、外すべき定着した語 (第2版・日本語版・出版・静かな・効果) の両方を、行と規則の組で完全に一致させる
#   (件数だけを見ると、外すべき語に当たって当たるべき語を落とす入れ替わりを通す)
# - 語彙は warning で、warning だけのファイルは rc 0 (textlintrc の severity は --rulesdir の規則に届かないので、規則の中で決めている)
# - 語彙の規則は書き換えない (--fix でファイルが変わらない)
# - ja-bold-not-rendered: 表示されない ** だけを指摘し、表示される太字とコードの中は見ない
# - textlint の後に ja-writing lint を掛け、rc は両方の大きい方 (表は bin/ja-textlint の冒頭)。
#   Go のある環境で ja-writing lint を飛ばして緑にならないよう、出力に ja-writing lint の行と規則名が出ることを見る
#   (go が無くビルドも無い環境では rc 3 で赤くなる。skip にはしない)
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BIN="$ROOT_DIR/bin/ja-textlint"
fails=0
ok()   { printf '✓ %s\n' "$1"; }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

if ! command -v npm >/dev/null; then
  echo "skipped: npm が無い (ja-textlint は初回に npm ci で textlint を入れる)"
  exit 77
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
# ja-textlint の作業フォルダを、このテストのどの起こし方でも実の TMPDIR へ漏らさない (末尾で残っていないことを見る)
mkdir "$work/tmpdir"
export TMPDIR="$work/tmpdir/"

cat >"$work/a.md" <<'EOF'
# 試験

新しい版では直っている。
Go の版を上げる。
第2版を読む。
日本語版と英語版がある。
出版社に送る。
残さない側に倒す。
黙って無視される。
データが静かに壊れる。
静かな部屋で読む。
1 つずつ潰していく。
時間を溶かした。
設定が効く。
効果がある。
前提が崩れる。
ただし **「拡張しやすい」は先回りの抽象で買わない** と書く。
ただし**「拡張しやすい」は先回りの抽象で買わない**と書く。
**太字**は表示される。
`**/*.go` はコードなので見ない。
版画を刷る。
体験版を配る。
第２版と第二版と第2.1版を読む。
絶版と電子版と海賊版と特別版。
効き目がある。
古い方に倒す。
処理が静かに失敗する。
潰さないように書く。
x ** 2 を計算する。
効かない設定。
別版を出す。
準備ができ次第
版を上げる。
第百版を読む。
この変更は全
版に当てる。
安定版と暫定版を出す。
準備ができ次第版を上げる。この変更は全版に当てる。
第Ⅱ版と改訂版と限定版と体験版。
初版 再版 改版 原版 出版 日本語版 無料版 有料版 試用版 製品版 完全版 縮刷版 豪華版 決定版 廉価版 普及版 通常版 絶版 電子版 海賊版 第IV版 第ⅳ版 版画 版権。
新版画面と提出版と最初版と Go 言語版。
失敗を握り潰さない。
旧版画像と流出版と検出版と高原版。
本の出版と第iv版。
設定が有効かと無効かを見る。
既定値は 30 日で、既定ではオフ。
変異を当てて確かめた。
削除の印を付ける。
発電所の表を結合して、掲載情報の表の列を読む。
表にまとめる。表の見出しと印を付ける。
EOF

rc=0
"$BIN" -f json "$work/a.md" >"$work/a.json" 2>"$work/a.err" || rc=$?
[ "$rc" -eq 1 ] || fail "error を含むファイルの rc=$rc (期待 1): $(cat "$work/a.err")"
got="$(python3 - "$work/a.json" <<'PY'
import json, sys
mine = {"ja-ai-vocabulary", "ja-bold-not-rendered"}
for f in json.load(open(sys.argv[1])):
    for m in f["messages"]:
        if m["ruleId"] in mine:
            print(m["line"], m["column"], m["ruleId"], m["severity"])
PY
)"
want="3 4 ja-ai-vocabulary 1
4 5 ja-ai-vocabulary 1
8 5 ja-ai-vocabulary 1
9 1 ja-ai-vocabulary 1
10 5 ja-ai-vocabulary 1
12 6 ja-ai-vocabulary 1
13 4 ja-ai-vocabulary 1
14 4 ja-ai-vocabulary 1
16 1 ja-ai-vocabulary 1
18 4 ja-bold-not-rendered 2
18 26 ja-bold-not-rendered 2
26 3 ja-ai-vocabulary 1
27 4 ja-ai-vocabulary 1
28 1 ja-ai-vocabulary 1
29 3 ja-bold-not-rendered 2
30 1 ja-ai-vocabulary 1
31 2 ja-ai-vocabulary 1
33 1 ja-ai-vocabulary 1
36 1 ja-ai-vocabulary 1
37 3 ja-ai-vocabulary 1
37 7 ja-ai-vocabulary 1
38 8 ja-ai-vocabulary 1
38 20 ja-ai-vocabulary 1
41 2 ja-ai-vocabulary 1
41 8 ja-ai-vocabulary 1
41 12 ja-ai-vocabulary 1
41 20 ja-ai-vocabulary 1
43 2 ja-ai-vocabulary 1
43 8 ja-ai-vocabulary 1
43 12 ja-ai-vocabulary 1
43 16 ja-ai-vocabulary 1
46 1 ja-ai-vocabulary 1
46 12 ja-ai-vocabulary 1
47 1 ja-ai-vocabulary 1
48 1 ja-ai-vocabulary 1
49 5 ja-ai-vocabulary 1
49 17 ja-ai-vocabulary 1"
if [ "$(sort <<<"$got")" = "$(sort <<<"$want")" ]; then
  ok "当たる語・外す語・表示されない太字が、行と桁と重さまで一致する (34 件)"
else
  fail "指摘が期待と違う。got:
$got"
fi

printf '黙って無視される。\n' >"$work/w.md"
cp "$work/w.md" "$work/w.orig"
rc=0
"$BIN" "$work/w.md" >"$work/w.out" 2>&1 || rc=$?
if [ "$rc" -eq 0 ] && grep -qF 'ja-ai-vocabulary' "$work/w.out"; then
  ok "語彙の指摘だけのファイルは warning を出して rc 0"
else
  fail "語彙だけのファイル: rc=$rc (期待 0 で ja-ai-vocabulary の warning): $(cat "$work/w.out")"
fi

rc=0
"$BIN" --fix "$work/w.md" >"$work/fix.out" 2>&1 || rc=$?
if cmp -s "$work/w.md" "$work/w.orig"; then
  ok "--fix でも語彙の規則は書き換えない"
else
  fail "--fix で語彙が書き換わった (rc=$rc): $(cat "$work/w.md")"
fi

# text plugin は段落全体を 1 つの Str にするので、.txt で太字の規則を走らせると表示される太字まで当たる
printf 'feat: **太字**を足す。黙って捨てない。\n' >"$work/t.txt"
rc=0
"$BIN" "$work/t.txt" >"$work/t.out" 2>&1 || rc=$?
if grep -qF 'ja-ai-vocabulary' "$work/t.out" && ! grep -qF 'ja-bold-not-rendered' "$work/t.out"; then
  ok ".txt では太字の規則を走らせない (語彙の規則は走る = ファイルは検査されている)"
else
  fail ".txt で太字の規則が出た (rc=$rc): $(cat "$work/t.out")"
fi
printf 'ただし**「x」**と書く。\n' >"$work/k.mkd"
rc=0
"$BIN" "$work/k.mkd" >"$work/k.out" 2>&1 || rc=$?
if grep -qF 'ja-bold-not-rendered' "$work/k.out"; then
  ok "markdown plugin が受ける別の拡張子 (.mkd) でも太字の規則を走らせる"
else
  fail ".mkd で太字の規則が出ない (rc=$rc): $(cat "$work/k.out")"
fi
rc=0
printf 'ただし**「x」**と書く。\n' | "$BIN" --stdin --stdin-filename x.md >"$work/s.out" 2>&1 || rc=$?
if [ "$rc" -eq 1 ] && grep -qF 'ja-bold-not-rendered' "$work/s.out"; then
  ok "標準入力でも x.md の名前なら太字の規則を走らせる"
else
  fail "標準入力 (x.md) で太字の規則が出ない (rc=$rc): $(cat "$work/s.out")"
fi

cat >"$work/d.md" <<'EOF'
<!-- textlint-disable ja-ai-vocabulary -->
黙って無視される。
<!-- textlint-enable ja-ai-vocabulary -->
EOF
rc=0
"$BIN" "$work/d.md" >"$work/d.out" 2>&1 || rc=$?
if [ "$rc" -eq 0 ] && ! grep -qF 'ja-ai-vocabulary' "$work/d.out"; then
  ok "無効化のコメントで語彙の規則を止められる"
else
  fail "無効化のコメントが効かない (rc=$rc): $(cat "$work/d.out")"
fi

# --- ja-writing lint を合わせた形 (rc の合成の表の各行) ---
jw_ran() { grep -qF "ja-writing lint: $2" "$1" && grep -qF '表現・書式の検査を実行しました' "$1"; }

# 両方とも warn だけ → rc 0。両方の指摘が出る
rc=0
"$BIN" "$work/w.md" >"$work/jw0.out" 2>"$work/jw0.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF 'ja-ai-vocabulary' "$work/jw0.out" && jw_ran "$work/jw0.out" "$work/w.md" && grep -qF 'metaphor_verb' "$work/jw0.out"; then
  ok "warn だけなら rc 0 で、textlint と ja-writing lint の両方の指摘が出る"
else
  fail "warn だけ: rc=$rc (期待 0 で両方の指摘): $(cat "$work/jw0.out" "$work/jw0.err")"
fi

# ja-writing lint の error (bold_not_rendered) → rc 1 に入る。textlint は語彙の warning だけになるよう太字の規則を止める
cat >"$work/jb.md" <<'EOF'
<!-- textlint-disable ja-bold-not-rendered -->
ただし**「x」**と書く。
<!-- textlint-enable ja-bold-not-rendered -->
EOF
rc=0
"$BIN" "$work/jb.md" >"$work/jb.out" 2>"$work/jb.err" || rc=$?
if [ "$rc" -eq 1 ] && ! grep -qF 'ja-bold-not-rendered' "$work/jb.out" && jw_ran "$work/jb.out" "$work/jb.md" && grep -qF '[ERROR] bold_not_rendered' "$work/jb.out"; then
  ok "ja-writing lint だけが error を出したときも rc 1"
else
  fail "ja-writing lint の error: rc=$rc (期待 1): $(cat "$work/jb.out" "$work/jb.err")"
fi

# ファイルを複数渡すと、ファイルごとに掛ける (作業フォルダの外のファイルにも掛ける)
rc=0
"$BIN" "$work/w.md" "$work/jb.md" >"$work/jm.out" 2>"$work/jm.err" || rc=$?
if [ "$rc" -eq 1 ] && jw_ran "$work/jm.out" "$work/w.md" && jw_ran "$work/jm.out" "$work/jb.md"; then
  ok "複数のファイルにファイルごとに ja-writing lint を掛け、rc は大きい方"
else
  fail "複数のファイル: rc=$rc (期待 1): $(cat "$work/jm.out" "$work/jm.err")"
fi

# 標準入力: textlint と ja-writing lint の両方が同じ文を読む
rc=0
printf '黙って無視される。\n' | "$BIN" --stdin --stdin-filename y.md >"$work/js.out" 2>"$work/js.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF 'ja-ai-vocabulary' "$work/js.out" && jw_ran "$work/js.out" y.md && grep -qF 'metaphor_verb' "$work/js.out"; then
  ok "標準入力の文に textlint と ja-writing lint の両方を掛ける"
else
  fail "標準入力: rc=$rc: $(cat "$work/js.out" "$work/js.err")"
fi

# textlint が rc 2 (引数の誤り) でも ja-writing lint は走り、rc は 2
rc=0
"$BIN" --rule ja-textlint-no-such-rule "$work/w.md" >"$work/j2.out" 2>"$work/j2.err" || rc=$?
if [ "$rc" -eq 2 ] && jw_ran "$work/j2.out" "$work/w.md"; then
  ok "textlint が rc 2 でも ja-writing lint の指摘を出し、rc 2"
else
  fail "textlint rc 2: rc=$rc (期待 2): $(cat "$work/j2.out" "$work/j2.err")"
fi

# 入れない指定で textlint の依存が入っていない (rc 69) ときも ja-writing lint は走り、rc は 69。
# 掛けられないときの 3 (下の「補助が失敗したら」) と同じ値にしない: hook は 69 だけを記録せずに済ませる
mkdir -p "$work/nocache"
rc=0
XDG_CACHE_HOME="$work/nocache" JA_TEXTLINT_NO_INSTALL=1 "$BIN" "$work/w.md" >"$work/j3.out" 2>"$work/j3.err" || rc=$?
if [ "$rc" -eq 69 ] && jw_ran "$work/j3.out" "$work/w.md" && grep -qF 'metaphor_verb' "$work/j3.out" && grep -qF 'textlint が入っていない' "$work/j3.err"; then
  ok "textlint の依存が入っていなくても ja-writing lint の指摘を出し、rc 69"
else
  fail "依存が入っていない: rc=$rc (期待 69): $(cat "$work/j3.out" "$work/j3.err")"
fi

# ja-writing を起こせない (ビルドの失敗・JA_TEXTLINT_NO_INSTALL でビルドが無い) → textlint の指摘は出し、rc 3。
# go.mod の無い src/ja-writing を持つ木に ja-textlint を写して起こす (textlint の依存は本物の置き場を使う)
fake="$work/fake"
mkdir -p "$fake/bin/lib" "$fake/_claude/skills/ja-writing" "$fake/src/ja-writing"
cp "$ROOT_DIR/bin/ja-textlint" "$ROOT_DIR/bin/ja-writing" "$fake/bin/"
cp "$ROOT_DIR/bin/lib/go_autobuild.zsh" "$ROOT_DIR/bin/lib/ja_textlint_targets.cjs" "$fake/bin/lib/"
ln -s "$ROOT_DIR/_claude/skills/ja-writing/textlint" "$fake/_claude/skills/ja-writing/textlint"
for mode in build no-install; do
  rc=0
  if [ "$mode" = build ]; then
    "$fake/bin/ja-textlint" "$work/w.md" >"$work/jf.out" 2>"$work/jf.err" || rc=$?
  else
    JA_TEXTLINT_NO_INSTALL=1 "$fake/bin/ja-textlint" "$work/w.md" >"$work/jf.out" 2>"$work/jf.err" || rc=$?
  fi
  if [ "$rc" -eq 3 ] && grep -qF 'ja-ai-vocabulary' "$work/jf.out" && ! grep -qF 'ja-writing lint: ' "$work/jf.out" \
    && grep -qF 'ja-writing lint を掛けられない' "$work/jf.err"; then
    ok "ja-writing を起こせない ($mode) ときは textlint の指摘を出して rc 3"
  else
    fail "ja-writing を起こせない ($mode): rc=$rc (期待 3): $(cat "$work/jf.out" "$work/jf.err")"
  fi
done

# textlint だけで終える形: 出力の形の指定 (-f json) と --fix。標準出力に ja-writing lint を混ぜず、標準エラーに理由を出す
rc=0
"$BIN" -f json "$work/w.md" >"$work/jj.out" 2>"$work/jj.err" || rc=$?
if [ "$rc" -eq 0 ] && python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$work/jj.out" && ! grep -qF 'ja-writing lint: ' "$work/jj.out" \
  && grep -qF 'ja-writing lint は掛けない' "$work/jj.err"; then
  ok "-f json の出力は textlint の JSON だけで、ja-writing lint を掛けない旨を標準エラーに出す"
else
  fail "-f json: rc=$rc: $(cat "$work/jj.out" "$work/jj.err")"
fi
if ! grep -qF 'ja-writing lint: ' "$work/fix.out" && grep -qF 'ja-writing lint は掛けない' "$work/fix.out"; then
  ok "--fix では ja-writing lint を掛けない旨を出す"
else
  fail "--fix の出力: $(cat "$work/fix.out")"
fi

# textlint の対象でない拡張子には ja-writing lint を掛けない (textlint も見ないので rc 0 のまま)。掛けなかった件数を出す
printf '// ただし**「x」**と書く。\n' >"$work/m.go"
rc=0
"$BIN" "$work/m.go" >"$work/jg.out" 2>"$work/jg.err" || rc=$?
if [ "$rc" -eq 0 ] && ! grep -qF 'ja-writing lint: ' "$work/jg.out" && grep -qF '掛けなかったファイル: 1 件' "$work/jg.err"; then
  ok "textlint の対象でない拡張子 (.go) には ja-writing lint を掛けず rc 0"
else
  fail ".go: rc=$rc (期待 0): $(cat "$work/jg.out" "$work/jg.err")"
fi

# textlint が ignore するファイル (cwd の .textlintignore・--ignore-path) には ja-writing lint を掛けない (textlint だけなら rc 0 のまま)。
# 同じ起動で ignore されないファイルには掛ける。中身は jb.md と同じ (textlint は何も言わず、ja-writing lint だけが error を出す)
ig="$work/ig"
mkdir -p "$ig"
cp "$work/jb.md" "$ig/cwdig.md"
cp "$work/jb.md" "$ig/pathig.md"
cp "$work/jb.md" "$ig/kept.md"
printf 'cwdig.md\n' >"$ig/.textlintignore"
printf 'pathig.md\n' >"$ig/listed"
rc=0
(cd "$ig" && "$BIN" cwdig.md) >"$work/ji1.out" 2>"$work/ji1.err" || rc=$?
if [ "$rc" -eq 0 ] && ! grep -qF 'ja-writing lint: ' "$work/ji1.out" && grep -qF 'cwdig.md は textlint の対象でない' "$work/ji1.err"; then
  ok "cwd の .textlintignore に載ったファイルには ja-writing lint を掛けず rc 0"
else
  fail ".textlintignore: rc=$rc (期待 0): $(cat "$work/ji1.out" "$work/ji1.err")"
fi
rc=0
(cd "$ig" && "$BIN" --ignore-path listed pathig.md kept.md) >"$work/ji2.out" 2>"$work/ji2.err" || rc=$?
if [ "$rc" -eq 1 ] && ! grep -qF 'ja-writing lint: pathig.md' "$work/ji2.out" && grep -qF 'pathig.md は textlint の対象でない' "$work/ji2.err" \
  && jw_ran "$work/ji2.out" kept.md && [ "$(grep -c '^ja-writing lint: ' "$work/ji2.out")" -eq 1 ]; then
  ok "--ignore-path に載ったファイルには掛けず、載っていない kept.md には掛ける (rc 1)"
else
  fail "--ignore-path: rc=$rc (期待 1): $(cat "$work/ji2.out" "$work/ji2.err")"
fi
rc=0
(cd "$ig" && "$BIN" --ignore-path listed cwdig.md) >"$work/ji3.out" 2>"$work/ji3.err" || rc=$?
if [ "$rc" -eq 1 ] && jw_ran "$work/ji3.out" cwdig.md; then
  ok "--ignore-path を渡すと cwd の .textlintignore は読まず、cwdig.md に掛ける (textlint と同じ)"
else
  fail "--ignore-path で .textlintignore を読まない: rc=$rc (期待 1): $(cat "$work/ji3.out" "$work/ji3.err")"
fi

# 値を取る textlint のオプションの値をファイルと読まない
printf 'これは普通の文です。\n' >"$work/ok.md"
rc=0
"$BIN" -c "$ROOT_DIR/_claude/skills/ja-writing/textlint/textlintrc.json" "$work/ok.md" >"$work/jc.out" 2>"$work/jc.err" || rc=$?
if [ "$(grep -c '^ja-writing lint: ' "$work/jc.out")" -eq 1 ] && jw_ran "$work/jc.out" "$work/ok.md" && ! grep -qF '掛けなかった' "$work/jc.err"; then
  ok "-c の値は ja-writing lint に渡さず、ok.md だけに掛ける"
else
  fail "-c: rc=$rc: $(cat "$work/jc.out" "$work/jc.err")"
fi
rc=0
"$BIN" -f stylish "$work/w.md" >"$work/jst.out" 2>"$work/jst.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF 'ja-ai-vocabulary' "$work/jst.out" && jw_ran "$work/jst.out" "$work/w.md"; then
  ok "-f stylish は両方を掛ける"
else
  fail "-f stylish: rc=$rc: $(cat "$work/jst.out" "$work/jst.err")"
fi
# 出力の形を指定しないとき: 避ける語が先、文の長さは件数と行だけ。件数を落とすと「文の長さの指摘は無い」と読まれる
long="$(printf 'とても長い文を書くために%.0s' 1 2 3 4 5 6 7 8 9 10)書いた。"
printf '# 見出し\n\n%s\n\n彼は東京で朝で本を読む。\n\n新しい版を出す。\n\n%s\n' "$long" "$long" >"$work/view.md"
rc=0
"$BIN" "$work/view.md" >"$work/view.out" 2>&1 || rc=$?
vocab_at=$(grep -n 'ja-ai-vocabulary' "$work/view.out" | head -1 | cut -d: -f1)
joshi_at=$(grep -n 'no-doubled-joshi' "$work/view.out" | head -1 | cut -d: -f1)
if [ "$rc" -eq 1 ] && [ -n "$vocab_at" ] && [ -n "$joshi_at" ] && [ "$vocab_at" -lt "$joshi_at" ]; then
  ok "避ける語の指摘を、前の行の別の指摘より先に出す"
else
  fail "避ける語が先に出ない: rc=$rc: $(cat "$work/view.out")"
fi
if grep -qF 'view.md: 2 件 (行 3, 9)' "$work/view.out" && ! grep -qF 'exceeds the maximum' "$work/view.out"; then
  ok "文の長さは件数と行だけを出す"
else
  fail "文の長さのまとめ: $(cat "$work/view.out")"
fi
printf '%s\n' "$long" >"$work/longonly.md"
rc=0
"$BIN" "$work/longonly.md" >"$work/lo.out" 2>&1 || rc=$?
if [ "$rc" -eq 1 ] && grep -qF 'longonly.md: 1 件 (行 1)' "$work/lo.out"; then
  ok "文の長さの指摘だけでも rc=1 で、件数を出す"
else
  fail "文の長さだけのとき: rc=$rc: $(cat "$work/lo.out")"
fi
rc=0
"$BIN" -f stylish "$work/view.md" >"$work/vs.out" 2>&1 || rc=$?
if [ "$rc" -eq 1 ] && [ "$(grep -cF 'exceeds the maximum' "$work/vs.out")" -eq 2 ] && ! grep -qF '長い文 (' "$work/vs.out"; then
  ok "-f stylish は文の長さを 1 件ずつ出す"
else
  fail "-f stylish の文の長さ: rc=$rc: $(cat "$work/vs.out")"
fi
rc=0
"$BIN" --format=json "$work/w.md" >"$work/jfj.out" 2>"$work/jfj.err" || rc=$?
if python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$work/jfj.out" && grep -qF 'ja-writing lint は掛けない' "$work/jfj.err"; then
  ok "--format=json は textlint だけ"
else
  fail "--format=json: rc=$rc: $(cat "$work/jfj.out" "$work/jfj.err")"
fi

# ja-writing lint の入力の誤り (UTF-8 で読めない) は rc 2 (掛けられない 3 ではない)
printf '\xff\xfe\x00bin' >"$work/bin.md"
rc=0
"$BIN" "$work/bin.md" >"$work/jbin.out" 2>"$work/jbin.err" || rc=$?
if [ "$rc" -eq 2 ]; then
  ok "ja-writing lint の入力の誤りは rc 2"
else
  fail "入力の誤り: rc=$rc (期待 2): $(cat "$work/jbin.out" "$work/jbin.err")"
fi

# --stdin-filename が最後で値が無くても未定義の変数で落ちない
rc=0
"$BIN" --stdin --stdin-filename </dev/null >"$work/jsn.out" 2>"$work/jsn.err" || rc=$?
if ! grep -qF 'unbound variable' "$work/jsn.err"; then
  ok "--stdin-filename の値が無くても unbound で落ちない (rc=$rc)"
else
  fail "--stdin-filename 値なし: $(cat "$work/jsn.err")"
fi

# 引数は textlint (optionator) と同じに読む: `-f=json`・`-o=FILE`・`-o FILE` は textlint だけで、標準出力に ja-writing lint を混ぜない
for form in '-f=json' '-o=OUT' '-o OUT'; do
  rm -f "$work/o.txt"
  set -- ${form/OUT/$work/o.txt}
  rc=0
  "$BIN" "$@" "$work/w.md" >"$work/jo.out" 2>"$work/jo.err" || rc=$?
  set --
  if [ "$rc" -eq 0 ] && ! grep -qF 'ja-writing lint: ' "$work/jo.out" && grep -qF 'ja-writing lint は掛けない' "$work/jo.err" \
    && { [ "$form" = '-f=json' ] && python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$work/jo.out" || [ -s "$work/o.txt" ]; }; then
    ok "$form は textlint だけを掛け、標準出力に ja-writing lint を混ぜない"
  else
    fail "$form: rc=$rc: $(cat "$work/jo.out" "$work/jo.err")"
  fi
done

# --profile は textlint の時間の表だけを出し、指摘を出さない。後ろに ja-writing lint を付けると、指摘があるのに textlint の分だけが消えて見える
rc=0
"$BIN" --profile "$work/w.md" >"$work/jp.out" 2>"$work/jp.err" || rc=$?
if ! grep -qF 'ja-writing lint: ' "$work/jp.out" && grep -qF 'textlint profile' "$work/jp.out" && grep -qF 'ja-writing lint は掛けない' "$work/jp.err"; then
  ok "--profile は textlint だけを掛け、標準出力に ja-writing lint を混ぜない"
else
  fail "--profile: rc=$rc: $(cat "$work/jp.out" "$work/jp.err")"
fi

# 標準入力が空でなければ textlint はファイルを読まないので、ファイルには掛けない (jb.md は ja-writing lint だけが error を出す)
rc=0
printf 'これは普通の文です。\n' | "$BIN" --stdin --stdin-filename s.md "$work/jb.md" >"$work/jsf.out" 2>"$work/jsf.err" || rc=$?
if [ "$rc" -eq 0 ] && jw_ran "$work/jsf.out" s.md && ! grep -qF "ja-writing lint: $work/jb.md" "$work/jsf.out"; then
  ok "--stdin とファイルを一緒に渡すと、標準入力だけに掛ける (rc 0)"
else
  fail "--stdin とファイル: rc=$rc (期待 0): $(cat "$work/jsf.out" "$work/jsf.err")"
fi

rc=0
printf 'これは普通の文です。\n' | "$BIN" --stdin --stdin-filename s.go "$work/jb.md" >"$work/jsf2.out" 2>"$work/jsf2.err" || rc=$?
if ! grep -qF 'ja-writing lint: ' "$work/jsf2.out"; then
  ok "--stdin の名前が対象外でも、一緒に渡したファイルには掛けない (rc=$rc は textlint のまま)"
else
  fail "--stdin とファイル (対象外の名前): rc=$rc: $(cat "$work/jsf2.out" "$work/jsf2.err")"
fi

# 標準入力の名前が対象でない拡張子なら掛けない
rc=0
printf 'ただし**「x」**と書く。\n' | "$BIN" --stdin --stdin-filename x.go >"$work/jsg.out" 2>"$work/jsg.err" || rc=$?
if ! grep -qF 'ja-writing lint: ' "$work/jsg.out" && grep -qF 'x.go が textlint の対象の拡張子でない' "$work/jsg.err"; then
  ok "--stdin-filename x.go の標準入力には ja-writing lint を掛けない (rc=$rc は textlint のまま)"
else
  fail "--stdin-filename x.go: rc=$rc: $(cat "$work/jsg.out" "$work/jsg.err")"
fi

# 名前に glob の文字があると textlint は別のファイル (x.md) を読む。名前のファイル ([x].md) には掛けない
gl="$work/gl"
mkdir -p "$gl"
cp "$work/jb.md" "$gl/[x].md"
cp "$work/ok.md" "$gl/x.md"
rc=0
(cd "$gl" && "$BIN" '[x].md') >"$work/jgl.out" 2>"$work/jgl.err" || rc=$?
if [ "$rc" -eq 0 ] && ! grep -qF 'ja-writing lint: [x].md' "$work/jgl.out" && grep -qF '[x].md は textlint の対象でない' "$work/jgl.err"; then
  ok "glob の文字を含む名前 ([x].md) には、textlint が読まないので掛けない (rc 0)"
else
  fail "[x].md: rc=$rc (期待 0): $(cat "$work/jgl.out" "$work/jgl.err")"
fi

# `--` の後ろの - で始まる名前もファイルとして掛ける
cp "$work/jb.md" "$gl/-d.md"
rc=0
(cd "$gl" && "$BIN" -- -d.md) >"$work/jdd.out" 2>"$work/jdd.err" || rc=$?
if [ "$rc" -eq 1 ] && jw_ran "$work/jdd.out" -d.md; then
  ok "-- の後ろの -d.md にも掛ける (rc 1)"
else
  fail "-- -d.md: rc=$rc (期待 1): $(cat "$work/jdd.out" "$work/jdd.err")"
fi

# ディスク上と大小の違う綴り (`../GL/...`) でも、textlint が読むファイルには掛ける (字面でなく実体で比べる)
cs="$work/csdir"
mkdir -p "$cs/sub"
cp "$work/jb.md" "$cs/sub/jb.md"
rc=0
(cd "$cs/sub" && "$BIN" ../SUB/jb.md) >"$work/jcs.out" 2>"$work/jcs.err" || rc=$?
if [ "$rc" -eq 1 ] && jw_ran "$work/jcs.out" ../SUB/jb.md; then
  ok "大小の違う綴り (../SUB/jb.md) でも掛ける (rc 1)"
else
  fail "../SUB/jb.md: rc=$rc (期待 1): $(cat "$work/jcs.out" "$work/jcs.err")"
fi

# stat が ENOTDIR になる名前 (x.md/) があっても、ほかのファイルには掛ける。
# x.md/ を外すときの文は Node のバージョンで分かれる (throwIfNoEntry: false で ENOTDIR を投げるバージョンは「読めない」、黙って返すバージョンは「ファイルでない」)
rc=0
(cd "$gl" && "$BIN" -- x.md/ -d.md) >"$work/jnd.out" 2>"$work/jnd.err" || rc=$?
if [ "$rc" -eq 1 ] && jw_ran "$work/jnd.out" -d.md && grep -qE 'x\.md/ (を読めない|はファイルでない)' "$work/jnd.err"; then
  ok "読めない名前 (x.md/) があってもほかのファイル (-d.md) には掛ける (rc 1)"
else
  fail "x.md/ と -d.md: rc=$rc (期待 1): $(cat "$work/jnd.out" "$work/jnd.err")"
fi

# 対象を判定する補助が失敗したら、textlint の指摘は出し、ja-writing lint は掛けずに rc 3 (偽の緑にしない)
bad="$work/badhelper"
mkdir -p "$bad/bin/lib" "$bad/_claude/skills/ja-writing"
cp "$ROOT_DIR/bin/ja-textlint" "$ROOT_DIR/bin/ja-writing" "$bad/bin/"
cp "$ROOT_DIR/bin/lib/go_autobuild.zsh" "$bad/bin/lib/"
ln -s "$ROOT_DIR/src" "$bad/src"
ln -s "$ROOT_DIR/_claude/skills/ja-writing/textlint" "$bad/_claude/skills/ja-writing/textlint"
printf 'process.exitCode = 2;\n' >"$bad/bin/lib/ja_textlint_targets.cjs"
rc=0
"$bad/bin/ja-textlint" "$work/jb.md" >"$work/jbh.out" 2>"$work/jbh.err" || rc=$?
if [ "$rc" -eq 3 ] && ! grep -qF 'ja-writing lint: ' "$work/jbh.out" && grep -qF '判定できない' "$work/jbh.err"; then
  ok "補助が失敗したら ja-writing lint を掛けずに rc 3"
else
  fail "補助の失敗: rc=$rc (期待 3): $(cat "$work/jbh.out" "$work/jbh.err")"
fi

# textlint の依存が入っていないとき: 対象でない拡張子 (.go) には掛けず、オプションがあれば引数を読めないので掛けない
rc=0
XDG_CACHE_HOME="$work/nocache" JA_TEXTLINT_NO_INSTALL=1 "$BIN" "$work/w.md" "$work/m.go" >"$work/jn.out" 2>"$work/jn.err" || rc=$?
if [ "$rc" -eq 69 ] && jw_ran "$work/jn.out" "$work/w.md" && ! grep -qF "ja-writing lint: $work/m.go" "$work/jn.out"; then
  ok "textlint の依存が入っていないときも .go には掛けない (rc 69)"
else
  fail "依存なしの .go: rc=$rc (期待 69): $(cat "$work/jn.out" "$work/jn.err")"
fi
# hook はこの形 (オプションつき) で起こす
rc=0
XDG_CACHE_HOME="$work/nocache" JA_TEXTLINT_NO_INSTALL=1 "$BIN" -f=json "$work/w.md" >"$work/jnf.out" 2>"$work/jnf.err" || rc=$?
if [ "$rc" -eq 69 ] && ! grep -qF 'ja-writing lint: ' "$work/jnf.out" && grep -qF '引数を読めず' "$work/jnf.err"; then
  ok "textlint の依存が入っていなくてオプションがあるときは掛けない (rc 69)"
else
  fail "依存なしのオプション: rc=$rc (期待 69): $(cat "$work/jnf.out" "$work/jnf.err")"
fi

# --- 依存のフォルダを入れる・見分ける経路 (ensure_textlint)。本物の npm を起こさず、偽の npm で回す ---
# 偽の npm は、作ってよい場所 (下の deps_root。実体パスを書き込む) の外で呼ばれたら、何も作らずに rc 97 で終える。
# 置き場の差し替え (XDG_CACHE_HOME) が外れる退行で、人の ~/.cache に偽物を公開しないため (差し替えが働いているかを環境変数で確かめない)
deps="$work/deps"
mkdir -p "$deps/bin" "$deps/badsum" "$deps/outside" "$deps/repo/bin/lib" "$deps/repo/_claude/skills/ja-writing" "$deps/cache"
deps_root="$(cd "$deps/cache" && pwd -P)"
cp "$ROOT_DIR/bin/ja-textlint" "$deps/repo/bin/"
ln -s "$ROOT_DIR/_claude/skills/ja-writing/textlint" "$deps/repo/_claude/skills/ja-writing/textlint"
# 対象を決める補助は「textlint だけを起こす」と答える偽物にする (本物は、入れた依存の中の textlint を読む。偽の依存には無い)
printf 'process.stdout.write(["quiet", "", "0", "", ""].join("\\0") + "\\0");\n' >"$deps/repo/bin/lib/ja_textlint_targets.cjs"
cat >"$deps/bin/npm" <<EOF
#!/bin/sh
# 偽の npm。FAKE_NPM_MODE: ok = 名乗りを出す偽の textlint を作る / nobin = 実行ファイルを作らない (npm の bin-links=false と同じ形) /
# noexec = 実行権の無い textlint を作る / fail = 途中まで入れて失敗で終わる /
# race = ok に加えて、入れ終える前に別の起動が公開した形を、隣 (FAKE_NPM_RACE_NAME) に作る。
# 本物の npm ci が断る呼ばれ方は、偽物も断る (rc 96): ci と --ignore-scripts で呼ばれ、cwd に package.json と lock が在ること。
# 標準出力にも 1 行出す (本物の npm は標準出力に書く。呼び出し元が標準エラーへ回さないと、textlint の出力の前に混ざる)
pwd -P >>"$deps/npm.calls"
case "\$(pwd -P)/" in "$deps_root"/*) ;; *) echo "偽の npm: 作ってよい場所の外で呼ばれた" >&2; exit 97 ;; esac
[ "\${1:-}" = ci ] || { echo "偽の npm: ci で呼ばれていない (\$*)" >&2; exit 96; }
case " \$* " in *" --ignore-scripts "*) ;; *) echo "偽の npm: --ignore-scripts が無い (\$*)" >&2; exit 96 ;; esac
[ -f package.json ] && [ -f package-lock.json ] || { echo "偽の npm: cwd に package.json か lock が無い" >&2; exit 96; }
ls -di . | awk '{ print \$1 }' >"$deps/npm.inode"
echo "added 1 package (偽の npm の標準出力)"
put() { mkdir -p "\$1/node_modules/.bin" && printf '#!/bin/sh\necho "偽の textlint (%s)"\n' "\$2" >"\$1/node_modules/.bin/textlint" && chmod +x "\$1/node_modules/.bin/textlint"; }
case "\${FAKE_NPM_MODE:-}" in
  ok) put . mine ;;
  nobin) mkdir -p node_modules/textlint ;;
  noexec) put . mine && chmod -x node_modules/.bin/textlint ;;
  fail) put . mine; echo "偽の npm: 途中で落ちた" >&2; exit 1 ;;
  race) put . mine && put "../\$FAKE_NPM_RACE_NAME" other ;;
  *) echo "偽の npm: FAKE_NPM_MODE が無い" >&2; exit 98 ;;
esac
EOF
printf '#!/bin/sh\nexit 1\n' >"$deps/badsum/shasum"
chmod +x "$deps/bin/npm" "$deps/badsum/shasum"

# deps_run <偽の npm の形> <置き場の名前> <入れない指定 0|1> <ja-textlint の引数>...
# 偽の repo (deps_repo) の ja-textlint を、偽の npm と、このケースだけの置き場 ($deps/cache/<名前>) で起こす。
# PATH は deps_path を頭に足したもの。deps_fullpath を入れると、PATH の全部をそれに替える (npm の無い PATH を作るとき)。
# 結果: rc・$deps/out・$deps/err・npm_calls (偽の npm が呼ばれた回数)・deps_base (依存の置き場)
deps_path="$deps/bin"
deps_fullpath=""
deps_repo="$deps/repo"
deps_shell=""
race_name=""
deps_run() {
  local mode="$1" name="$2" noinst=()
  [ "$3" = 0 ] || noinst=(JA_TEXTLINT_NO_INSTALL=1)
  shift 3
  deps_base="$deps/cache/$name/ja-textlint"
  : >"$deps/npm.calls"
  rc=0
  env -u JA_TEXTLINT_NO_INSTALL PATH="${deps_fullpath:-$deps_path:$PATH}" XDG_CACHE_HOME="$deps/cache/$name" FAKE_NPM_MODE="$mode" FAKE_NPM_RACE_NAME="$race_name" \
    ${noinst[@]+"${noinst[@]}"} ${deps_shell:+"$deps_shell"} "$deps_repo/bin/ja-textlint" "$@" >"$deps/out" 2>"$deps/err" || rc=$?
  npm_calls="$(grep -c '' "$deps/npm.calls" || true)"
}

# 偽の npm の守りそのもの
rc=0
(cd "$deps/outside" && FAKE_NPM_MODE=ok "$deps/bin/npm" ci) >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 97 ] && [ -z "$(ls -A "$deps/outside")" ]; then
  ok "偽の npm は、作ってよい場所の外では何も作らない"
else
  fail "偽の npm の守り: rc=$rc (期待 97): $(ls -A "$deps/outside")"
fi

# (対照) フォルダが無ければ入れて公開し、入れたものを起こす。ここが通ることが、下のケースが偽の npm で回っている証拠になる。
# 標準出力は全体を比べる: npm の標準出力が混ざると、最初の行をバージョンと読む呼び出し元 (scripts/ja_textlint_deps.sh) が npm の行を出す
deps_run ok fresh 0 --version
hash_name="$(ls -A "$deps_base" 2>/dev/null || true)"
if [ "$rc" -eq 0 ] && [ "$npm_calls" -eq 1 ] && [ "$(cat "$deps/out")" = '偽の textlint (mine)' ] && [[ "$hash_name" =~ ^[0-9a-f]{16}$ ]]; then
  ok "依存のフォルダが無ければ入れて公開し、入れかけを残さない (標準出力は入れた textlint の出力だけ)"
else
  fail "依存を入れる (対照): rc=$rc (期待 0) npm=$npm_calls (期待 1) 置き場の中「${hash_name}」: $(cat "$deps/out" "$deps/err")"
  hash_name=0000000000000000
fi
# 公開は、入れたフォルダの名前を変えるだけにする。写してから消す形だと、写している途中のフォルダがその名前で見え、並行の起動が「実行できない。消してから打ち直す」と読む
published_inode="$(ls -di "$deps_base/$hash_name" 2>/dev/null | awk '{ print $1 }')"
if [ -n "$published_inode" ] && [ "$published_inode" = "$(cat "$deps/npm.inode")" ]; then
  ok "公開したフォルダは、npm が入れたフォルダそのもの (名前を変えただけ)"
else
  fail "公開したフォルダが、npm の入れたフォルダと別物: inode ${published_inode:-なし} (npm が入れたフォルダは $(cat "$deps/npm.inode" 2>&1))"
fi

# 依存のフォルダの名前に何かが在って textlint を起こせない: 入れ直さずに、パスと「消してから打ち直す」を出して rc 3 で止まる。
# 入れない指定でも「入っていない」(rc 69) にしない (手で打っても入らないので、hook が記録する側に入れる)。
# 形は 5 つ: 空のフォルダ / 実行ファイルだけが無いフォルダ (bin-links=false で入れたものが公開された形) / 実行権の無い実行ファイル
# (在るかだけを見ると通り、起動で rc 126 になって消すフォルダが出ない) / フォルダでなくファイル /
# 切れた symlink (置き場を別のボリュームへ移して、移した先が無くなった形。`[ -e ]` はこれを「無い」と答える)
for shape in empty nobin noexec file link; do
  root="$deps/cache/broken-$shape/ja-textlint"
  mkdir -p "$root"
  case "$shape" in
    empty) mkdir "$root/$hash_name" ;;
    nobin) mkdir -p "$root/$hash_name/node_modules/textlint" ;;
    noexec) mkdir -p "$root/$hash_name/node_modules/.bin" && printf '#!/bin/sh\necho "偽の textlint (noexec)"\n' >"$root/$hash_name/node_modules/.bin/textlint" ;;
    file) : >"$root/$hash_name" ;;
    link) ln -s "$root/gone" "$root/$hash_name" ;;
  esac
  before="$(cd "$root" && find . | sort)"
  for noinst in 0 1; do
    deps_run ok "broken-$shape" "$noinst" --version
    if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 0 ] && grep -qF "消してから打ち直す: $root/$hash_name" "$deps/err" \
      && ! grep -qF 'textlint が入っていない' "$deps/err" && ! grep -qF '偽の textlint' "$deps/out" \
      && [ "$(cd "$root" && find . | sort)" = "$before" ]; then
      ok "起こせない依存のフォルダ (${shape}・入れない指定 $noinst) は入れ直さず、パスと消し方を出して rc 3"
    else
      fail "起こせない依存のフォルダ (${shape}・入れない指定 $noinst): rc=$rc (期待 3) npm=$npm_calls (期待 0): $(cat "$deps/out" "$deps/err")"
    fi
  done
done

# 入れたものの textlint を実行できなければ公開しない (公開すると上の「起こせないフォルダ」になり、npm の設定を直した後も入らない)。
# 実行ファイルが無い形と、在るが実行権の無い形の 2 つ
for npm_mode in nobin noexec; do
  deps_run "$npm_mode" unpublished 0 --version
  deps_left="$(ls -A "$deps_base" 2>/dev/null || true)"
  if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 1 ] && [ -z "$deps_left" ] && grep -qF 'bin-links' "$deps/err"; then
    ok "textlint を実行できない npm ci の結果 ($npm_mode) は公開せず、入れかけも残さない (rc 3)"
  else
    fail "実行できない npm ci の結果 ($npm_mode): rc=$rc (期待 3) npm=$npm_calls (期待 1) 残ったもの「${deps_left}」: $(cat "$deps/out" "$deps/err")"
  fi
done
# npm ci が失敗で終わったら、途中まで入れたものを公開せず、入れかけも残さない。入れない指定は無いので「入っていない」(rc 69) にもしない
deps_run fail unpublished 0 --version
deps_left="$(ls -A "$deps_base" 2>/dev/null || true)"
if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 1 ] && [ -z "$deps_left" ] && grep -qF 'npm ci に失敗した' "$deps/err"; then
  ok "npm ci が失敗したら、途中まで入れたものを公開せず、入れかけも残さない (rc 3)"
else
  fail "npm ci の失敗: rc=$rc (期待 3) npm=$npm_calls (期待 1) 残ったもの「${deps_left}」: $(cat "$deps/out" "$deps/err")"
fi
deps_run ok unpublished 0 --version
if [ "$rc" -eq 0 ] && grep -qxF '偽の textlint (mine)' "$deps/out"; then
  ok "公開しなかった後は、打ち直すと入る"
else
  fail "公開しなかった後の打ち直し: rc=$rc (期待 0): $(cat "$deps/out" "$deps/err")"
fi

# 入れ終える前に別の起動が公開していたら、自分の分を捨てて、公開されたものを使う (公開先の中へ入れ子で移さない)
race_name="$hash_name"
deps_run race race 0 --version
race_name=""
if [ "$rc" -eq 0 ] && [ "$npm_calls" -eq 1 ] && grep -qxF '偽の textlint (other)' "$deps/out" \
  && [ "$(ls -A "$deps_base")" = "$hash_name" ] && [ "$(ls -A "$deps_base/$hash_name")" = node_modules ]; then
  ok "別の起動が先に公開していたら、自分の分を捨てて公開されたものを使う"
else
  fail "別の起動が先に公開: rc=$rc (期待 0) npm=$npm_calls: $(ls -A "$deps_base" "$deps_base/$hash_name" 2>&1) $(cat "$deps/out" "$deps/err")"
fi

# lock の sha256 を取れないときは、依存のフォルダの名前を決めずに止まる。名前が空のまま進むと、置き場そのもの (全部の lock の依存) を
# 「消してから打ち直す」と案内する
mkdir -p "$deps/cache/nosum/ja-textlint/0123456789abcdef"
deps_path="$deps/badsum:$deps/bin"
deps_run ok nosum 0 --version
deps_path="$deps/bin"
if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 0 ] && grep -qF 'sha256 を取れない' "$deps/err" && ! grep -qF '消してから' "$deps/err"; then
  ok "lock の sha256 を取れないときは、消す案内を出さずに rc 3"
else
  fail "sha256 を取れない: rc=$rc (期待 3) npm=$npm_calls (期待 0): $(cat "$deps/out" "$deps/err")"
fi

# 入れかけのフォルダを作れないときは npm を起こさない (置き場がファイルの下を指す形)。作れなかった名前 (空) のまま進むと、
# /bin/bash (3.2) は cd "" を成功させ、呼び出し元の cwd で npm ci が走る。/bin/bash でも起こして、その形を見る
: >"$deps/cache/notdir"
for sh in "" /bin/bash; do
  [ -z "$sh" ] || [ -x "$sh" ] || continue
  deps_shell="$sh"
  deps_run ok notdir 0 --version
  deps_shell=""
  if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 0 ] && grep -qF '入れかけのフォルダを作れない' "$deps/err"; then
    ok "入れかけのフォルダを作れないときは npm を起こさずに rc 3 (${sh:-PATH の bash})"
  else
    fail "入れかけのフォルダを作れない (${sh:-PATH の bash}): rc=$rc (期待 3) npm=$npm_calls (期待 0): $(cat "$deps/out" "$deps/err")"
  fi
done

# package.json を入れかけのフォルダへ写せないときは npm を起こさない (起こすと、npm は上のフォルダを入れる先にしうる)。
# 偽の cp は package.json だけを写し損ねる (読めない・写す直前に消えた形)
mkdir -p "$deps/badcp"
cat >"$deps/badcp/cp" <<'EOF'
#!/bin/sh
for dst in "$@"; do :; done
rc=0
for f in "$@"; do
  [ "$f" != "$dst" ] || continue
  case "$f" in
    */package.json) echo "cp: $f: Permission denied (fake)" >&2; rc=1 ;;
    *) /bin/cp "$f" "$dst" || rc=1 ;;
  esac
done
exit "$rc"
EOF
chmod +x "$deps/badcp/cp"
deps_path="$deps/badcp:$deps/bin"
deps_run ok nocopy 0 --version
deps_path="$deps/bin"
deps_left="$(ls -A "$deps_base" 2>/dev/null || true)"
if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 0 ] && [ -z "$deps_left" ] && grep -qF '写せない' "$deps/err"; then
  ok "package.json を入れかけのフォルダへ写せないときは npm を起こさず、入れかけも残さない (rc 3)"
else
  fail "package.json を写せない: rc=$rc (期待 3) npm=$npm_calls (期待 0) 残ったもの「${deps_left}」: $(cat "$deps/out" "$deps/err")"
fi

# 「入っていない」(rc 69) は、入れない指定が付いていて依存のフォルダが無いときだけ。hook は rc 69 を記録しないので、ほかの「掛けられない」を 69 にすると気づけなくなる。
# 置き場の lock か規則のフォルダが欠けた checkout は、入れない指定でも rc 3
for lack in package-lock.json rules; do
  mkdir -p "$deps/lack-$lack/bin" "$deps/lack-$lack/_claude/skills/ja-writing/textlint"
  cp "$ROOT_DIR/bin/ja-textlint" "$deps/lack-$lack/bin/"
  for part in package.json package-lock.json textlintrc.json rules; do
    [ "$part" = "$lack" ] || ln -s "$ROOT_DIR/_claude/skills/ja-writing/textlint/$part" "$deps/lack-$lack/_claude/skills/ja-writing/textlint/$part"
  done
  deps_repo="$deps/lack-$lack"
  deps_run ok "lack-$lack" 1 --version
  deps_repo="$deps/repo"
  if [ "$rc" -eq 3 ] && [ "$npm_calls" -eq 0 ] && grep -qF "/$lack が無い" "$deps/err"; then
    ok "$lack の欠けた checkout は、入れない指定でも rc 3 (入っていない扱いにしない)"
  else
    fail "$lack の欠けた checkout: rc=$rc (期待 3) npm=$npm_calls (期待 0): $(cat "$deps/out" "$deps/err")"
  fi
done
# npm の無い PATH: 入れない指定が無ければ「npm が無い」で rc 3。入れない指定なら、npm を探す前に rc 69 で止まる
# (hook は入れにいかないので、npm の無いマシンで編集のたびに記録を増やさない)
npmless=/usr/bin:/bin
if PATH="$npmless" /bin/sh -c 'command -v npm' >/dev/null 2>&1; then
  fail "前提: $npmless に npm がある (npm の無い PATH を作れない)"
else
  deps_fullpath="$npmless"
  deps_shell="$BASH"
  deps_run ok nonpm 0 --version
  rc_inst=$rc
  err_inst="$(cat "$deps/err")"
  deps_run ok nonpm 1 --version
  deps_fullpath=""
  deps_shell=""
  if [ "$rc_inst" -eq 3 ] && [[ "$err_inst" == *'npm が無い'* ]] && [ "$rc" -eq 69 ] && grep -qF 'textlint が入っていない' "$deps/err" && ! grep -qF 'npm が無い' "$deps/err"; then
    ok "npm の無い PATH では rc 3。入れない指定なら npm を探さずに rc 69"
  else
    fail "npm の無い PATH: 入れない指定なし rc=$rc_inst (期待 3)「${err_inst}」/ 入れない指定 rc=$rc (期待 69)「$(cat "$deps/err")」"
  fi
fi

# 語の一覧: どの repo から呼んでも、dotfiles で定義した用語 (_claude/skills/ja-writing/words/allow.txt) を ja-writing lint が指摘しない。
# 定義していない組み込みの語 (土台) は指摘する (一覧が外すのは書いた語だけ)。
# その repo が自分の .yomiyasu-words/ を持つときは、dotfiles の一覧でなくそちらを使う
mkdir -p "$work/out" "$work/own/.git" "$work/own/.yomiyasu-words"
printf '# 用語\n\n正本はゲートの台帳と入口の印に書く。土台を作る。\n' >"$work/out/t.md"
cp "$work/out/t.md" "$work/own/t.md"
printf '土台\n' >"$work/own/.yomiyasu-words/allow.txt"
: >"$work/own/.yomiyasu-words/flag.txt"
rc=0
(cd "$work/out" && "$BIN" t.md) >"$work/wo.out" 2>"$work/wo.err" || rc=$?
if [ "$rc" -eq 0 ] && jw_ran "$work/wo.out" t.md && grep -qF '「土台」' "$work/wo.out" \
  && ! grep -qE '「(正本|ゲート|台帳|入口|印)」' "$work/wo.out"; then
  ok "repo の外から呼んでも dotfiles で定義した用語は指摘しない (土台は指摘する)"
else
  fail "dotfiles の語の一覧: rc=$rc: $(cat "$work/wo.out" "$work/wo.err")"
fi
rc=0
(cd "$work/own" && "$BIN" t.md) >"$work/wn.out" 2>"$work/wn.err" || rc=$?
if [ "$rc" -eq 0 ] && jw_ran "$work/wn.out" t.md && grep -qF '「正本」' "$work/wn.out" && ! grep -qF '「土台」' "$work/wn.out"; then
  ok "repo が自分の .yomiyasu-words/ を持つときはそちらを使う"
else
  fail "repo の語の一覧: rc=$rc: $(cat "$work/wn.out" "$work/wn.err")"
fi

# repo の一覧が壊れている (UTF-8 で読めない) ときは、dotfiles の一覧に差し替えて通さず、誤りを出して rc 2
mkdir -p "$work/brk/.yomiyasu-words"
cp "$work/out/t.md" "$work/brk/t.md"
printf '\xff\xfe\n' >"$work/brk/.yomiyasu-words/allow.txt"
rc=0
(cd "$work/brk" && "$BIN" t.md) >"$work/wb.out" 2>"$work/wb.err" || rc=$?
if [ "$rc" -eq 2 ] && ! grep -qF 'ja-writing/words' "$work/wb.out" "$work/wb.err"; then
  ok "repo の一覧が読めないときは dotfiles の一覧に差し替えず rc 2"
else
  fail "壊れた repo の一覧: rc=$rc (期待 2): $(cat "$work/wb.out" "$work/wb.err")"
fi

# 語の一覧を探す場所は、起動した cwd でなくファイルのフォルダ (hook の _claude/hooks/ja-textlint-on-edit.sh と同じ)。
# fl は flag の語 (りんご) だけを持つ repo。own は allow の語 (土台) だけを持つ repo。out は一覧を持たない
jw_part() { # <出力> <名前>: その名前の ja-writing lint の見出しから、次の見出しの手前までを出す
  awk -v h="ja-writing lint: $2" '$0 == h { on = 1; next } /^ja-writing lint: / { on = 0 } on' "$1"
}
mkdir -p "$work/fl/.git" "$work/fl/.yomiyasu-words"
printf 'りんご\n' >"$work/fl/.yomiyasu-words/flag.txt"
printf '# 用語\n\nりんごを食べた。正本に書く。土台を作る。\n' >"$work/fl/x.md"
cp "$work/fl/x.md" "$work/out/x.md"

# cwd (out) と別の repo (fl・own) のファイル: ファイルの repo の一覧を使う
rc=0
(cd "$work/out" && "$BIN" "$work/fl/x.md" "$work/own/t.md") >"$work/wf.out" 2>"$work/wf.err" || rc=$?
jw_part "$work/wf.out" "$work/fl/x.md" >"$work/wf.fl"
jw_part "$work/wf.out" "$work/own/t.md" >"$work/wf.own"
if [ "$rc" -eq 0 ] && jw_ran "$work/wf.out" "$work/fl/x.md" && jw_ran "$work/wf.out" "$work/own/t.md" \
  && grep -qF 'project_term' "$work/wf.fl" && grep -qF 'りんご' "$work/wf.fl" && grep -qF '「正本」' "$work/wf.fl" \
  && grep -qF '「正本」' "$work/wf.own" && ! grep -qF '「土台」' "$work/wf.own"; then
  ok "cwd と別の repo のファイルには、ファイルの repo の .yomiyasu-words/ を使う (flag の語を指摘し、allow の語を指摘しない)"
else
  fail "別の repo のファイル: rc=$rc: $(cat "$work/wf.out" "$work/wf.err")"
fi

# cwd の repo (fl) に一覧があっても、別のフォルダのファイル (out。一覧なし) には当てず、dotfiles の一覧を渡す。
# 同じ起動の中で、fl のファイルには fl の一覧を使う (確かめはフォルダごと)
rc=0
(cd "$work/fl" && "$BIN" "$work/out/x.md" x.md) >"$work/wc.out" 2>"$work/wc.err" || rc=$?
jw_part "$work/wc.out" "$work/out/x.md" >"$work/wc.o"
jw_part "$work/wc.out" x.md >"$work/wc.f"
if [ "$rc" -eq 0 ] && jw_ran "$work/wc.out" "$work/out/x.md" && jw_ran "$work/wc.out" x.md \
  && ! grep -qF 'project_term' "$work/wc.o" && ! grep -qF '「正本」' "$work/wc.o" && grep -qF '「土台」' "$work/wc.o" \
  && grep -qF 'project_term' "$work/wc.f" && grep -qF '「正本」' "$work/wc.f"; then
  ok "cwd の repo の一覧は別のフォルダのファイルに当てず、一覧の無いフォルダのファイルには dotfiles の一覧を渡す"
else
  fail "cwd の一覧と別のフォルダのファイル: rc=$rc: $(cat "$work/wc.out" "$work/wc.err")"
fi

# 相対パス (フォルダを含む) で渡したファイルも読めて、そのフォルダの一覧で検査される
rc=0
(cd "$work" && "$BIN" own/t.md ./fl/../fl/x.md) >"$work/wr.out" 2>"$work/wr.err" || rc=$?
jw_part "$work/wr.out" own/t.md >"$work/wr.own"
jw_part "$work/wr.out" ./fl/../fl/x.md >"$work/wr.fl"
if [ "$rc" -eq 0 ] && jw_ran "$work/wr.out" own/t.md && jw_ran "$work/wr.out" ./fl/../fl/x.md \
  && grep -qF '「正本」' "$work/wr.own" && ! grep -qF '「土台」' "$work/wr.own" && grep -qF 'project_term' "$work/wr.fl"; then
  ok "相対パスで渡したファイルを読み、そのフォルダの一覧で検査する"
else
  fail "相対パスのファイル: rc=$rc: $(cat "$work/wr.out" "$work/wr.err")"
fi

# 標準入力の文は置き場所が無いので、起動した cwd (fl) の一覧で検査する
rc=0
(cd "$work/fl" && "$BIN" --stdin --stdin-filename s.md <x.md) >"$work/wsi.out" 2>"$work/wsi.err" || rc=$?
if [ "$rc" -eq 0 ] && jw_ran "$work/wsi.out" s.md && grep -qF 'project_term' "$work/wsi.out"; then
  ok "標準入力の文は起動した cwd の repo の一覧で検査する"
else
  fail "標準入力と cwd の一覧: rc=$rc: $(cat "$work/wsi.out" "$work/wsi.err")"
fi

# 改行で終わる名前のフォルダ: その名前のまま入る。改行を落とした名前の隣のフォルダ (nl。一覧なし) の答えを使わない
nl="$work/nl"$'\n'
mkdir -p "$work/nl" "$nl/.git" "$nl/.yomiyasu-words"
printf 'りんご\n' >"$nl/.yomiyasu-words/flag.txt"
cp "$work/fl/x.md" "$nl/x.md"
rc=0
(cd "$work/out" && "$BIN" "$nl/x.md") >"$work/wnl.out" 2>"$work/wnl.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF '表現・書式の検査を実行しました' "$work/wnl.out" && grep -qF 'project_term' "$work/wnl.out" && grep -qF '「正本」' "$work/wnl.out"; then
  ok "改行で終わる名前のフォルダのファイルにも、そのフォルダの一覧を使う"
else
  fail "改行で終わるフォルダ: rc=$rc (期待 0 で project_term): $(cat "$work/wnl.out" "$work/wnl.err")"
fi

# CDPATH があっても、相対パスのファイルのフォルダは起動した cwd から辿る。CDPATH の先の同じ名前のフォルダ (cp2/sub。flag の語を持つ) の一覧を当てない
mkdir -p "$work/cp1/sub" "$work/cp2/sub/.yomiyasu-words"
printf 'りんご\n' >"$work/cp2/sub/.yomiyasu-words/flag.txt"
cp "$work/fl/x.md" "$work/cp1/sub/x.md"
rc=0
(cd "$work/cp1" && CDPATH="$work/cp2" "$BIN" sub/x.md) >"$work/wcp.out" 2>"$work/wcp.err" || rc=$?
if [ "$rc" -eq 0 ] && jw_ran "$work/wcp.out" sub/x.md && ! grep -qF 'project_term' "$work/wcp.out" && grep -qF '「土台」' "$work/wcp.out" \
  && ! grep -qF '「正本」' "$work/wcp.out"; then
  ok "CDPATH があっても、相対パスのファイルに CDPATH の先のフォルダの一覧を当てない"
else
  fail "CDPATH と相対パス: rc=$rc: $(cat "$work/wcp.out" "$work/wcp.err")"
fi

# cwd が symlink のフォルダの中で ../x.md を渡す: textlint は物理の cwd (symlink を辿った先) から読むので、読まれるのは sy/b/repo/x.md。
# その repo の一覧を使い、論理の $PWD から .. を縮めた先 (sy/a) の一覧を使わない (dotfiles の一覧が渡ると project_term が出ない)
mkdir -p "$work/sy/a" "$work/sy/b/repo/c" "$work/sy/b/repo/.git" "$work/sy/b/repo/.yomiyasu-words"
printf 'りんご\n' >"$work/sy/b/repo/.yomiyasu-words/flag.txt"
cp "$work/fl/x.md" "$work/sy/b/repo/x.md"
ln -s "$work/sy/b/repo/c" "$work/sy/a/link"
rc=0
(cd "$work/sy/a/link" && "$BIN" ../x.md) >"$work/wsy.out" 2>"$work/wsy.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF '表現・書式の検査を実行しました' "$work/wsy.out" && grep -qF 'project_term' "$work/wsy.out"; then
  ok "symlink を含むパスの .. でも、読まれるファイルの repo の一覧を使う"
else
  fail "symlink と ..: rc=$rc (期待 0 で project_term): $(cat "$work/wsy.out" "$work/wsy.err")"
fi

# どの終わり方 (textlint だけの quiet・only と、ja-writing lint まで掛ける lint) でも、mktemp -d の作業フォルダを TMPDIR に残さない。
# 見るのは作業フォルダの名前 (ja-textlint.*) だけ: ビルドの道具が同じ TMPDIR に書く物は ja-textlint の後始末の外。
# 正の対照: 作れない TMPDIR では警告を出して進む。作業フォルダを TMPDIR から組んでいない (引数の無い mktemp -d) と警告が出ず、下の残骸の検査も置き場を外して緑になる
rc=0
TMPDIR="$work/no-such-dir/" "$BIN" --version >"$work/jnt.out" 2>"$work/jnt.err" || rc=$?
if [ "$rc" -eq 0 ] && grep -qF 'に作業フォルダを作れないので' "$work/jnt.err"; then
  ok "作業フォルダを TMPDIR に作り、作れなければ警告して進む"
else
  fail "作れない TMPDIR: rc=$rc (期待 0 で警告): $(cat "$work/jnt.out" "$work/jnt.err")"
fi
for form in '--version' '-f json' ''; do
  td="$(mktemp -d "$work/td.XXXXXX")"
  rc=0
  # shellcheck disable=SC2086
  TMPDIR="$td/" "$BIN" $form "$work/w.md" >"$work/jtd.out" 2>"$work/jtd.err" || rc=$?
  left=("$td"/ja-textlint.*)
  if [ "$rc" -eq 0 ] && [ -s "$work/jtd.out" ] && [ ! -e "${left[0]}" ]; then
    ok "${form:-引数なし} の後に TMPDIR へ作業フォルダを残さない"
  else
    fail "${form:-引数なし}: rc=$rc (期待 0 で出力あり)、残ったもの: ${left[*]}: $(cat "$work/jtd.err")"
  fi
done
left=("$work/tmpdir"/ja-textlint.*)
if [ ! -e "${left[0]}" ]; then
  ok "このテストのどの起こし方でも TMPDIR へ作業フォルダを残さない"
else
  fail "このテストの起こし方のどれかが TMPDIR に残した: ${left[*]}"
fi

[ "$fails" -eq 0 ] || { printf '✗ %d 件失敗\n' "$fails" >&2; exit 1; }
echo "OK: ja-textlint"
