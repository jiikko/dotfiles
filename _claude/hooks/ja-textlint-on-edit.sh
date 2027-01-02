#!/usr/bin/env bash
# PostToolUse(Write / Edit) フック: Markdown を書いた直後に、そのファイルを bin/ja-textlint に通し、
# 書いた行に出た自作の規則の指摘 (ja-ai-vocabulary: AI が書きがちな語 / ja-bold-not-rendered: 表示されない太字) を知らせる。
# 続けて同じファイルに ja-writing lint (src/ja-writing) を掛け、書いた行の指摘のうち JA_LINT_JW_RULES の規則だけを知らせる (どちらも lib/ja_lint.sh。ja-textlint-on-commit.sh と共有する)。
#
# なぜ: 書いた後に ja-textlint を手で打つのは忘れる。commit の後に見つかると、直すために同じファイルを開き直す。
#
# 🚨 **止めない (additionalContext だけ)**。指摘が無いときは何も出さない。
# 🚨 **知らせるのは書いた行だけ**。Write はファイル全体、Edit は new_string の行のうち old_string に同じ行が無いもの
#   (new_string には書き換えていない前後の文脈の行も入るので、それを除く)。new_string がファイルに複数あれば全部の出現を見る。
#   前からある指摘まで毎回出すと、同じファイルを触るたびに同じ知らせが積もって読まれなくなる。
# 🚨 **時間は上限で止める**: textlint は 10 秒、行の範囲を出す jq は 3 秒で、子孫ごと止める (bin/runtimeout)。
#   普通の文書なら hook 全体で 1 秒かからず、上限に達するのはマシンが混んでいるとき。指摘が 6 万件を超える文書では、空いていても textlint が達する
#   (textlint が重複した指摘を除く所は、件数の 2 乗で伸びる)。
# 見る規則・依存とビルドの扱い・語の一覧の決まりは lib/ja_lint.sh の冒頭。全部の指摘を見たいときは ja-textlint を手で打つ (skill ja-writing)。
#   時間は jq 3 + textlint 10 + ja-writing lint 1 + 1 で hook の上限 15 秒に収める (3000 行で 0.4 秒。一覧の無い repo では 2 回起こす)。
#   検査を終えられずに知らせを出さないときは、理由を ~/.cache/claude-ja-lint.log に残す。
# どの repo のファイルでもかける。走らせるのはこの hook と同じ repo の bin/ja-textlint だけで、書いた先の repo のコードは実行しない。
#
# 検出しない形 (silent): Bash の書き込み (sed / heredoc。commit の後に ja-textlint-on-commit.sh が見る)・NotebookEdit・Markdown 以外の拡張子・jq が無い環境・
#   160KB か 3000 行を超えるファイル・Edit で new_string が空 (削除だけ) のとき・new_string がファイルに見つからないとき (書いた後に別の hook が書き換えた等)・
#   old_string にあった行を同じ文字のまま別の場所へ動かしただけの行・範囲の jq が時間の上限で止められたとき
# 片方の知らせだけが出ない形 (もう片方は出す。規則の誤りは tests/bin/test_ja_textlint.sh が見る):
#   記録に残らない: textlint の依存が入っていない・ja-writing lint のビルドが無いか古い (どちらも、手で ja-textlint を打てば入る)
#   記録に残る: どちらかが時間の上限で止められたか、指摘の有無以外で終わった。textlint を起動できないとき (cwd の指す Node が古い・入っていない、
#     依存のフォルダが壊れている) もここに入り、textlint の記録には cwd と、標準エラーの空でない最初の行が付く
#     (bin/ja-textlint が textlint を起こす前に出す「…は textlint だけを掛け…」の行は飛ばす。時間切れでは空になる)
# 分かっていて受ける形: harness が hook の上限で process group に SIGKILL を送ると、runtimeout が別のグループに置いた textlint の node が
#   自分で終わるまで残る。負荷の平均が 40 を超えるマシンで、大きさの上限いっぱいの入力のときに、hook 全体が 15〜17 秒かかった。
#   範囲の jq は「new_string の出現の数 × 行の数」で伸び、同じ行を数百行並べた replace_all のような入力では 3 秒で止められて黙る
# 分かっていて受ける形: replace_all でない Edit で new_string がファイルの別の場所にもあると、書いていない方の行も見る
#   (どの出現を書いたかは、書いた後のファイルからは決まらない。old_string と同じ行は除くので、文脈の行は出ない)

set -uo pipefail
unset CDPATH

command -v jq >/dev/null 2>&1 || exit 0

self=$(readlink -f "$0" 2>/dev/null) || exit 0
here=$(dirname "$self")
hook_repo=$(cd "$here/../.." && pwd -P) || exit 0
# shellcheck source=_claude/hooks/lib/ja_lint.sh
. "$here/lib/ja_lint.sh" 2>/dev/null || exit 0
ja_lint_init "$hook_repo" || exit 0

input=$(cat)
file=$(printf '%s' "$input" | jq -r '.tool_input.file_path // ""' 2>/dev/null) || exit 0
case "$file" in
  /*) ;;
  *) exit 0 ;;
esac
# 拡張子は textlint の markdown plugin が受けるものに揃える (それ以外は text plugin になり、太字の規則が走らない)
case "$file" in
  *.md | *.markdown | *.mdown | *.mkdn | *.mkd | *.mdwn | *.mkdown) ;;
  *) exit 0 ;;
esac
[ -f "$file" ] || exit 0
ja_lint_size_ok "$file" || exit 0

# 書いた行の番号を鍵にした object を出す ({"all": true} は全部の行)。行は 1 始まり。
# jq の indices と文字列の切り出しはどちらもコードポイント単位。行の区切りは textlint に揃える: CRLF と CR だけを
# 位置を探す前に LF へ寄せる (CRLF のファイルでも new_string は LF で届く。揃えないと textlint と行の番号が食い違って知らせが消える)。
# U+2028・U+2029 は行の中の字として残す。textlint (16 から) は改行に数えないので、LF へ寄せると行の番号が 1 つずつずれる。
# - 行は「前にある改行の数 + 1」で数える。改行の位置は 1 度だけ集め、出現ごとに二分探索で引く (出現ごとに先頭から数え直すと、
#   短い new_string の replace_all で出現の数の 2 乗で遅くなる)。split の要素数で数えない (空の文字列の split は 0 要素で、先頭が 0 行目になる)
# - old_string にある行は書いた行に数えない。同じ行を old_string より多く書いたら (写し)、増えた分は書いた行に数える。
#   行ごとの数は 1 回の走査で数える (new_string の行ごとに前を数え直すと、行の数の 2 乗で遅くなる)
# - 鍵にした object にするのは重複を除くため (出現の数 × 行の数の配列にすると、知らせを組む jq が指摘の数 × その数で遅くなる)
t0=$SECONDS
# shellcheck disable=SC2016  # 単一引用符の中は jq のプログラム ($c は jq の変数)。runtimeout を前に置くと shellcheck が jq と見分けない
ranges=$(printf '%s' "$input" | "$JA_LINT_RUNTIMEOUT" 3 jq -c --rawfile c "$file" '
  def nl: gsub("\r\n"; "\n") | gsub("\r"; "\n");
  ($c | nl) as $c
  | if .tool_name == "Edit" then
      (.tool_input.new_string // "" | nl) as $s
      | (reduce (.tool_input.old_string // "" | nl | split("\n"))[] as $x ({}; .[$x] += 1)) as $oldc
      | ($s | split("\n")) as $nl
      | (reduce range(0; $nl | length) as $k ({seen: {}, ks: []};
          if $nl[$k] == "" then . else
            .seen[$nl[$k]] += 1
            | if .seen[$nl[$k]] > ($oldc[$nl[$k]] // 0) then .ks += [$k] else . end
          end) | .ks) as $ks
      | if $s == "" or ($ks | length) == 0 then {lines: {}} else
          ($c | indices("\n")) as $breaks
          | {lines: (reduce ($c | indices($s)[]) as $i ({};
              ($breaks | bsearch($i)) as $b | ((if $b < 0 then -1 - $b else $b end) + 1) as $l
              | reduce $ks[] as $k (.; .[($l + $k) | tostring] = true)))}
        end
    else {all: true} end' 2>/dev/null) || { ja_lint_warn range-jq "$?" "$t0"; exit 0; }
[ "$ranges" != '{"lines":{}}' ] || exit 0

t0=$SECONDS
work=$(mktemp -d 2>/dev/null) || { ja_lint_warn mktemp "$?" "$t0"; exit 0; }
trap 'rm -rf "$work"' EXIT
printf '%s' "$ranges" >"$work/ranges.json"
ja_lint_textlint 10 "$work/textlint.json" "$file" || : >"$work/textlint.json"
# 書いたファイルのフォルダ。$(dirname …) で取らない (コマンド置換はフォルダ名の末尾の改行を落とし、別のフォルダに入る)。
# file は絶対パスなので、/ を必ず含む
file_dir=${file%/*}
[ -n "$file_dir" ] || file_dir=/
notice=$(ja_lint_notices "$file" "$file_dir" "$work/ranges.json" "$work/textlint.json" "$work" | ja_lint_cap 20)
[ -n "$notice" ] || exit 0

msg="ja-textlint: ${file} の書いた行に、AI が書きがちな語・直訳・比喩・表示されない太字がある
$notice
起きていることの言葉に直す (skill ja-writing の規範 7)。言い換えると意味が変わる所 (定義した用語・引用・画面の文言) は元の語を残す"
jq -n --arg c "$msg" '{hookSpecificOutput: {hookEventName: "PostToolUse", additionalContext: $c}}'
