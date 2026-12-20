#!/usr/bin/env bash
# shellcheck disable=SC2034  # TT_FLOAT_* は呼び出し側 (tmux-toast / tmux_agent_panel.sh) が
#   読む出力変数。このファイル自身では使わないので、ファイル単位で宣言する
#   (行内 `;` 区切りの代入には、直前行の disable が最初の 1 つにしか効かないため)
# tmux_float_geometry.sh — floating pane (tmux 3.7+ の new-pane -x/-y/-X/-Y) の
# ジオメトリを決める共通ロジックと、作るときの共通の入口 (tt_float_new_pane)。bin/tmux-toast と
# scripts/tmux_agent_panel.sh が使う。
#
# 🚨 tmux は「幅 == window 幅」も「高さ == window 高さ」も受理しない
#    (rc=1 / "size or position too large"。幅は 2026-08-21、高さは 2026-09-15 に実測)。
#    1 引いて渡すのが唯一の防御で、失敗は呼び出し側で無音になりやすい
#    (toast は `|| exit 0`、panel は `|| return 1` で黙って縮退する) ため気づけない。
#
# 🚨 この計算を呼び出し側へコピーしないこと。2 箇所に分かれていた間、panel 側だけが
#    `-gt` + `w=$win_w` で「幅 == window 幅」を許しており、**幅 150 以下の window では
#    panel が一度も出なかった** (toast 側は同じ罠を
#    2026-08-21 に踏んで直していたが、その知識が panel には伝わっていなかった)。
#
# tt_float_geom <win_w> <win_h> <want_w> <want_h> <anchor>
#   anchor: top-right (右上に貼る) | bottom-right (右下に貼る)
# 結果は TT_FLOAT_W / TT_FLOAT_H / TT_FLOAT_X / TT_FLOAT_Y へ入れる
#   (行ごとの $( ) = fork を避けるための REPLY 返し。panel の描画ループは 2 秒周期で回る)
# 戻り値: 入力に非数値・空があれば 1 (呼び出し側は通知/パネルを諦めて縮退する)
tt_float_geom() {
  local win_w="$1" win_h="$2" w="$3" h="$4" anchor="$5" x y v
  # 🚨 文字種の判定は範囲式 [0-9] でなく明示列挙で書く (ja_JP.UTF-8 では全角数字が
  #    [0-9] を通り、後段の算術が落ちる。_claude/rules/shell-numeric-gate-explicit-digits.md)
  for v in "$win_w" "$win_h" "$w" "$h"; do
    case "$v" in ''|*[!0123456789]*) return 1 ;; esac
  done
  [ "$w" -ge "$win_w" ] && w=$((win_w - 1))
  [ "$w" -lt 1 ] && w=1
  [ "$h" -ge "$win_h" ] && h=$((win_h - 1))
  [ "$h" -lt 1 ] && h=1
  x=$((win_w - w))
  case "$anchor" in
    bottom-right) y=$((win_h - h)) ;;
    *)            y=0 ;;
  esac
  [ "$x" -lt 0 ] && x=0
  [ "$y" -lt 0 ] && y=0
  TT_FLOAT_W="$w"; TT_FLOAT_H="$h"; TT_FLOAT_X="$x"; TT_FLOAT_Y="$y"
  return 0   # 🚨 直前の [ ] の rc を関数の rc にしないこと (呼び出し側は || で縮退する)
}

# tt_float_new_pane [-t <target>] -- <new-pane の引数...>
#   zoom していない window にだけ floating pane を作る。new-pane の出力 (-P の pane id) をそのまま出す。
#   zoom 中なら何も作らず、何も出さずに rc=0 を返す (呼び出し側は空の出力を「作らなかった」と読む)。
#
# 🚨 tmux 3.7b は、zoom 中の window に作った floating pane が消えると (sleep が抜ける・kill-pane・unzoom してから抜ける)
#    サーバごと落ちる (layout_close_pane / layout_destroy_cell の SIGSEGV・SIGABRT。2026-12-20 に隔離したサーバで
#    毎回再現。zoom の前に作った pane は、後から zoom しても落ちない)。
# 🚨 判定と作成を別の tmux の呼び出しに分けないこと。分けると、その間に zoom された window に作って同じ形で落ちる
#    (toast は hook の run-shell -b から遅れて走るので、split の直後の zoom と前後する)。if-shell -F は条件を評価した後、
#    選んだコマンドを同じ client の command queue の直後に入れて続けて実行する。別の client の zoom が間に入らないことは
#    tmux のソースで確かめていない (分けるより窓が狭いことまでは言える)。
#    tmux の CHANGES では 3.7c で「floating pane を作る前に unzoom する (クラッシュの回避)」、3.8 で「zoom 中の pane を
#    消すときのクラッシュ」が直っている。3.7c 以上に上げたら、zoom した window に new-pane -X で sleep 1 の pane を作り、
#    抜けた後もサーバが生きていることを確かめて、この判定を外してよい。
tt_float_new_pane() {
  local target=() cmd="new-pane" a
  if [ "${1:-}" = "-t" ]; then target=(-t "$2"); shift 2; fi
  [ "${1:-}" = "--" ] && shift
  # if-shell は中のコマンドを文字列で受けて tmux の構文で読み直すので、引数を 1 つずつ二重引用符の語にする。
  # 二重引用符の中で tmux が読み替えるのは \ " $ (環境変数の展開)・~ (ホームのパスへの展開)・改行なので、どれも \ で escape する
  # (改行は \n にする)。改行をそのまま入れると、改行の後の空白が落ち、改行の後の # から後がコメントとして消える
  # (2026-12-20 に tmux 3.7b で実測。escape すればどれも 1 byte も変わらずに届く)
  for a in "$@"; do
    a=${a//\\/\\\\}; a=${a//\"/\\\"}; a=${a//\$/\\\$}; a=${a//\~/\\~}; a=${a//$'\n'/\\n}
    cmd+=" \"$a\""
  done
  # 🚨 空の配列を "${target[@]}" で展開しない。bin/tmux-toast は /bin/bash (3.2) の set -u で走り、空の配列の展開が
  #    unbound variable で落ちる (呼び出し側が 2>/dev/null || exit 0 で飲むので、toast が出なくなるだけで気づけない)
  tmux if-shell -F ${target[@]+"${target[@]}"} '#{window_zoomed_flag}' '' "$cmd"
}
