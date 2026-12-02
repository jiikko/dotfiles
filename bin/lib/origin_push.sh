# shellcheck shell=bash
# origin のブランチへ push する道具 (scripts/issue_claim.sh・bin/land) が共有する部品。source して使う。
#
#   origin_push_branch <repo>              push 先のブランチ名を出す (origin の HEAD が指すブランチ)。決まらなければ rc=1
#   origin_push_fetch <repo> <branch>      origin の <branch> だけを fetch して refs/remotes/origin/<branch> を新しくする
#   origin_push_rejected <branch> <file>   `git push --porcelain` の stdout で <branch> への ref が拒否 (`!`) されたか。
#                                          拒否なら理由 (`[rejected] (fetch first)` など) を出して rc=0

origin_push_branch() {
  local repo=$1 b
  # origin の HEAD が今どのブランチを指すかを origin に聞く (refs/remotes/origin/HEAD は clone の時点の値で、GitHub 側で切り替えても更新されない)
  b="$(git -C "$repo" ls-remote --symref origin HEAD 2>/dev/null | awk '$1 == "ref:" && $3 == "HEAD" { sub("^refs/heads/", "", $2); print $2; exit }')"
  if [ -z "$b" ]; then
    b="$(git -C "$repo" symbolic-ref -q --short refs/remotes/origin/HEAD 2>/dev/null || true)"
    b="${b#origin/}"
  fi
  [ -n "$b" ] || return 1
  printf '%s\n' "$b"
}

# fetch は対象のブランチだけに絞る: 関係の無い ref の更新の失敗 (別の fetch が持つ lock 等) で全体が rc≠0 になり、
# push の結果を確かめられなくなる。設定の refspec が対象を含まない clone でも追跡 ref が新しくなる
origin_push_fetch() {
  git -C "$1" fetch -q origin "+refs/heads/$2:refs/remotes/origin/$2"
}

# 拒否の理由の文言 (non-fast-forward / fetch first / incorrect old value provided …) で分けない: 競合の形は文言が増えうる。
# pre-push の検査で落ちると ref の行は出ない (git 2.55.0 で実測) ので、検査の失敗はここで拒否にならない。
# 照合は文字列の末尾の比較で行う (正規表現にすると、ブランチ名の `+` `(` などで外れる)
origin_push_rejected() {
  awk -F'\t' -v t=":refs/heads/$1" \
    '$1 == "!" && length($2) >= length(t) && substr($2, length($2) - length(t) + 1) == t { print $3; found = 1 } END { exit !found }' "$2"
}
