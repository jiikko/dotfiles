# shellcheck shell=bash
# Markdown の避ける語 (textlint の自作の規則 ja-ai-vocabulary・ja-bold-not-rendered と、ja-writing lint の JA_LINT_JW_RULES) の指摘を、
# 書いた行だけに絞って 1 行ずつ出す。ja-textlint-on-edit.sh と ja-textlint-on-commit.sh が呼ぶ。
#
# 🚨 **textlint には自作の規則だけを掛ける** (ja_textlintrc.json の rules は空。自作の規則は bin/ja-textlint の --rulesdir が読ませる)。
#   preset の指摘 (文の長さ・助詞の重複など) は dotfiles の文書に何百件もあり、毎回の知らせが埋もれる。指摘を捨てるだけにして preset を走らせると、
#   形によっては時間が跳ね上がり (指摘の多い和文 2750 行で 17 秒。自作の規則だけなら 0.9 秒)、上限で止められて知らせが消える。
# 🚨 **cwd の .textlintignore を読まない** (--ignore-path /dev/null)。session の cwd の ignore で知らせが消える。
# 🚨 **依存が入っていなければ入れない** (JA_TEXTLINT_NO_INSTALL)。編集のたびに npm を走らせない。一度手で ja-textlint を打てば入る。
# 🚨 **ja-writing lint もビルドしない** (go_autobuild_exec --no-build)。ビルドが無いか古ければ何も出さない。bin/ja-writing を打てば入る
#   (何もビルドされていない木では 2 回。初めてのビルドの後は 1 回作り直す。ja-textlint を 1 回打っても、中で 2 回起こすので入る)。
#   --async にしない: 古いバイナリの結果を今の結果と取り違える。
#   ja-textlint は -f json のとき ja-writing lint を掛けない (機械が読む出力に別の形を混ぜない) ので、ここで直接起こす。
# 🚨 **ja-writing lint で知らせる規則は JA_LINT_JW_RULES だけ** (2026-11-25 に dotfiles の文書 80 本の当たりを読んで決めた)。
#   外したもの: emoji_prohibited (🚨 は dotfiles の書き方)・trailing_colon (行末の「:」も同じ)・dash_decoration など装飾のダッシュ (ユーザー決定)・
#   metaphor_label (issue の「## 進捗」の見出しに当たる)・info の規則 (negative_parallelism・renyo_noun・katakana_term。読んで直す要否の分かれる候補)・
#   文書全体の比率の規則 (excess_list・excess_bold・bold_label_list。書いた行に結び付かない)。
#   語の一覧: 起こすフォルダの repo が自分の .yomiyasu-words/ を持てばそれを使い、無ければ dotfiles の一覧 (_claude/skills/ja-writing/words/) を渡す
#   (bin/ja-textlint と同じ決まり。ja-writing lint をそのフォルダで起こし、一覧を使ったかは --json の context.words で見る)。
JA_LINT_JW_RULES='["bold_not_rendered", "translated_term", "calque", "metaphor_verb", "slop_vocabulary"]'
# 大きいファイルは見ない (hook の上限の 15 秒に収めるため)。上げるなら、上限いっぱいの大きさで、指摘の多い文書の Write・
# new_string が何度も出る Edit・指摘の多い 20 本の commit の、hook 全体の所要を測る
JA_LINT_MAX_BYTES=160000
JA_LINT_MAX_LINES=3000

# ja_lint_init <dotfiles の root>: 道具が揃っていなければ rc=1
ja_lint_init() {
  JA_LINT_REPO="$1"
  JA_LINT_BIN="$1/bin/ja-textlint"
  JA_LINT_RUNTIMEOUT="$1/bin/runtimeout"
  JA_LINT_LOG="${JA_LINT_LOG:-${XDG_CACHE_HOME:-${HOME:-}/.cache}/claude-ja-lint.log}"
  [ -x "$JA_LINT_BIN" ] && [ -x "$JA_LINT_RUNTIMEOUT" ]
}

# ja_lint_warn <段> <rc> <始めた時の SECONDS> [<詳細>]: 検査を終えられずに知らせを出さないとき、理由を記録に残す。
# hook は rc=0・stderr なしの約束なので、ここに残さないと「当たりが無い」と見分けられない。
# 依存やビルドが無いだけのとき (一度手で打つまで続く) には呼ばない。
# 詳細はタブで区切った欄で、行の終わりに足す。欄の中にタブと改行を入れない (1 行 1 件・タブ区切りの形が崩れる)。
# 1 行は改行を入れて 1024 バイトまでにする: 超えると、bash の printf の追記は 2 回以上の書き込みに分かれ、同時に足した別の session の行が間に入る
# (bash 3.2 と 5.3 で、1024 バイトまでは分かれず、1025 バイトから分かれた)。詳細の無い行は 60 バイトほど
ja_lint_warn() {
  local kept
  { printf '%s\twarn\t%s\trc=%s\t%ss%s\n' "$(date '+%Y-%m-%dT%H:%M:%S%z')" "$1" "$2" "$((SECONDS - $3))" "${4:+$'\t'$4}" >> "$JA_LINT_LOG"; } 2>/dev/null || return 0
  # 追記だけだと際限なく伸びる。残す分は行の数でなくバイトで決める: 行の数で残すと、長い行 (cwd と理由の付く textlint の行) が続いたときに
  # 上限を下回らず、それ以降は書くたびに全体を書き直す。切った先頭の行は途中からなので捨てる。
  # lock は取らない: 書き直しの間に別の session が足した行は消え、2 つの書き直しが重なると全部を失いうる (片方が切り詰めた直後を、もう片方が読む)。
  # 記録は人が読む診断用で、失っても検査の結果は変わらない。重なるのは、上限を越えた追記から書き直しが終わるまでの間に、別の hook も記録を足したときだけ
  if [ "$( { wc -c < "$JA_LINT_LOG"; } 2>/dev/null || echo 0)" -gt 65536 ]; then
    kept=$(tail -c 32768 "$JA_LINT_LOG" 2>/dev/null | tail -n +2) && printf '%s\n' "$kept" > "$JA_LINT_LOG"
  fi
  return 0
}

# ja_lint_size_ok <ファイル>: 検査する大きさか (読めないときも rc=1)
ja_lint_size_ok() {
  local n
  # リダイレクトごと包む: 読めないファイルでは入力のリダイレクトの失敗が、wc の 2>/dev/null より先に stderr へ出る
  n=$( { wc -c < "$1"; } 2>/dev/null ) || return 1
  [ "$n" -le "$JA_LINT_MAX_BYTES" ] || return 1
  n=$( { wc -l < "$1"; } 2>/dev/null ) || return 1
  [ "$n" -le "$JA_LINT_MAX_LINES" ]
}

# ja_lint_textlint <秒の上限> <出力の JSON> <ファイル>...: textlint を 1 回だけ起こす。
# 戻り値: 検査を終えられなければ 1 (時間切れ・異常終了。もう一度掛ければ通りうる)、掛けられないと分かっていれば 3 (依存が入っていない・bin/ja-textlint の rc 3。
# 環境を直すまで、同じ中身をもう一度掛けても変わらない)。commit の後の hook は、3 の回には検査を終えた印を付ける。1 で返すと、掛けられない環境で続けて commit したとき、
# 印の無い手前の commit の ja-writing lint の知らせを commit のたびに出し直す。
# rc 3 には、すぐ直る形 (lock を置き換えている最中・依存のフォルダを消している最中) も入る。その回の中身は、同じ session では textlint に掛からない (記録には残る)。
# 記録しないのは、依存が入っていないだけのとき (bin/ja-textlint の rc 69) に限る。掛けられない (rc 3。cwd の指す Node を起動できない・依存のフォルダが壊れている等) は
# ほかの失敗と同じに記録する: 知らせの形は ja-writing lint の分だけになって変わらないので、記録が無いと textlint の知らせが減ったことに気づけない。
# 記録には cwd と標準エラーの行を足す (nodenv は cwd から上の .node-version で Node を選ぶ。理由の文に dir が出ない失敗がある)
ja_lint_textlint() {
  local limit="$1" out="$2" rc=0 t0=$SECONDS detail
  shift 2
  JA_TEXTLINT_NO_INSTALL=1 "$JA_LINT_RUNTIMEOUT" "$limit" "$JA_LINT_BIN" --config "$JA_LINT_REPO/_claude/hooks/lib/ja_textlintrc.json" \
    --ignore-path /dev/null -f json "$@" >"$out" 2>"$out.err" || rc=$?
  [ "$rc" -gt 1 ] || return 0
  [ "$rc" -ne 69 ] || return 3
  # 標準エラーの全部は残さない: 理由の行の後に、依存の中のコードの出力が続く (古い Node では 19 行・11KB あった)。空でない最初の行を採る。
  # bin/ja-textlint が textlint を起こす前に出す「…は textlint だけを掛け…」の行 (-f json を渡すので毎回出る) は飛ばす: 飛ばさないと、
  # 起こした後の失敗 (時間切れ・textlint の異常終了) の理由が、いつもその行になる。理由より先に別の警告が出る環境 (TMPDIR に書けない等) では、その警告が残る。
  # 欄は字数でなくバイトで切る (cwd 300・理由 600。ほかの欄と合わせて、ja_lint_warn の 1 行の上限に収まる)。字数で切ると、日本語の cwd と理由で上限を超える。
  # 切った欄には印を付ける: 消すフォルダのパスが途中で切れたものを、置き場そのものを指すパスと読ませない。
  # 制御文字を置き換える前に $n + 1 字へ切る: jq の gsub は当たりの数の 2 乗で遅くなり (制御文字が 1 万個ある 100KB の 1 行で 3.9 秒)、
  # 行の全体に掛けると hook ごと上限で止められる
  detail=$(jq -nRr --arg cwd "$PWD" '
    def shrink($n): if utf8bytelength <= $n then . else .[0:length - 1] | shrink($n) end;
    def field($n): .[0:$n + 1] | gsub("[[:cntrl:]]"; " ") | if utf8bytelength <= $n then . else (.[0:$n] | shrink($n - 3)) + "…" end;
    def note: test("^ja-textlint: .*は textlint だけを掛け、ja-writing lint は掛けない$");
    "cwd=\($cwd | field(300))\t\((first(inputs | select(test("\\S") and (note | not))) // "") | field(600))"' "$out.err" 2>/dev/null) || detail=""
  ja_lint_warn textlint "$rc" "$t0" "$detail"
  [ "$rc" -ne 3 ] || return 3
  return 1
}

# ja_lint_jw <フォルダ> <中身のファイル> <出力のファイル> <ja-writing lint の引数>...: フォルダを cwd にして、ビルドせずに起こす。
# rc=2 (ビルドが無いか古い) は記録しない。ja-writing が引数の誤りで返す 2 も同じ扱いになる
ja_lint_jw() {
  local dir="$1" file="$2" out="$3" rc=0 t0=$SECONDS
  shift 3
  # cd -P: symlink を辿った先 (物理のパス) に入る。論理の cd だと ja-writing は symlink の置き場のパスから一覧を探し、
  # bin/ja-textlint (物理のパスで探す) と答えが食い違う
  # shellcheck disable=SC2016  # 単一引用符の中は zsh -c のプログラム ($1 は zsh の引数)
  (cd -P -- "$dir" && "$JA_LINT_RUNTIMEOUT" 1 zsh -c 'source "$1"; shift; go_autobuild_exec --no-build "$1" ja-writing -- "${@:2}"' \
    _ "$JA_LINT_REPO/bin/lib/go_autobuild.zsh" "$JA_LINT_REPO/src/ja-writing" lint --json "$@" -) 2>/dev/null <"$file" >"$out" || rc=$?
  case "$rc" in 0 | 2) ;; *) ja_lint_warn ja-writing "$rc" "$t0" ;; esac
  return "$rc"
}

# ja_lint_notices <中身のファイル> <起こすフォルダ> <範囲の JSON のファイル> <textlint の JSON (無ければ空のファイル)> <作業のフォルダ>:
# 指摘を「行:桁 文」(textlint) と「行 ja-writing 規則: 文」で、行の順に出す。
# 途中で終えられなかった検査があれば rc=1 (出せる分は出す。依存やビルドが無いだけなら 0)。
# 範囲は {"all": true} か {"lines": {"3": true}}。引数で渡さない (大きい範囲を --argjson に渡すと argument list too long で jq が起動できない)
ja_lint_notices() {
  local file="$1" dir="$2" ranges="$3" tl_json="$4" work="$5" tl="" jwn="" tl_lines jrc=0 done_rc=0 t0=$SECONDS
  # textlint と ja-writing lint は別々に扱う (片方が失敗しても、もう片方の知らせは出す)
  if [ -s "$tl_json" ]; then
    tl=$(jq -r --slurpfile rs "$ranges" '
      $rs[0] as $r
      | .[].messages[]
      | select(.ruleId == "ja-ai-vocabulary" or .ruleId == "ja-bold-not-rendered")
      | select($r.all or ($r.lines[.line | tostring] // false))
      | "\(.line):\(.column) \(.message)"' "$tl_json" 2>/dev/null) || { ja_lint_warn textlint-jq "$?" "$t0"; tl=""; done_rc=1; }
  fi
  ja_lint_jw "$dir" "$file" "$work/jw.json" || jrc=$?
  if [ "$jrc" -eq 0 ] && ! grep -qF '"words": {' "$work/jw.json"; then
    ja_lint_jw "$dir" "$file" "$work/jw.json" --words "$JA_LINT_REPO/_claude/skills/ja-writing/words" || jrc=$?
  fi
  if [ "$jrc" -eq 0 ]; then
    # textlint が知らせた行には ja-writing の知らせを重ねない (版・比喩・太字は両方が拾い、同じ行に 2 度知らせる)。
    # 行の番号を鍵にした object で引く。配列を指摘ごとに探すと、両方の指摘が万の単位になる文書で、hook ごと上限で止められて何も出ない
    tl_lines=$(printf '%s\n' "$tl" | sed -n 's/^\([0-9][0-9]*\):.*/\1/p' | jq -Rsc 'reduce (split("\n")[] | select(. != "")) as $l ({}; .[$l] = true)' 2>/dev/null) || tl_lines='{}'
    jwn=$(jq -r --slurpfile rs "$ranges" --argjson keep "$JA_LINT_JW_RULES" --argjson tll "$tl_lines" '
      $rs[0] as $r
      | [.findings[] | select(.rule as $x | $keep | index($x))] | sort_by(.line) | .[]
      | select($r.all or ($r.lines[.line | tostring] // false))
      | select($tll[.line | tostring] | not)
      | "\(.line) ja-writing \(.rule): \(.message | split("。")[0])。"' "$work/jw.json" 2>/dev/null) || { ja_lint_warn ja-writing-jq "$?" "$t0"; jwn=""; done_rc=1; }
  elif [ "$jrc" -ne 2 ]; then
    done_rc=1
  fi
  # 行の順に混ぜる (textlint の指摘が多くても ja-writing の指摘が後ろに隠れない)
  printf '%s\n%s\n' "$tl" "$jwn" | sed '/^$/d' | LC_ALL=C sort -s -n
  return "$done_rc"
}

# ja_lint_cap <件数>: 標準入力の指摘を件数で切り、切ったら残りの件数を足す
ja_lint_cap() {
  awk -v n="$1" 'NR <= n { print } END { if (NR > n) printf "… ほか %d 件\n", NR - n }'
}
