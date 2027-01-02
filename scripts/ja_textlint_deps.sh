#!/usr/bin/env bash
# bin/ja-textlint の依存 (textlint) を入れて起動できることを確かめ、確かめた lock の sha256 を記録する。
# setup.sh が呼ぶ。単体でも打てる: scripts/ja_textlint_deps.sh (引数なし)
#
# いつ要るか: lock (_claude/skills/ja-writing/textlint/package-lock.json) を変えた commit を pull した後。
#   Claude Code の hook は依存を入れずに ja-textlint を起こすので (JA_TEXTLINT_NO_INSTALL)、入れ直すまで
#   hook の textlint の知らせが出ない。_zshrc は記録 (_zshrc の節が state と呼ぶファイル) と lock を比べ、違えば setup.sh の再実行を促す。
#
# 確かめる相手は ~/dotfiles の lock と ~/dotfiles/bin/ja-textlint。この script の置き場には依らない
#   (worktree の写しを打っても、~/dotfiles を確かめて記録する)。
#
# 結果の読み方:
#   rc 0  = 起動できた。標準出力に `ja-textlint: textlint v16.2.6` の形の 1 行を出し、記録を書いた
#   rc 1  = 起動できない (npm・node が無い、npm ci の失敗、Node が古い、依存のフォルダが壊れている)、確かめている間に lock が変わった、
#           記録を書けない。理由は標準エラーに出る。起動できない・lock が変わったときは、記録に触らない
#           (前の記録があれば、_zshrc は促し続ける)
#   rc 64 = 使い方の誤り
#
# _zshrc の案内と実際がずれる形:
#   促されない   = 記録した後に依存のフォルダ (~/.cache/ja-textlint/<lock の hash>/) を消したとき (記録は lock の sha256 だけを持つ)。
#                  bin/ja-textlint を手で打つか、これを打ち直すと入る。一度も記録していないマシン (npm が無い・初回に失敗した) も促されない
#   促され続ける = lock が変わった後、bin/ja-textlint を手で打って依存を入れただけのとき。これか setup.sh を打つと記録が追い付く
#   入らない     = 依存のフォルダが、textlint を実行できない形で残っているとき (中身を消した等)。bin/ja-textlint は入れ直さずに、
#                  そのフォルダのパスと「消してから打ち直す」を出して止まり、ここは rc 1 になる。出たフォルダを消してから打ち直す。
#                  npm の bin-links=false で入れたときも rc 1 になるが、フォルダは残らない (その設定を外してから打ち直す)

set -euo pipefail
unset CDPATH

case "${1:-}" in
  -h | --help)
    sed -n '2,/^$/p' "$0" | sed -e 's/^# \{0,1\}//'
    exit 0
    ;;
  "") ;;
  *)
    echo "ja_textlint_deps: 引数は取らない (--help で使い方)" >&2
    exit 64
    ;;
esac

# script の置き場から決めない: worktree の写しを打つと、_zshrc が見ているのとは別の lock の sha256 を記録し、
# ~/dotfiles の lock の依存が無いままでも促さなくなる
dotfiles="$HOME/dotfiles"
lock="$dotfiles/_claude/skills/ja-writing/textlint/package-lock.json"
# 記録の置き場と sha256 の取り方は setup.sh・bin/backup_karabiner_config.sh・bin/restore_karabiner_config.sh にも同じ形で在るが、関数に寄せない。
# 重なるのは 1 行の式 2 つで、失敗の扱いが書き手ごとに違う。読み手の _zshrc も、起動のたびに通るので関数を読み込まない。ここと _zshrc のずれは tests/zshrc/test_dotfiles_check_result_ownership.sh が落とす
state_dir="${XDG_STATE_HOME:-$HOME/.local/state}/dotfiles"
state="$state_dir/ja-textlint-lock.sha256"

lock_sha() { shasum -a 256 "$lock" | awk '{print $1}'; }

before="$(lock_sha)" || {
  echo "ja_textlint_deps: lock を読めない (${lock})" >&2
  exit 1
}

# 呼び出し元の cwd で起こさない: nodenv は cwd の .node-version で Node を選ぶので、古い Node を指す repo の中で
# setup.sh を打つと起動に失敗する。JA_TEXTLINT_NO_INSTALL も外す (継承していると、依存を入れずに rc 69 で終わる)。
# 標準エラーは受けずに流す: 初めて入れるときの npm の進み具合と、失敗の理由がそこに出る
rc=0
ver="$(cd "$dotfiles" && env -u JA_TEXTLINT_NO_INSTALL bin/ja-textlint --version </dev/null)" || rc=$?
if [ "$rc" -ne 0 ] || [ -z "$ver" ]; then
  echo "ja_textlint_deps: ja-textlint を起動できない (rc=${rc}。理由は上の行)" >&2
  exit 1
fi

# 起動を確かめた lock と記録する lock を同じものにする。起動の間 (npm ci なら秒〜分) に pull が入ると、入れていない lock の
# sha256 を記録し、_zshrc が促さなくなる。
# 下の sha256 を取った後から記録を書き終えるまで (mkdir を起こして書く間) に変わった lock は見逃す: 古い sha256 が新しい時刻で残り、
# _zshrc は時刻の比較で止まる。記録の時刻を lock の時刻に揃えれば閉じるが、_zshrc が一致のときに打つ touch に同じ窓が残る。
# pull と重なって案内が出なかった実例が出たら、両方を揃える
after="$(lock_sha)" || {
  echo "ja_textlint_deps: lock を読めない (${lock})" >&2
  exit 1
}
if [ "$before" != "$after" ]; then
  echo "ja_textlint_deps: 起動を確かめている間に lock が変わった。もう一度打つ" >&2
  exit 1
fi

# 記録を書くのはここだけにする。bin/ja-textlint にも書かせると、手で打って依存を入れたときに案内が消えるが、
# hook が Markdown を書くたびに起こす経路に、~/dotfiles の lock かの判定と記録の比較が乗る。
# 別の名前で書いてから改名する形にしない。直接書くと、途中で失敗したときに前の記録が空で新しい時刻のファイルになるが、ここに来るのは
# 今の lock の依存を入れて起動を確かめた後なので、_zshrc が促さないのは正しい (次に lock が変われば、空の記録とは違うので促す)
if ! { mkdir -p "$state_dir" && printf '%s\n' "$after" >"$state"; }; then
  echo "ja_textlint_deps: 記録を書けない (${state})" >&2
  exit 1
fi
echo "ja-textlint: textlint ${ver%%$'\n'*}"
