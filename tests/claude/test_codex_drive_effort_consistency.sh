#!/usr/bin/env bash
#
# codex-drive の既定モデル / effort が、写しの間で食い違っていないことを検査する。
#
# なぜ: この値は「1 箇所」に寄せられない。SKILL.md の codex 起動例は driver
# (bin/codex-fanout / bin/codex-run) を経由しない直の `codex exec` (fallback 経路) で、実行時に
# driver の既定を読む術がない。env 参照に書き換えると、変数が未設定のとき ~/.codex/config.toml の
# 既定を拾う (SKILL.md「モデルはスキル側で明示する」が警告している事故) ため、リテラルの
# まま持つのが正しい。したがって「単一の出典」ではなく「写し同士の一致」を検査で強制する。
#
# 実例 (2026-08-25): commit 8736d37 が effort を low から max へ変えた際、SKILL.md と
# bin/codex-fanout は更新されたが tests/codex_fanout.bats が取り残されて赤のままだった。
#
# 指定が無いときの組は全フェーズで 1 つ (SKILL.md のモデル表)。基準は 2 つの driver:
#   bin/codex-fanout の merger (集約) と bin/codex-run (ro / review の 1 本) が同じ組を持つこと
# 切り替え先 (SKILL.md の「切り替える条件」に当たる run だけが使う組) は下の SWITCH_PAIRS。
# 検査する写し:
#   1. 各 driver の実際の値と、同じファイルの usage コメントが述べる値。2 つの driver どうしの一致
#   2. codex-drive の SKILL.md と Phase のファイル (skill の直下の *.md 全部) の全起動例 (```bash ブロック内の codex exec。ヒアドキュメントの本文は除く。`\` の継続行は 1 本に繋ぐ):
#      (モデル, effort) の組が上の基準と一致すること (起動例は切り替え先の組で書かない)
#   3. skill の *.md に現れる全ての `-m gpt-*` / effort が、基準の組か切り替え先であること (散文の上振れ先の記述を含む)
#   4. SKILL.md のモデル表に、基準の組と切り替え先の組がその書き方 (`モデル` + `effort`) で載っていること
#   5. codex-drive の外で codex を起動する文書 (EXTERNAL_MDS) の `-m gpt-*` を持つ行のうち、`codex exec` を含む行 (起動例) は同じ行に基準の組を、
#      含まない行 (散文) は基準の組か切り替え先の組を持つこと。散文の組は codex-run の引数の形 (`-m <model> -e <effort>`) でもよい
#   6. 道具 codex-review (src/codexreview/review/round.go) の定数 luna が基準の組、sol が切り替え先の組であること
#
# 値そのものの pin は tests/codex_fanout.bats (merger) と tests/codex_run.bats (ro / review の 1 本) が持つ。
# こちらは相対的な一致だけを見るので、両方が揃って初めて「どこか 1 箇所を変えたら赤」になる。
#
# codex-drive 以外の文書は写し 5 だけが見る (行の単位。起動例の sandbox の種類・</dev/null は見ない)。
#
# 止めるのは「既定を変えたときに写しの一部が追随しない」こと。検出しないと決めた形:
#   - コードブロックの外の散文で、`--effort=xhigh` / `--effort "xhigh"` / `--model` など起動例と違う書き方をしたもの
#   - 起動例そのものを消すこと (本数の減少は追随漏れではない。0 本になったときだけ落とす)
#   - ```bash / sh / zsh 以外のブロック (言語の書き忘れ・~~~・4 字下げ) と散文のインラインに書いた起動例。
#     言語なしのブロックを対象にしないのは、[2] の工程図のように散文で codex exec を書くブロックがあるため
#     SKILL.md の起動例は ```bash に書く (散文のモデル / effort は写し 3 が値だけ見る。組の取り違えは見ない)
#   - `-c model="..."` のように config 経由でモデルを指定する形 (-m だけを数える)
#   - 継続行の \ の付け忘れ・付け過ぎで、次のブロックの 1 行目を飲み込む形 (typo)
#   - 散文の `-m <切り替え先>` が、切り替える条件の外 (指定が無いときの run の説明) に書かれること (写し 3 は値だけ見る)
#   - codex-drive の散文でモデルと effort の組を取り違える形 (基準のモデルに切り替え先の effort。写し 3 は 2 つを別々に見る)
#   - モデル表の行を書き換えずに行を足す形、表の「使う run」の列の中身 (写し 4 は組の文字列が在ることだけ見る)
#   - EXTERNAL_MDS に無い文書に足した起動例、`-m` と effort を別の行に分けた起動例 (写し 5 は落とす。1 行に書く)
#   - 写し 5 が数えない書き方 (`-m "gpt-…"`・`--model`・`-m` の無い起動例) と、1 行に起動例が 2 本あって片方だけ違う組の行

set -euo pipefail
unset CDPATH  # CDPATH が export されていると `cd foo` が解決先を stdout に出し、
              # SCRIPT_DIR=$(cd ... && pwd) が 2 行に化ける (tests/CLAUDE.md の CDPATH の項)

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
DRIVER="$ROOT_DIR/bin/codex-fanout"
RUNNER="$ROOT_DIR/bin/codex-run"
SKILL_DIR="$ROOT_DIR/_claude/skills/codex-drive"
SKILL_MD="$SKILL_DIR/SKILL.md"
REVIEW_TOOL="$ROOT_DIR/src/codexreview/review/round.go"
# 本体だけを読まない: 起動例の多くは Phase のファイル (phases-*.md / parallel-launch.md) にある。
# templates/ はプロンプトの部品で起動例を持たないので対象外
SKILL_MDS=("$SKILL_DIR"/*.md)

fail=0

for f in "$DRIVER" "$RUNNER" "$SKILL_MD" "$REVIEW_TOOL" "${SKILL_MDS[@]}"; do
  [ -f "$f" ] || { echo "FAIL: 検査対象が存在しない: $f" >&2; exit 1; }
done

# 抽出はすべて `|| true` を付ける。`set -euo pipefail` の下では、抽出コマンドが無マッチで
# 非 0 を返した時点で**代入ごとスクリプトが死ぬ**。そうなると下の「抽出できたか」の検査に
# 到達できず、**出力ゼロで exit 1** という原因の分からない失敗になる (2026-08-26 に実際に
# CI をこの形で赤にした)。空を受け取って明示的に FAIL を出す方に倒す。
need() {  # $1=値 $2=説明。抽出できないまま緑を返さない (書式が変わったら検査自体が無効になるため)
  [ -n "$1" ] || { echo "FAIL: $2 を抽出できない (書式が変わった?)" >&2; exit 1; }
}
same() {  # $1=写し $2=基準 $3=説明
  if [ "$1" != "$2" ]; then
    echo "FAIL: $3 ($1) が実既定 ($2) と食い違う" >&2
    fail=1
  fi
}

# 集約: driver (codex-fanout) の merger
w_model=$(sed -n 's/.*CODEX_FANOUT_MERGER_MODEL:-\([^}]*\)}.*/\1/p' "$DRIVER" | head -1 || true)
w_effort=$(sed -n 's/.*CODEX_FANOUT_MERGER_EFFORT:-\([^}]*\)}.*/\1/p' "$DRIVER" | head -1 || true)
need "$w_model" "$DRIVER の merger の既定モデル (:- 既定)"
need "$w_effort" "$DRIVER の merger の既定 effort (:- 既定)"
doc=$(sed -n 's/.*CODEX_FANOUT_MERGER_MODEL .*指定しなければ \([A-Za-z0-9.-]*\).*/\1/p' "$DRIVER" | head -1 || true)
need "$doc" "$DRIVER の usage コメントの既定モデル"
same "$doc" "$w_model" "bin/codex-fanout の usage コメントの既定モデル"
doc=$(sed -n 's/.*CODEX_FANOUT_MERGER_EFFORT .*指定しなければ \([a-z]*\).*/\1/p' "$DRIVER" | head -1 || true)
need "$doc" "$DRIVER の usage コメントの既定 effort"
same "$doc" "$w_effort" "bin/codex-fanout の usage コメントの既定 effort"

# ro / review の 1 本: codex-run
r_model=$(sed -n 's/^work_dir=.* model="\([^"]*\)".*/\1/p' "$RUNNER" | head -1 || true)
r_effort=$(sed -n 's/^work_dir=.* effort="\([^"]*\)".*/\1/p' "$RUNNER" | head -1 || true)
need "$r_model" "$RUNNER の既定モデル (model=\"...\")"
need "$r_effort" "$RUNNER の既定 effort (effort=\"...\")"
doc=$(sed -n 's/^#  *-m model  *指定しなければ \([A-Za-z0-9.-]*\).*/\1/p' "$RUNNER" | head -1 || true)
need "$doc" "$RUNNER の usage コメントの既定モデル"
same "$doc" "$r_model" "bin/codex-run の usage コメントの既定モデル"
doc=$(sed -n 's/^#  *-e effort  *指定しなければ \([a-z]*\).*/\1/p' "$RUNNER" | head -1 || true)
need "$doc" "$RUNNER の usage コメントの既定 effort"
same "$doc" "$r_effort" "bin/codex-run の usage コメントの既定 effort"

if [ "$w_model $w_effort" != "$r_model $r_effort" ]; then
  echo "FAIL: bin/codex-fanout の merger ($w_model / $w_effort) と bin/codex-run ($r_model / $r_effort) の組が食い違う。指定が無いときの組は全フェーズで 1 つ (SKILL.md のモデル表)" >&2
  fail=1
fi
SWITCH_PAIRS="gpt-6.2-sol:high gpt-6.2-astra:medium"
SWITCH_MODELS=""; SWITCH_EFFORTS=""
for pair in $SWITCH_PAIRS; do SWITCH_MODELS="$SWITCH_MODELS ${pair%%:*}"; SWITCH_EFFORTS="$SWITCH_EFFORTS ${pair##*:}"; done

# 写し 2: skill の *.md の起動例。言語が bash / sh / zsh のコードブロック (```bash) の中で、ヒアドキュメントの
# 本文とコメント行を除き、`codex exec` を含む行を全部起動例とみなす (前に timeout / env / VAR=x が付いても拾う)。
# 継続行 (末尾 \) は 1 本に繋ぐ。判定はプロンプト本文を除いた「オプション部分」(</dev/null より前) だけで行う
# (本文に -s danger-full-access と書かれていても種類を取り違えない)。
# 1 本に「種類 モデル effort -m の個数 effort の個数 </dev/null の有無」を出す
launches=$(awk '
  FNR == 1 { fence = 0; shell = 0; heredoc = ""; pending = "" }
  /^[[:space:]]*```/ {
    if (!fence) { fence = 1; shell = ($0 ~ /^[[:space:]]*```(bash|sh|zsh)[[:space:]]*$/) } else { fence = 0; shell = 0 }
    heredoc = ""; next
  }
  !shell { next }
  heredoc != "" { t = $0; gsub(/^[[:space:]]+|[[:space:]]+$/, "", t); if (t == heredoc) heredoc = ""; next }
  pending != "" { pending = pending " " $0 }
  pending == "" && $0 !~ /^[[:space:]]*#/ && /codex exec/ { pending = $0 }
  pending != "" && !/\\[[:space:]]*$/ { print pending; pending = "" }
  # 行内でヒアドキュメントが始まったら、次の行から終端タグまでを読み飛ばす (プロンプト本文の codex exec を拾わない)
  # コメント行の <<'EOF' (注記) と here-string の <<<WORD では始めない
  $0 !~ /^[[:space:]]*#/ && match($0, /(^|[^<])<<-?[[:space:]]*["\047]?[A-Za-z_][A-Za-z0-9_]*/) {
    heredoc = substr($0, RSTART, RLENGTH); sub(/^[^<]?<<-?[[:space:]]*["\047]?/, "", heredoc)
  }
' "${SKILL_MDS[@]}" | awk '{
  nul = match($0, /<[[:space:]]*\/dev\/null/)
  opts = nul ? substr($0, 1, nul - 1) : $0
  kind = "unknown"
  if (opts ~ /(-s|--sandbox)[[:space:]=]+(danger-full-access|workspace-write)/) kind = "write"
  else if (opts ~ /(-s|--sandbox)[[:space:]=]+read-only/ || opts ~ /codex exec review/) kind = "read"
  model = "-"; effort = "-"
  if (match(opts, /-m gpt-[A-Za-z0-9.-]+/)) model = substr(opts, RSTART + 3, RLENGTH - 3)
  if (match(opts, /--effort [A-Za-z0-9_-]+/)) effort = substr(opts, RSTART + 9, RLENGTH - 9)
  t = opts; nm = gsub(/(^|[[:space:]])(-m|--model)[[:space:]=]/, "", t)
  t = opts; ne = gsub(/(^|[[:space:]])--effort[[:space:]=]/, "", t)
  print kind, model, effort, nm, ne, (nul ? "y" : "n")
}' || true)
need "$launches" "$SKILL_DIR/*.md の起動例 (bash のコードブロック内の codex exec)"

n_write=0; n_read=0
while read -r kind model effort nm ne nul; do
  if [ "$nul" != y ]; then
    echo "FAIL: codex-drive の *.md に </dev/null の無い codex 起動例がある (codex-review スキルの必須規約。オプション部分の境界も取れない)" >&2
    fail=1; continue
  fi
  if [ "$nm" -gt 1 ] || [ "$ne" -gt 1 ]; then
    echo "FAIL: codex-drive の *.md に -m または effort を 2 回指定した起動例がある (codex は引数の誤りで落ちる)" >&2
    fail=1; continue
  fi
  case "$kind" in
    write) want="$w_model $w_effort"; n_write=$((n_write + 1)) ;;
    read)  want="$w_model $w_effort"; n_read=$((n_read + 1)) ;;
    *) echo "FAIL: codex-drive の *.md に sandbox の種類が分からない起動例がある (-s danger-full-access / workspace-write / read-only / exec review のどれでもない)" >&2
       fail=1; continue ;;
  esac
  if [ "$model $effort" != "$want" ]; then
    echo "FAIL: codex-drive の *.md の $kind run の起動例が $model / $effort だが、driver の組は $want (どちらかが追随漏れ。'-' は指定が無い)" >&2
    fail=1
  fi
done <<< "$launches"
# 片方の種類が 0 本なら、抽出が sandbox の書き方の変化を取りこぼしている
[ "$n_write" -gt 0 ] || { echo "FAIL: codex-drive の *.md に書く run の起動例が 1 本も無い (抽出の書式が変わった?)" >&2; fail=1; }
[ "$n_read" -gt 0 ] || { echo "FAIL: codex-drive の *.md に読む run の起動例が 1 本も無い (抽出の書式が変わった?)" >&2; fail=1; }

# 写し 3: 散文も含め、skill の *.md に現れるモデル / effort は基準の組か切り替え先
while IFS= read -r m; do
  [ -z "$m" ] || [ "$m" = "$w_model" ] || case " $SWITCH_MODELS " in *" $m "*) true ;; *) false ;; esac || {
    echo "FAIL: codex-drive の *.md にモデル $m があるが、許可は $w_model と切り替え先 ($SWITCH_MODELS) だけ" >&2
    fail=1
  }
done < <(grep -h -o -- '-m gpt-[A-Za-z0-9.-]*' "${SKILL_MDS[@]}" | sed 's/^-m //' | sort -u || true)
while IFS= read -r e; do
  [ -z "$e" ] || [ "$e" = "$w_effort" ] || case " $SWITCH_EFFORTS " in *" $e "*) true ;; *) false ;; esac || {
    echo "FAIL: codex-drive の *.md に effort=$e があるが、許可は $w_effort と切り替え先 ($SWITCH_EFFORTS) だけ" >&2
    fail=1
  }
done < <(grep -h -o -E -- '--effort [A-Za-z0-9_-]+' "${SKILL_MDS[@]}" | sed 's/^--effort //' | sort -u || true)

# 写し 4: モデル表
for pair in "$w_model:$w_effort" $SWITCH_PAIRS; do
  grep -q -F -- "| \`${pair%%:*}\` + \`${pair##*:}\` |" "$SKILL_MD" || {
    echo "FAIL: SKILL.md のモデル表に \`${pair%%:*}\` + \`${pair##*:}\` の行が無い (driver かこの検査の SWITCH_PAIRS と表が食い違う)" >&2
    fail=1
  }
done

# 写し 5: codex-drive の外で codex を起動する文書
EXTERNAL_MDS=(
  "$ROOT_DIR/_claude/skills/codex-review/SKILL.md"
  "$ROOT_DIR/_claude/skills/codex-lead/SKILL.md"
)
n_ext=0
for f in "${EXTERNAL_MDS[@]}"; do
  [ -f "$f" ] || { echo "FAIL: 検査対象が存在しない: $f" >&2; fail=1; continue; }
  n_file=0
  while IFS= read -r line; do
    n_file=$((n_file + 1))
    ok=0
    allowed="$w_model:$w_effort" runner=0
    case "$line" in *"codex exec"*) ;; *) allowed="$allowed $SWITCH_PAIRS" runner=1 ;; esac
    for pair in $allowed; do
      m=${pair%%:*} e=${pair##*:}
      case "$line" in *"-m $m "*"--effort $e" | *"-m $m "*"--effort $e"[!A-Za-z0-9_-]*) ok=1 ;; esac
      # codex-run の引数の形 (`-m <model> -e <effort>`)。codex exec は -e を受けないので、codex exec の行では組に数えない
      [ "$runner" -eq 1 ] || continue
      case "$line" in *"-m $m -e $e" | *"-m $m -e $e"[!a-z0-9-]*) ok=1 ;; esac
    done
    [ "$ok" -eq 1 ] || { echo "FAIL: ${f#"$ROOT_DIR"/} の -m gpt-* の行が基準の組 ($w_model / $w_effort) でない (codex exec を含まない行だけ切り替え先も可): ${line:0:120}" >&2; fail=1; }
  done < <(grep -- '-m gpt-' "$f" || true)
  [ "$n_file" -gt 0 ] || { echo "FAIL: ${f#"$ROOT_DIR"/} に -m gpt-* の行が 1 本も無い (起動例を消したなら EXTERNAL_MDS から外す)" >&2; fail=1; }
  n_ext=$((n_ext + n_file))
done

# 上の写し 2・3・5 は --effort だけを読む。-c での指定は codex で非推奨なので、値が合っていても落とす
if old=$(grep -n 'model_reasoning_effort' "${SKILL_MDS[@]}" "${EXTERNAL_MDS[@]}" "$DRIVER" "$RUNNER" "$REVIEW_TOOL"); then
  echo "FAIL: effort を -c model_reasoning_effort で指定している所がある。--effort <値> で書く:" >&2
  printf '%s\n' "${old//"$ROOT_DIR"\//}" >&2
  fail=1
fi

# 写し 6: 道具 codex-review の定数 (`luna = model{"<model>", "<effort>"}`)
tool_pair() { sed -n 's/^[[:space:]]*'"$1"'[[:space:]]*=[[:space:]]*model{"\([^"]*\)", "\([^"]*\)"}.*/\1:\2/p' "$REVIEW_TOOL"; }
pair=$(tool_pair luna)
need "$pair" "$REVIEW_TOOL の luna の組"
same "$pair" "$w_model:$w_effort" "${REVIEW_TOOL#"$ROOT_DIR"/} の luna の組"
pair=$(tool_pair sol)
need "$pair" "$REVIEW_TOOL の sol の組"
case " $SWITCH_PAIRS " in *" $pair "*) ;; *) echo "FAIL: ${REVIEW_TOOL#"$ROOT_DIR"/} の sol の組 ($pair) が切り替え先 ($SWITCH_PAIRS) に無い" >&2; fail=1 ;; esac

if [ "$fail" -ne 0 ]; then
  echo "" >&2
  echo "codex-drive の既定を変えるときは次をすべて同時に更新すること:" >&2
  echo "  1. bin/codex-fanout (merger) / bin/codex-run の値と usage コメント" >&2
  echo "  2. _claude/skills/codex-drive/*.md の起動例と、SKILL.md のモデル表。codex-drive の外の文書 (この検査の EXTERNAL_MDS)" >&2
  echo "  3. tests/codex_fanout.bats / tests/codex_run.bats の絶対 pin" >&2
  echo "  4. src/codexreview/review/round.go の luna / sol" >&2
  exit 1
fi

echo "ok: codex-drive のモデルと effort が driver・usage・skill の *.md・道具 codex-review で一致 (${w_model}/${w_effort}。書く run ${n_write} 本・読む run ${n_read} 本・codex-drive の外 ${n_ext} 行)"
