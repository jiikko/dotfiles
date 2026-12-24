#!/usr/bin/env bash
# Claude Code statusLine command
# Mirrors the zsh PROMPT configuration from ~/.zshrc
#
# 🚨 shebang は bash 必須 (sh 不可)。パス整形が bash 専用の置換に依存している:
#   ${cwd/#$home/$tilde} (先頭一致の置換) / ${short_cwd: -48} (末尾からの部分文字列)。
#   後者は bash が文字単位で数えるため、日本語を含むパスでも文字境界で切れる (POSIX の
#   tail -c はバイト単位なのでマルチバイト文字を割る)。
#   macOS の /bin/sh は bash なので #!/bin/sh でも動いていたが、Linux (dash) では
#   「Bad substitution」で即死する。CI で実際に踏んで発覚 (2026-07-25)。

input=$(cat)

# stdin JSON から必要な値を 1 回の jq でまとめて読む。
# 🚨 フィールドごとに jq を起動しないこと: statusline は再描画ごとに走るため、
# 1 レンダーで jq を 10 プロセス起動すると実測 26ms (レンダー全体 75ms) を払っていた。
# 🚨 jq の出力順とこの read 順は 1:1 の契約。フィールドを足すときは両方を同じ位置に足す。
# 🚨 各フィールドは `// ""` で必ず 1 行出すこと (`// empty` だと値が無い行が消えて以降が全部ズレる)。
# 値が空のときの下流の扱いは従来と同じ ([ -n "$x" ] ガード)。
{
  IFS= read -r cwd
  IFS= read -r model_name
  IFS= read -r five_pct
  IFS= read -r seven_pct
  IFS= read -r five_reset
  IFS= read -r seven_reset
  IFS= read -r ctx_used
  IFS= read -r ctx_size
  IFS= read -r ctx_pct
  IFS= read -r effort_level
  IFS= read -r transcript
  IFS= read -r session_id
  IFS= read -r cc_version
  IFS= read -r surface
} <<JSON_FIELDS
$(printf '%s' "$input" | jq -r '
  (.workspace.current_dir // .cwd // ""),
  (.model.display_name // ""),
  (.rate_limits.five_hour.used_percentage // ""),
  (.rate_limits.seven_day.used_percentage // ""),
  (.rate_limits.five_hour.resets_at // ""),
  (.rate_limits.seven_day.resets_at // ""),
  (.context_window.total_input_tokens // ""),
  (.context_window.context_window_size // ""),
  (.context_window.used_percentage // ""),
  (.effort.level // ""),
  (.transcript_path // ""),
  (.session_id // ""),
  (.version // ""),
  (.surface // "")
' 2>/dev/null)
JSON_FIELDS

# 数値フィールドは「整数化できなければ空」に正規化してから使う。
# 🚨 bash の $(( )) は "08" (8 進数として解釈され失敗) / "5E+1" / 全角数字で **fatal**
#   になり、その時点で囲みブロックの残りが丸ごとスキップされる (実測: 3 行目が無言で
#   消え、2 行目のバーが空になる)。数値でない値を数値として扱わないのが前提の是正で、
#   空にしておけば下流の [ -n "$x" ] ガードが「そのセグメントを出さない」に落とす。
#   小数は切り捨てる (API は 62.7 のような値を返す)。
to_int() {  # 結果は REPLY (整数化できなければ空)。$(...) を使わないため出力しない
  REPLY=${1%%.*}
  # 🚨 数字の判定に範囲 [!0-9] を使わないこと。locale の照合順では全角数字が 0-9 の
  #   範囲に入り、"６２" が素通りする (実測: そのまま $(( )) へ流れて fatal)。列挙で書く。
  case "$REPLY" in
    ''|*[!0123456789]*) REPLY=""; return ;;   # 空 / 数字以外 (符号・小数点以外の記号・指数・全角)
  esac
  # 先頭ゼロを落とす ("08" は $(( )) で 8 進数扱いになり失敗する)。ここでも算術は
  # 使わない: 桁あふれや想定外の値で fatal になる経路をこの関数に残さないため。
  while [ "${#REPLY}" -gt 1 ] && [ "${REPLY#0}" != "$REPLY" ]; do REPLY=${REPLY#0}; done
}
to_int "$five_pct";  five_pct=$REPLY
to_int "$seven_pct"; seven_pct=$REPLY
to_int "$ctx_used";  ctx_used=$REPLY
to_int "$ctx_size";  ctx_size=$REPLY
to_int "$ctx_pct";   ctx_pct=$REPLY

# Shorten the path: replace $HOME with ~, truncate to 50 chars with leading ..
# (置換文字列の ~ は変数経由で渡す。リテラル \~ だとバックスラッシュごと表示される)
home="$HOME"
tilde="~"
short_cwd="${cwd/#$home/$tilde}"
if [ ${#short_cwd} -gt 50 ]; then
  short_cwd="..${short_cwd: -48}"
fi

# Git branch via vcs_info equivalent
branch=""
changed_count=0
untracked_count=0
if git -C "$cwd" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  branch=$(git -C "$cwd" symbolic-ref --short HEAD 2>/dev/null || git -C "$cwd" rev-parse --short HEAD 2>/dev/null)
  porcelain=$(git -C "$cwd" status --porcelain 2>/dev/null)
  if [ -n "$porcelain" ]; then
    # 変更数と untracked 数は 1 回の awk で数える (grep -c を 2 回起動しない。
    # 判定は従来と同じ「行頭が ? でない = 変更」「?? = untracked」)
    counts=$(printf "%s\n" "$porcelain" | awk '/^\?\?/ { u++ } /^[^?]/ { c++ } END { print (c+0), (u+0) }')
    changed_count=${counts% *}
    untracked_count=${counts#* }
  fi
fi

# ANSI colors
reset="\033[0m"
bold="\033[1m"
black_fg="\033[30m"
green_bg="\033[42m"
cyan_fg="\033[36m"
magenta_fg="\033[35m"
red_fg="\033[31m"
green_fg="\033[32m"
yellow_fg="\033[33m"

# Directory segment (bold path).
dir_part="${bold}${short_cwd}${reset}"

# Branch segment (leading space, empty when not in a git repo).
branch_part=""
if [ -n "$branch" ]; then
  git_info="${branch}"
  if [ "$changed_count" -gt 0 ] || [ "$untracked_count" -gt 0 ]; then
    git_info="${git_info} ~${changed_count} ?${untracked_count}"
  fi
  branch_part=" ${black_fg}${green_bg}[${git_info}]${reset}"
fi

# Rate limits with visual bar
# Usage color: green (<50%) -> yellow (50-79%) -> red (>=80%)
rate_color() {
  pct=$1
  if [ "$pct" -ge 80 ]; then
    printf "\033[31m"  # red
  elif [ "$pct" -ge 50 ]; then
    printf "\033[33m"  # yellow
  else
    printf "\033[32m"  # green
  fi
}

# Remaining-time label until a reset epoch: "3日2時間" / "1時間23分" / "45分"。
# 🚨 結果は stdout でなく REPLY で返す。statusline は再描画ごとに走るため、$(...) は
# 1 呼び出しごとに subshell を fork する (ファイル冒頭の jq 一括化と同じ理由)。
fmt_remaining() {
  secs=$1
  [ "$secs" -lt 0 ] && secs=0
  d=$(( secs / 86400 ))
  h=$(( (secs % 86400) / 3600 ))
  m=$(( (secs % 3600) / 60 ))
  if [ "$d" -gt 0 ]; then
    printf -v REPLY "%d日%d時間" "$d" "$h"
  elif [ "$h" -gt 0 ]; then
    printf -v REPLY "%d時間%d分" "$h" "$m"
  else
    printf -v REPLY "%d分" "$m"
  fi
}

# epoch を "8月24日21:31" のような表示に整形する。結果は REPLY (整形できなければ空)。
# 🚨 epoch から日時への変換はプラットフォームで別物: BSD (macOS) は `date -r <epoch>`、
#   GNU (Linux/CI) の -r は「参照ファイルの時刻」なので epoch をファイル名として探し、
#   `date: 1787410219: No such file or directory` を stderr へ吐いて何も出さない
#   (CI で実測: 2 行目のリセット日時が Linux では前からずっと空だった)。
#   両方試して先に成功した方を採る。stderr は捨てる (statusline に出す先が無く、
#   出しても "沈黙" と区別できないため。整形できなければ REPLY が空になり、
#   呼び出し側が日時部分を落とす = 表示の劣化だけで済む)。
fmt_epoch() {
  REPLY=$(date -r "$1" "$2" 2>/dev/null || date -d "@$1" "$2" 2>/dev/null)
}

# Short human label for a token count: <1M -> "269k", >=1M -> "1M" / "1.5M".
human_tokens() {
  n=$1
  if [ "$n" -ge 1000000 ]; then
    if [ $(( n % 1000000 )) -eq 0 ]; then
      printf "%dM" $(( n / 1000000 ))
    else
      printf "%d.%dM" $(( n / 1000000 )) $(( (n % 1000000) / 100000 ))
    fi
  else
    printf "%dk" $(( (n + 500) / 1000 ))
  fi
}

# five_pct / seven_pct / five_reset / seven_reset は冒頭の一括 jq で読んでいる
# (resets_at = 各ウィンドウがリセットされる時刻 (Unix epoch 秒)。残り時間表示に使う)
# 目盛り (想定%) の色。90 (dark gray) は暗すぎたので 37 (light gray) にしている
gray_fg="\033[37m"
dim_fg="\033[90m"        # ペース行の「まだ来ていない未来」だけに使う (地の色として沈ませたい)
bg_in="\033[42;30m"      # ペース行: 想定内の消化 (緑背景 + 黒文字。1 行目の branch と同配色)
bg_over="\033[41;30m"    # ペース行: 前借り (赤背景 + 黒文字)
under_sgr="\033[4;1m"    # ペース行の当日 (背景色と反転は競合するので下線を使う)
# ペース行: 使えるのに使っていない過去と「余裕」。シアン (36m) は緑背景と隣り合うと見分けが付かない
# (glogx の盤でユーザー指摘 2026-09-01) ので明るい青にする。🚨 src/ratelimit/usage/pace.go の paceUnspent と
# 同じ値にすること (乖離は src/ratelimit/usage/pace_drift_test.go の TestPaceColorsMatchStatusline が検出する)
unspent_fg="\033[94m"

now=$(date +%s)

# 利用枠を glogx / bin/ratelimit / pro-con へ渡す。
# 🚨 この rate_limits は Claude Code が推論の応答ヘッダから得た値で、サーバを余計に叩かない。
#   以前の出所の `claude -p /usage` は 1 回ごとに /api/oauth/usage を叩き、glogx が 1 分ごとに取ったら 429 になった。
#   読む側は src/ratelimit/usage/statusline.go (ファイル名・項目の名前はそこと 1:1。乖離は statusline_test.go が
#   このスクリプトを実際に走らせて検出する)。
# 🚨 描画は送信が無くても refreshInterval (60 秒) ごとに起き、そのたびに最後に受け取った (古いかもしれない) 値が来る。
#   放置したセッションが新しい値を上書きしないよう、既にあるファイルより新しい観測のときだけ書き換え、observedAt は
#   「誰かが新しい値を受け取った時刻」にする。このセッションの transcript がファイルより新しければ、ファイルを書いた後に
#   やり取りがあった = 今の値を受け取っているとみなす (rl_fresh。放置したセッションの transcript は古い)。窓ごとに、
#   リセット時刻が後の観測 (次の窓) は誰の描画でも採り、それ以外は rl_fresh のセッションのものだけを採る (上下どちらへも)。
#   リセット時刻の差が rl_same_window 秒以内なら同じ窓とみなす (ヘッダの値が揺れても、放置したセッションの古い観測が
#   「後のリセット時刻」で勝たないように。揺れるかは未実測)。値の無い窓 (リセットを過ぎて落とされた窓) は新しい観測に数えない。
#   🚨 同じ窓を「使用率の高い方が新しい」で比べない。一度どこかから高すぎる値 (2026-10-19 に 7d=99%。サーバと
#   Claude Code の今の値は 38%。出所は未特定) が入ると、リセットまで正しい値で上書きできなくなる。放置したセッションも
#   同じ窓では書かせない (その値を 60 秒ごとに描き直すので、高い値を書き戻し続ける)。
#   値が変わらなくても (使用率は整数に切り捨てるので、軽い利用では 15 分動かないことがある)、rl_fresh なら observedAt を進める。
#   transcript の更新は応答を伴わないこと (ローカルのコマンド・送信した直後・中断やエラーで応答が来なかった送信) もあるので、
#   rl_fresh でも前回の応答の古い値を書くことがある。次に応答を受け取ったセッションが書き直すまでの間 (最長は
#   statuslineMaxAge で予備へ落ちるまで) だけずれる。張り付く旧規則より、ずれが自然に消える方を採る。
# writers には窓ごとに、その値を書いたセッション (by: transcript のパス。設定ディレクトリとセッション ID が分かる)・
#   その Claude Code の版・書いた時刻を残す。値の出所が疑わしいとき (サーバの値と食い違う) に、どのセッションが書いたかを
#   後から辿るため (2026-10-19 の 7d=99% は出所を特定できなかった)。値を書き換えなかった窓は前の記録を引き継ぐ。
# tmp + mv で読み手に書きかけを見せない。失敗しても描画は続ける。
rl_same_window=600
rl_newer() {  # rl_newer <新 %> <新リセット> <旧 %> <旧リセット> → 採る観測なら 0 (次の窓以外は rl_fresh のときだけ)
  [ -n "$1" ] || return 1
  # 桁が多すぎる値 (ミリ秒・桁あふれ。[ が失敗する) は新しい観測に数えない。既にファイルに入っている壊れた値は
  # 「値が無い」とみなし、正しい観測で上書きできるようにする (比べる前に検査しないと、壊れた値が一度入ると窓が固まる)
  [ "${#1}" -le 3 ] && [ "${#2}" -le 12 ] || return 1
  [ "${#3}" -le 3 ] && [ "${#4}" -le 12 ] || return 0
  [ -n "$3" ] || return 0
  local nr=${2:-0} or=${4:-0}
  [ "$nr" -gt $(( or + rl_same_window )) ] && return 0
  # rl_fresh のセッションは窓を問わず採る。ファイルのリセット時刻の方が後ろにずれて入っていても、それを直せるように
  [ -n "$rl_fresh" ] && { [ "$1" != "$3" ] || [ "$nr" != "$or" ]; } && return 0
  return 1
}
write_rate_limits() {
  [ -n "$five_pct$seven_pct" ] || return 0
  local dir="${XDG_CACHE_HOME:-$HOME/.cache}/glog" fr sr ver by me w5="null" w7="null"
  local f p old="" o5p="" o5r="" o7p="" o7r="" changed="" rl_fresh=""
  # desktop (別のアカウントで動くことがある) の値は別のファイルへ書く。CLI の読み手 (glogx・pro-con・CLI のセッションの bin/ratelimit) は
  # claude-rate-limits.json だけを読むので、desktop のアカウントの値を CLI の枠と読まない。desktop のファイルは desktop のセッションの
  # bin/ratelimit と mod の ratelimit-warn が読む。
  # 印は desktop の mod が渡す surface と、desktop が起こしたセッションの環境の両方で見る (どちらの経路で呼ばれても分ける)
  f="$dir/claude-rate-limits.json"
  if [ "$surface" = desktop ] || [ "${CLAUDE_CODE_ENTRYPOINT:-}" = claude-desktop ]; then
    # desktop のセッションの Bash から起こした claude は、desktop の印を環境から引き継いだまま CLI のアカウントで動く。その枠を desktop の
    # ファイルに書かない。CLAUDECODE は Claude Code が Bash の子に付ける印で、desktop が起こしたセッション自身には無い (2.1.355 で実測)
    [ -z "${CLAUDECODE:-}" ] || return 0
    f="$dir/claude-rate-limits-desktop.json"
    # desktop の mod は transcript のパスを渡さないので、セッション ID から探す (無いと rl_fresh にならず、次の窓が来るまで最初の値のまま残る)。
    # $transcript には入れない: 下の advisor の表示が、描画のたびに長い transcript を読むようになる
    case "$session_id" in ''|*[!0-9A-Za-z-]*) ;; *)
      for p in "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$session_id".jsonl; do [ "$p" -nt "$f" ] && rl_fresh=1; done ;;
    esac
  fi
  if [ -n "$transcript" ] && [ "$transcript" -nt "$f" ]; then rl_fresh=1; fi
  to_int "$five_reset"; fr=$REPLY
  to_int "$seven_reset"; sr=$REPLY
  # JSON の文字列へそのまま入れるので、版の形 (数字・英字・. + -) 以外は捨てる
  case "$cc_version" in ''|*[!0-9A-Za-z.+-]*) ver="" ;; *) ver=$cc_version ;; esac
  # by も JSON の文字列へそのまま入れるので、パスの形 (英数字・. _ / + -) でなければセッション ID、それも違えば空にする
  by=$transcript
  case "$by" in ''|*[!0-9A-Za-z._/+-]*) by=$session_id ;; esac
  case "$by" in *[!0-9A-Za-z._/+-]*) by="" ;; esac
  printf -v me '{"by":"%s","version":"%s","at":%s}' "$by" "$ver" "$now"
  [ -d "$dir" ] || mkdir -p "$dir" 2>/dev/null || return 0
  [ -f "$f" ] && { IFS= read -r old < "$f"; } 2>/dev/null
  local re='^\{"observedAt":[0-9]+,"five_hour":\{"used_percentage":([0-9]+|null),"resets_at":([0-9]+|null)\},"seven_day":\{"used_percentage":([0-9]+|null),"resets_at":([0-9]+|null)\}'
  if [[ $old =~ $re ]]; then
    o5p=${BASH_REMATCH[1]} o5r=${BASH_REMATCH[2]} o7p=${BASH_REMATCH[3]} o7r=${BASH_REMATCH[4]}
    [ "$o5p" = null ] && o5p=""; [ "$o5r" = null ] && o5r=""
    [ "$o7p" = null ] && o7p=""; [ "$o7r" = null ] && o7r=""
  fi
  # 前の記録は自分が書く形と完全に一致するときだけ引き継ぐ (形の違うものをそのまま書き戻すと JSON を壊しうる)
  local wre='"writers":\{"five_hour":(null|\{"by":"[0-9A-Za-z._/+-]*","version":"[0-9A-Za-z.+-]*","at":[0-9]+\}),"seven_day":(null|\{"by":"[0-9A-Za-z._/+-]*","version":"[0-9A-Za-z.+-]*","at":[0-9]+\})\}'
  if [[ $old =~ $wre ]]; then w5=${BASH_REMATCH[1]} w7=${BASH_REMATCH[2]}; fi
  if rl_newer "$five_pct" "$fr" "$o5p" "$o5r"; then o5p=$five_pct o5r=$fr w5=$me changed=1; fi
  if rl_newer "$seven_pct" "$sr" "$o7p" "$o7r"; then o7p=$seven_pct o7r=$sr w7=$me changed=1; fi
  # 値は同じでも、このセッションにファイルより後のやり取りがあれば observedAt だけ進める (上の注記)
  if [ -n "$rl_fresh" ]; then changed=1; fi
  [ -n "$changed" ] || return 0
  if [ -z "$ver" ] && [[ $old =~ \"version\":\"([0-9A-Za-z.+-]+)\" ]]; then ver=${BASH_REMATCH[1]}; fi
  local tmp="$f.tmp.$$"
  # { } 2>/dev/null で包む: `> "$tmp" 2>/dev/null` だとリダイレクトは左から処理され、tmp を開く失敗が stderr に出る
  if ! { printf '{"observedAt":%s,"five_hour":{"used_percentage":%s,"resets_at":%s},"seven_day":{"used_percentage":%s,"resets_at":%s},"version":"%s","writers":{"five_hour":%s,"seven_day":%s}}\n' \
    "$now" "${o5p:-null}" "${o5r:-null}" "${o7p:-null}" "${o7r:-null}" "$ver" "$w5" "$w7" > "$tmp"; } 2>/dev/null ||
    ! mv -f "$tmp" "$f" 2>/dev/null; then
    rm -f "$tmp" 2>/dev/null
  fi
  return 0
}
write_rate_limits

# 最も広い窓のスロット数 (7d = 7)。狭い窓は括弧の後ろをこの幅まで空白で埋めて、
# 行をまたいだ数値の縦を揃える
PACE_MAX_CELLS=7

# リセット時刻到達後の強調色。SGR 5 (blink) は端末/tmux の対応に依存するため、
# 再描画ごとに epoch 秒の偶奇で赤/黄を入れ替える擬似点滅を重ねる
# (描画が更新されない間は片方の色で止まる)。
blink_color() {
  if [ $(( now % 2 )) -eq 0 ]; then
    printf "\033[5;1;31m"  # blink bold red
  else
    printf "\033[5;1;33m"  # blink bold yellow
  fi
}

# ゲージ本体を組む。結果は GAUGE。
# $1 = 塗るカラム数 / $2 = 経過済みのカラム数 / $3 = 全カラム数 / $4 = 下線を引くカラム (無ければ -1)
#   $1 と $2 の両方未満 = 想定内の消化 (緑背景) / $1 のみ = 前借り (赤背景) /
#   $2 のみ = 使えるのに使っていない過去 (明るい青) / どちらでもない = 未来 (暗灰)
# 1 スロット = 「番号 (半角 1 桁) + 空白」の 2 カラムで、偶数カラムに番号、奇数は空白。
# 塗りはカラムごとなので、番号と空白で色が違えばそのスロットが半分だけ消化されている。
# 🚨 先頭に空白を 1 つ置く (末尾は最終スロットの空白カラムが担うので、括弧の中が
#   " 1 2 3 4 5 " になって左右の余白が揃い、数字が括弧に貼り付かない)。この空白も
#   1 カラム目と同じ塗りにする — 塗らないとゲージの左端に穴が空いて見える。
pace_gauge() {
  local g_fill=$1 g_mark=$2 g_cols=$3 g_at=$4 g_c=0
  GAUGE=""
  while [ "$g_c" -lt "$g_cols" ]; do
    if [ "$g_c" -lt "$g_fill" ] && [ "$g_c" -lt "$g_mark" ]; then
      GAUGE="${GAUGE}${bg_in}"
    elif [ "$g_c" -lt "$g_fill" ]; then
      GAUGE="${GAUGE}${bg_over}"
    elif [ "$g_c" -lt "$g_mark" ]; then
      GAUGE="${GAUGE}${unspent_fg}"
    else
      GAUGE="${GAUGE}${dim_fg}"
    fi
    [ "$g_c" -eq 0 ] && GAUGE="${GAUGE} "   # 左端の余白 (1 カラム目と同じ塗り)
    if [ $(( g_c % 2 )) -eq 0 ]; then
      [ "$g_c" -eq "$g_at" ] && GAUGE="${GAUGE}${under_sgr}"
      GAUGE="${GAUGE}$(( g_c / 2 + 1 ))"
    else
      GAUGE="${GAUGE} "
    fi
    GAUGE="${GAUGE}${reset}"
    g_c=$(( g_c + 1 ))
  done
}

# ペース行: 各ウィンドウの消化ペースを 1 行で出す。
# 窓を等分したスロット (時 / 日) を「番号 + 空白」の 2 カラムとして並べ、その「背景」で
# 消化量を描く。カラム単位に塗るので 0.5 スロット (半日 / 半時間) の端数まで見える。
#   背景緑 = 想定内の消化 / 背景赤 = 前借り / シアン = 使えるのに使っていない過去 /
#   暗灰 = まだ来ていない未来。いま居るスロットは下線。
# 「残り 1 日で 50% 余っている」= 余らせ過ぎ、「残り 5 日で 80% 使った」= 超過、を
# 一目で判定するための行 (残量% だけでは窓のどこにいるか分からない)。
#
# $1 = ラベル ("5h" / "7d") / $2 = 窓の種別 (hour | day) / $3 = used% (整数) / $4 = resets_at
# 結果は PACE_ROW (組めなければ空)。$(...) を使わないため出力しない。
#
# 🚨 窓幅は API から取れないため種別ごとの定数。resets_at - now が窓幅を超える形で
#   返ってきたら経過 0 に clamp する (負の経過で想定率がマイナスになるのを防ぐ)。
# 🚨 この帯と下の状態語 (上限/超過/先行/適正/余裕/余剰) は **glogx が同じ値を持つ二重実装**で、
#   乖離すると同じ枠が 2 画面で違う状態を名乗る。src/ratelimit/usage/pace_drift_test.go が
#   突き合わせているので、ここを変えたら `bash tests/claude/test_statusline.sh` (または
#   `cd src/ratelimit && go test ./usage/ -run TestPaceRulesMatchStatusline -count=1`) を通すこと。
#   🚨 `-count=1` が必要: go test のキャッシュはこのファイルの変更を見ない (実測 2026-09-01)。
# 🚨 想定帯 (band) は種別ごとに変える。5 時間窓は本質的にバースト的で、作業中は
#   「1 時間目に 40% 使った」= +20pt が常態になる。7d と同じ ±10pt では赤が出続けて
#   信号にならないので ±25pt (= ±1.25 時間) にしている。
pace_row() {
  PACE_ROW=""
  local pr_label=$1 pr_kind=$2 pr_used=$3 pr_reset=$4
  local pr_window pr_cell pr_band pr_bunit pr_aunit pr_efmt
  case $pr_kind in
    hour) pr_window=18000;  pr_cell=3600;  pr_band=25; pr_bunit="時"; pr_aunit="時間"; pr_efmt="+%H:%M" ;;
    # 🚨 7d は絶対時刻を出さない (pr_efmt が空)。残り日数で十分で、"8月26日19:18" は
    #   14 カラム使う割に読まれない。5h は「何時に戻るか」が効くので時刻だけ出す。
    day)  pr_window=604800; pr_cell=86400; pr_band=10; pr_bunit="日"; pr_aunit="日";   pr_efmt="" ;;
    *) return ;;
  esac
  [ -n "$pr_used" ] || return
  # resets_at が無い / 数値でない = 窓のどこにいるか分からない。ゲージも想定も出せないので
  # 残量% だけを出す (残量% はどの経路でも必ずどこかに出る、が不変条件)。
  if [ -z "$pr_reset" ] || ! [ "$pr_reset" -ge 0 ] 2>/dev/null; then
    printf -v PACE_ROW "%s %b%3d%%%b" "$pr_label" "$(rate_color "$pr_used")" "$pr_used" "$reset"
    return
  fi

  # --- 窓の位置に依らない部分 (塗る量と幅) ---------------------------------
  # 格子は「窓を ncells 等分したスロット」。位置は「1 セル = 20 / 1 カラム = 10」の固定小数で
  # 持ち、整数演算だけで済ませる。
  # 🚨 カレンダー基準 (ローカルの 0 時 / 毎時 00 分に揃えた格子) にはしない。
  #   曜日ラベルを出していたため必要だったが (窓の区切りが reset 時刻なので、窓を等分した
  #   セルの開始日は実際の今日と最大 12 時間ずれる)、**曜日を出さなくなった時点でカレンダー
  #   基準は何も買わず、端に半端なセルを 1 つ増やすだけ**になった (5 時間窓が 6 セル、
  #   7 日窓が 8 セルになり、両端が窓に少ししか掛からないセルになる)。
  #   曜日・日付をバーに戻すときはカレンダー基準に戻す必要がある。
  # 🚨 切り上げ (少しでも掛かったカラムは掛かっている扱い) を塗りと想定線の両方に同じ規則で
  #   使う。四捨五入にすると、窓の終端がカラムの手前に落ちたときに **今いるカラムが
  #   塗られない** (実測: 残 4 時間で当日のセルが暗いまま)。
  local pr_ncells=$(( pr_window / pr_cell )) pr_ncols=$(( (pr_window / pr_cell) * 2 ))
  local pr_fill=$(( pr_used * pr_ncells * 20 / 100 ))
  [ "$pr_fill" -gt $(( pr_ncells * 20 )) ] && pr_fill=$(( pr_ncells * 20 ))
  local pr_nfill=$(( (pr_fill + 9) / 10 ))
  # 5h (5 スロット) と 7d (7 スロット) で数値の縦を揃えるため、狭い方の後ろを空白で埋める。
  # 🚨 空白は括弧の**外**に置く。括弧の中に入れると「空のスロット」に見えて、その窓が
  #   5 スロットであること自体が読めなくなる。
  local pr_pad="" pr_padn=$(( (PACE_MAX_CELLS - pr_ncells) * 2 ))
  while [ "$pr_padn" -gt 0 ]; do pr_pad="${pr_pad} "; pr_padn=$(( pr_padn - 1 )); done

  # --- リセット済み: 窓の外なので「使った分と使い残し」だけ ------------------
  # リセット時刻を過ぎている = 窓は終わったのにデータが更新されていない。窓の中の
  # 「想定ペース」に意味が無くなる (想定 100% との比較は「余らせ過ぎ」という逆向きの助言に
  # なる) ので、想定・乖離・残り時間・予算・アドバイスを落として (リセット!) を点滅させる。
  # 経過は窓幅ちょうど = 全カラムが「過去」なので、塗った先は全部シアン (使い残し) になる。
  # 現在位置は無いので下線も引かない (-1)。
  if [ "$pr_reset" -le "$now" ]; then
    pace_gauge "$pr_nfill" "$pr_ncols" "$pr_ncols" -1
    printf -v PACE_ROW "%s [%b]%s %b%3d%%%b %b(リセット!)%b" \
      "$pr_label" "$GAUGE" "$pr_pad" "$(rate_color "$pr_used")" "$pr_used" "$reset" \
      "$(blink_color)" "$reset"
    return
  fi

  # --- 窓の中: 想定ペースとの比較 -------------------------------------------
  local pr_rem=$(( pr_reset - now ))
  [ "$pr_rem" -gt "$pr_window" ] && pr_rem=$pr_window
  local pr_elapsed=$(( pr_window - pr_rem ))
  local pr_exp=$(( pr_elapsed * 100 / pr_window ))
  local pr_delta=$(( pr_used - pr_exp ))
  local pr_nmark=$(( (pr_elapsed * 20 / pr_cell + 9) / 10 ))
  # 塗りの色は数値ラベルと同じ想定帯に従わせる。
  # 🚨 帯の中では前借り (赤) / 使い残し (シアン) を出さない。1 カラム = 50/ncells pt なので、
  #   乖離が数 pt でもカラム境界を跨げば半日分の赤が出てしまい、「想定通り」のラベルと
  #   矛盾して見える (実測 2026-08-23)。
  # 🚨 逆に帯の外では、塗りが窓の右端に clamp されると想定線と同じカラムに入り、超過が
  #   1 マスも出なくなる (実績 115% / 想定 99%)。そのときは想定線を 1 カラム戻す。
  #   余り側に同じ補正は要らない: 塗りは clamp されないので、帯の外なら乖離が
  #   1 カラム (= 50/ncells pt) を必ず超え、切り上げ後も必ず差が出る。
  if [ "$pr_delta" -le "$pr_band" ] && [ "$pr_delta" -ge $(( -pr_band )) ]; then
    pr_nmark=$pr_nfill
  elif [ "$pr_delta" -gt "$pr_band" ] && [ "$pr_nfill" -le "$pr_nmark" ]; then
    pr_nmark=$(( pr_nfill - 1 )); [ "$pr_nmark" -lt 0 ] && pr_nmark=0
  fi

  # 乖離 pt を「何セル分か」に換算する (1 セル = 100/ncells pt)。小数第 1 位まで見せたいので
  # 100 倍のまま持ち、表示時に整数部/小数部へ割る。
  local pr_abs=$pr_delta
  [ "$pr_abs" -lt 0 ] && pr_abs=$(( -pr_abs ))
  local pr_amt100=$(( pr_abs * pr_ncells ))
  local pr_amt="$(( pr_amt100 / 100 )).$(( (pr_amt100 % 100) / 10 ))"

  # 状態色とラベルと、ひとことアドバイス。帯の外に 2 段ずつ置く (先行/超過・余裕/余剰)。
  # 余剰は異常ではなく「使えるのに使っていない」信号なので警告色 (赤/黄) を使わず
  # magenta にする。
  # 🚨 100% 到達は乖離に関わらず赤 + 「上限」にする。乖離が +18pt でも「先行 (黄)」で
  #   済ませない (上限に届いている事実の方が重い)。
  # 🚨 状態の語は全て 2 文字 (4 カラム) に揃える。語の幅が変わると、その後ろの残り時間・
  #   予算が行ごとに横へずれる (実測: 余裕 4 カラム / 想定通り 8 / 余らせ過ぎ 10)。
  # 🚨 帯の中 (適正) も語を出す。空にすると乖離 pt の直後がその行だけ残り時間になり、
  #   他の状態の行と縦が揃わない (実測: 5h に「余裕」があるのに 7d には何も無い、と読めた)。
  # 🚨 アドバイスは「語で言えないこと」だけを持つ: 帯の中は語 (適正) で足りるので出さない。
  #   命令句 (使うのを絞る / もう少し使える) も語と色が既に言っているので持たない。
  local pr_color pr_word pr_advice pr_advice_sgr=""
  if [ "$pr_used" -ge 100 ]; then
    pr_color="$red_fg";     pr_word=" 上限"; pr_advice="リセット待ち"
    pr_advice_sgr="$bg_over"     # 行動が強制される唯一の状態なので背景で強調する
  elif [ "$pr_delta" -ge $(( pr_band * 2 )) ]; then
    pr_color="$red_fg";     pr_word=" 超過"; pr_advice="${pr_amt}${pr_aunit}分の前借り"
  elif [ "$pr_delta" -ge "$pr_band" ]; then
    pr_color="$yellow_fg";  pr_word=" 先行"; pr_advice="${pr_amt}${pr_aunit}分の前借り"
  elif [ "$pr_delta" -ge $(( -pr_band )) ]; then
    pr_color="$green_fg";   pr_word=" 適正"; pr_advice=""
  elif [ "$pr_delta" -ge $(( -pr_band * 5 / 2 )) ]; then
    pr_color="$unspent_fg"; pr_word=" 余裕"; pr_advice="${pr_amt}${pr_aunit}分の余り"
  else
    pr_color="$magenta_fg"; pr_word=" 余剰"; pr_advice="${pr_amt}${pr_aunit}分の余り"
  fi

  # 下線は「いま居るスロット」の番号に引く (経過を 1 セルで割った位置)
  pace_gauge "$pr_nfill" "$pr_nmark" "$pr_ncols" $(( (pr_elapsed / pr_cell) * 2 ))
  local pr_cells=$GAUGE

  # 1 セルあたり予算。残りが 1 セル未満のときは %/セル を出さない: 「残 12 時間で
  # 110.0%/日」はその 1 日が来ないので実行不能な数字になる。残枠をそのまま出す。
  local pr_left=$(( 100 - pr_used )) pr_budget pr_burn10
  [ "$pr_left" -lt 0 ] && pr_left=0
  if [ "$pr_rem" -ge "$pr_cell" ]; then
    pr_burn10=$(( pr_left * pr_cell * 10 / pr_rem ))
    printf -v pr_budget "%d.%d%%/%s" $(( pr_burn10 / 10 )) $(( pr_burn10 % 10 )) "$pr_bunit"
  else
    printf -v pr_budget "残枠%d%%" "$pr_left"
  fi

  # 残り時間 + リセットの絶対時刻。絶対時刻が取れない環境 (fmt_epoch 失敗) では括弧を
  # 落とす (中身の無い "()" をぶら下げない)。
  fmt_remaining "$pr_rem"
  local pr_remlab=$REPLY pr_at=""
  # 🚨 このガードは出力を変えない (空の書式で呼んでも fmt_epoch は空を返す) が、外すと
  #   7d の描画ごとに date が 1〜2 回 fork される。統合テストからは見えないので、
  #   「冗長だから」と外さないこと (冒頭の jq 一括化と同じ理由)。
  if [ -n "$pr_efmt" ]; then
    fmt_epoch "$pr_reset" "$pr_efmt"
    [ -n "$REPLY" ] && pr_at=" ($REPLY)"
  fi

  # アドバイスが無い状態 (適正) では区切りごと落とす (末尾に空白をぶら下げない)。
  # 🚨 区切りは中黒でなく空白 1 つ。項目 (残N / N%/日 / N日分の…) は形が違うので
  #   中黒が無くても切れ目が読め、1 行あたり 4 カラム縮む。
  local pr_tail_advice=""
  [ -n "$pr_advice" ] && printf -v pr_tail_advice " %b%s" "$pr_advice_sgr" "$pr_advice"

  # 残り時間・予算・アドバイスも状態色で出す (足りていないのか余っているのかを、行の
  # どこを読んでも同じ色で言う)。想定% だけはグレーのままにする — これは状態ではなく
  # 「比較対象の目盛り」なので、状態色に混ぜると読み手が符号を取り違える。
  # 🚨 数値は桁を固定して右詰めにする (使用率・想定率は 3 桁、乖離 pt は符号込み 4 桁)。
  #   桁数で後ろがずれると、5h と 7d の行で同じ項目が縦に揃わない。
  printf -v PACE_ROW "%s [%b]%s %b%3d%%%b %b想定%3d%%%b %b%+4dpt%s %b残%s%s %s%b%b" \
    "$pr_label" "$pr_cells" "$pr_pad" "$pr_color" "$pr_used" "$reset" \
    "$gray_fg" "$pr_exp" "$reset" "$pr_color" "$pr_delta" "$pr_word" \
    "$pr_color" "$pr_remlab" "$pr_at" "$pr_budget" "$pr_tail_advice" "$reset"
}

pace_row 5h hour "$five_pct"  "$five_reset";  pace_five=$PACE_ROW
pace_row 7d day  "$seven_pct" "$seven_reset"; pace_seven=$PACE_ROW

# Session name segment (leading space, empty when the name cannot be resolved).
# 表示するのは session id ではなく **名前** (例: dotfiles-f5)。ListAgents が出す ref
# (`[d8a71f]`) も session id も SendMessage の宛先にはならず、宛先に使えるのは名前だけ。
# 名前は stdin JSON に無いので、Claude Code 自身が書いている
# ~/.claude/sessions/<pid>.json の sessionId → name を突き合わせて引く。
# 🚨 キャッシュしないこと。名前は改名でき、古い名前は「存在しない宛先」になる
#    (表示が空になるのは実害が無いが、間違った宛先は投げ先を間違えさせる)。
# 🚨 fork を増やさないこと (冒頭の jq 一括化と同じ理由)。走査は bash の文字列操作だけ。
# 🚨 死んだ pid の json は読み飛ばすこと。同じ sessionId の古い json が残ることがあり、
#    そこに入っているのは改名前の名前。
resolve_session_name() {  # 結果は REPLY (引けなければ空)
  REPLY=""
  local sid="$1" f content pid
  local -a cand=()
  [ -n "$sid" ] || return 0
  # 第 1 段 (fork 0): 候補を絞るだけの粗いフィルタ。sid が入れ子に現れるだけのファイルも
  # ここは通す (判定は第 2 段が行う)。死んだ pid の json は読み飛ばす — 同じ sessionId の
  # 古い json が残り、そこに入っているのは改名前の名前 = 存在しない宛先。
  for f in "$HOME"/.claude/sessions/*.json; do
    [ -e "$f" ] || continue                 # 無マッチの glob はリテラルのまま残る
    pid=${f##*/}; pid=${pid%.json}
    # 数字の判定は列挙で書く (範囲 [!0-9] は locale の照合順で全角数字を通す)
    case "$pid" in ''|*[!0123456789]*) continue ;; esac
    kill -0 "$pid" 2>/dev/null || continue
    content=""
    IFS= read -r -d '' content < "$f" || true   # 1 行 JSON なので行単位では読めない
    case "$content" in *"$sid"*) cand+=("$f") ;; esac
  done
  [ "${#cand[@]}" -gt 0 ] || return 0
  # 第 2 段: 構造の判定は jq に任せる。文字列一致では入れ子
  # ("resumedFrom":{"sessionId":…} / "meta":{"name":…}) をトップレベルと区別できず、
  # **別セッションの名前**を出しうる (実測 2026-09-16: 文字列一致だけの第 1 版は
  # その 2 形で誤爆した。回帰テストは tests/claude/test_statusline.sh)。
  # 🚨 第 1 段で候補を絞ってから渡すこと。jq は複数ファイルを 1 つのストリームとして読むので、
  #    途中の 1 件が壊れていると (起動中セッションの書きかけ json) そこでストリームごと
  #    止まり、後続の健全なファイルを読まない (実測: rc=5・出力なし)。
  read -r REPLY < <(jq -r --arg sid "$sid" \
    'select(.sessionId == $sid) | .name // empty' "${cand[@]}" 2>/dev/null) || REPLY=""
}
# session_id が stdin JSON に無い版でも動くように、transcript のファイル名から補う
# (~/.claude/projects/<slug>/<session-id>.jsonl)。ここも fork 0。
if [ -z "$session_id" ] && [ -n "$transcript" ]; then
  session_id=${transcript##*/}
  session_id=${session_id%.jsonl}
fi
resolve_session_name "$session_id"
session_name=$REPLY
session_part=""
if [ -n "$session_name" ]; then
  session_part=" ${yellow_fg}[@${session_name}]${reset}"
fi

# Model segment (leading space, empty when not provided).
model_part=""
if [ -n "$model_name" ]; then
  model_part=" ${cyan_fg}[${model_name}]${reset}"
fi

# Context window usage segment (sits to the right of the model). Claude Code
# provides the live numbers on stdin under .context_window, so we read them
# directly: total_input_tokens is what occupies the window,
# context_window_size is the model's limit, used_percentage drives the
# fullness color. (No transcript parsing: this is exact and per-render cheap.)
ctx_part=""
if [ -n "$ctx_used" ] && [ "$ctx_used" -gt 0 ] 2>/dev/null; then
  used_label=$(human_tokens "$ctx_used")
  if [ -n "$ctx_size" ] && [ "$ctx_size" -gt 0 ] 2>/dev/null; then
    ctx_disp="${used_label}/$(human_tokens "$ctx_size")"
  else
    ctx_disp="$used_label"
  fi
  # 🚨 使用率が取れない (欠けている / 整数化できない) ときは 0% とみなさない。緑に倒すと
  # 「判定できない」が「余裕がある」に見える。トークン数は出せるので区切りは残し、色だけ灰にする
  if [ -n "$ctx_pct" ]; then
    cc=$(rate_color "$ctx_pct")
  else
    cc="$gray_fg"
  fi
  ctx_part=" ${cc}[ctx:${ctx_disp}]${reset}"
fi

# Effort segment (leading space). .effort.level is the current reasoning
# effort (e.g. low / medium / high / xhigh), provided directly on stdin.
effort_part=""
if [ -n "$effort_level" ]; then
  effort_part=" ${magenta_fg}[effort:${effort_level}]${reset}"
fi

# Advisor segment (effort の右). advisor は executor(本体モデル) と対の概念なので
# 設定時の色は model セグメントと同じ cyan に揃える。未設定時は赤で「未設定」と明示。
# statusLine の stdin JSON に advisor フィールドは無い (公式スキーマで確認済み) ため、
# transcript から読む: 各 assistant 行トップレベルの .advisorModel が現在値 (未選択時
# はキー自体が無い)。末尾の該当行が現在の選択を反映する (/advisor 変更後、次の
# assistant ターンで更新される)。transcript_path も stdin JSON から取る。
# settings.json の advisorModel は使わない: user 設定のみで project/local 上書きを
# 取りこぼす上、運用によっては頻繁にリセットされ (dotfiles では make pull) 「実際に
# 効いている advisor」を transcript ほど正確に反映しないため。代償は設定直後〜次の
# assistant ターンまで赤い「未設定」が出る 1 ターンのラグ (自己修復する)。
# 結果は ADVISOR_LABEL / ADVISOR_COLOR。
resolve_advisor() {
  ADVISOR_LABEL="未設定"
  ADVISOR_COLOR="$red_fg"
  if [ -n "$transcript" ] && [ -f "$transcript" ]; then
    # 末尾から辿り、最初に見つかった advisorModel 行 = 最新。行を逆順に流すコマンドは
    # 環境で違う (GNU: tac / BSD・macOS: tail -r) ので、OS 名ではなく tac の有無で選ぶ
    # (Darwin + coreutils・FreeBSD・GNU をどれも取り違えない)。`command -v` は bash の
    # builtin でフォークは増えない。tac も tail -r も無い環境 (applet を削った busybox 等)
    # では advisor が黙って「未設定」に劣化する — 表示の劣化だけで他への影響はない。
    # 全行 grep して tail -1 を採る方式にはしない: advisor 設定済みなら該当行は末尾付近に
    # あり、逆順 + grep -m1 は巨大な transcript でも最初の一致で打ち切れる (該当行が 1 つも
    # 無いときだけは、どちらの方式でも全走査になる)。
    if command -v tac >/dev/null 2>&1; then
      advisor_rev_cat="tac"
    else
      advisor_rev_cat="tail -r"
    fi
    advisor_model=$($advisor_rev_cat "$transcript" 2>/dev/null | grep -m1 '"advisorModel"' | jq -r '.advisorModel // empty' 2>/dev/null)
    if [ -n "$advisor_model" ]; then
      # 表示名は id の構造から導出する (model.display_name のような整形名は stdin に無い)。
      # `claude-<family>-<major>[-<minor>]` の family を頭大文字にし、続く 1〜2 桁の数値
      # フィールドを "." で繋ぐ: claude-opus-4-8 → Opus 4.8 / claude-haiku-4-5-20251001 →
      # Haiku 4.5 (数値でないフィールドで打ち切るので末尾の日付は落ちる)。version に食い込む
      # 修飾子は先に切る: Vertex の `@YYYYMMDD` と Bedrock の `:0` を残すと、minor が
      # 「数値でない」と判定されて claude-sonnet-4-5@20250929 が "Sonnet 4" になる (誤表示は
      # 生 id 表示より悪い)。
      # id → 表示名のハードコード表は持たない: 新モデルが出るたび追加漏れでドリフトする
      # (claude-opus-5 が未登録で生の id を出していた実例あり、2026-07-27 に発覚)。
      # 導出できない形 (旧 `claude-3-5-sonnet-*` のような version 先行 id、version を持たない
      # id、provider 修飾付きの `us.anthropic.claude-*`) は従来どおり生の id をそのまま出す。
      ADVISOR_LABEL="$advisor_model"
      if [ "${advisor_model#claude-}" != "$advisor_model" ]; then
        advisor_rest="${advisor_model#claude-}"
        advisor_rest="${advisor_rest%%@*}"
        advisor_rest="${advisor_rest%%:*}"
        advisor_family="${advisor_rest%%-*}"
        advisor_ver=""
        if [[ "$advisor_family" =~ ^[a-z]+$ && "$advisor_rest" == *-* ]]; then
          IFS='-' read -r -a advisor_ver_fields <<< "${advisor_rest#*-}"
          for advisor_field in "${advisor_ver_fields[@]}"; do
            [[ "$advisor_field" =~ ^[0-9]{1,2}$ ]] || break
            advisor_ver="${advisor_ver:+$advisor_ver.}$advisor_field"
          done
        fi
        [ -n "$advisor_ver" ] && ADVISOR_LABEL="${advisor_family^} $advisor_ver"
      fi
      ADVISOR_COLOR="$cyan_fg"
    fi
  fi
}
resolve_advisor
advisor_part=" ${ADVISOR_COLOR}[advisor:${ADVISOR_LABEL}]${reset}"

# 1 行目: directory, branch, session, model, context, effort, advisor / 2 行目以降: 各ウィンドウの
# 消化ペース (5h → 7d)。
# statusline は複数行出力をサポートする (公式 docs の Display multiple lines)。
# rate limit が無いとき (Free tier 等) は 2 行目以降を出さない。ペース行は
# used_percentage があれば必ず出す (resets_at が無い / リセット済みのときは、出せる範囲に
# 縮めて出す — 残量% がどの経路でも必ずどこかに出る、が不変条件)。
# Each non-first segment carries its own leading space. (No right-alignment:
# the statusLine command runs without a controlling TTY so `tput cols` reports
# the wrong width and the line would overflow past the right edge.)
printf "%b%b%b%b%b%b%b" "$dir_part" "$branch_part" "$session_part" "$model_part" "$ctx_part" "$effort_part" "$advisor_part"
if [ -n "$pace_five" ]; then
  printf "\n%b" "$pace_five"
fi
if [ -n "$pace_seven" ]; then
  printf "\n%b" "$pace_seven"
fi
