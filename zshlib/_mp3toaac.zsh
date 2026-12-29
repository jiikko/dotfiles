# shellcheck shell=bash
# mp3toaac の対話シェル用の入口。変換の本体は bin/mp3toaac。
# クリップボードの読み取り・パスの解釈・確認は av1ify と同じ関数を使う。

# shellcheck disable=SC1091,SC2296,SC2298  # zsh 固有の自ファイルパス展開 (shellcheck は解析不可)
source "${${(%):-%x}:A:h}/_av1ify.zsh"
# :A にしない。symlink を解決すると $HOME/dotfiles 以外のパスから起動する。
# shellcheck disable=SC2296,SC2298
typeset -g __MP3TOAAC_TOOL="${${(%):-%x}:a:h:h}/bin/mp3toaac"

mp3toaac() {
  # 単独で付けられるオプションだけなら入力なしとみなす。ほかの引数があれば本体に渡し、使い方の誤りは本体が出す。
  local arg
  local -i has_input=0
  for arg in "$@"; do
    [[ "$arg" == --allow-damaged-audio ]] || has_input=1
  done
  if (( has_input )) || ! __av1ify_clipboard_mode_available; then
    "$__MP3TOAAC_TOOL" "$@"
    return
  fi
  __av1ify_targets_from_clipboard mp3toaac || return
  local target
  local -a files=()
  for target in "${__AV1IFY_CLIP_TARGETS[@]}"; do
    if [[ -d "$target" ]]; then
      __av1ify_find_videos "$target"
      # shellcheck disable=SC2154  # reply は __av1ify_find_videos が代入する
      files+=("${reply[@]}")
    else
      files+=("$target")
    fi
  done
  if (( ${#files[@]} == 0 )); then
    print -r -- "エラー: 変換する動画がありません" >&2
    return 1
  fi
  "$__MP3TOAAC_TOOL" "$@" "${files[@]}"
}
