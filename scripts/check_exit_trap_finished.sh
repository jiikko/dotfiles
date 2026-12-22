#!/usr/bin/env bash
# check_exit_trap_finished.sh — いつも bash 3.2 で動くスクリプトが、途中で落ちても rc=0 で終わる形を落とす。
#
# なぜ: macOS の /bin/bash と /bin/sh (3.2) は、`set -e` と EXIT trap があると、展開のエラー (set -u の未設定の変数・`${x:?}`・
#   空の配列の "${a[@]}") で落ちたときの rc が 0 になる。trap の中の $? も 0 なので、`rc=$?; …; exit "$rc"` でも防げない。
#   呼び出し元には成功に見え、テストなら途中で止まったまま緑になる。
#
# 直し方: 最後まで来たことを目印の変数 finished で持ち、EXIT trap で見る (名前もこのとおりにする)。
#     finished=0
#     on_exit() { rc=$?; rm -rf "$tmp"; if [ "$rc" -eq 0 ] && [ "$finished" -ne 1 ]; then echo "途中で終わった" >&2; rc=1; fi; exit "$rc"; }
#     trap on_exit EXIT
#     …
#     finished=1        # 最後の行と、途中の `exit 0` の直前に書く
# 意図的な例外は trap の行に `exit-trap: allow <理由>` を書く。
#
# 対象: git が管理する (未追跡で ignore されていないものも含む) ファイルのうち、shebang が /bin/bash・/bin/sh・`env sh` のもの。vendor/ は除く。
#   `set -e` (shebang の引数・`-o errexit` を含む) と EXIT trap の両方を持つものについて、`finished=1` の代入と、`$finished` を読む式の両方があるかを見る。
#   テストで使い捨ての dir を消すだけなら、手で書かずに tests/lib/cleanup_on_exit.sh の tt_cleanup_on_exit と tt_reached_end を使う
#   (tt_cleanup_on_exit も EXIT trap と数え、tt_reached_end の呼び出しがあるかを見る)。
#   scripts/lib/worktree_scratch.sh の wts_init も EXIT trap と数える (目印は `WTS_FINISHED`。読む式は lib が持つので、`WTS_FINISHED=0` と `WTS_FINISHED=1` があるかを見る)。
# 検出しない形:
#   - shebang が `env bash` のもの。PATH の bash (Homebrew の 5 系) で動き、この形にならない。`/bin/bash <script>` と名指しで起こすと 3.2 で動くが、見ない
#   - 目印を立てる位置の誤り (trap の直後に finished=1 と書く)・読む式が trap の外にある形。ファイルに在るかだけを見る
#   - 上の 2 つ以外の、source した lib が張る trap。EXIT trap を張る lib を足したら、下の $lib_trap に関数名を足す
#   - eval や変数で組んだ trap / set、引用符を連結した trap の本文 ('rm "'"$x"'"')・行継続をまたぐ trap、`shopt -so errexit`
#   - 逆に、文字列の中の ` # ` より後ろは行末コメントと見なして目印を数えない (対策済みでも赤になる。目印を別の行に書けば通る)
#   - 字下げした `set -e` (サブシェルや関数の中だけで付けることが多いので、行頭のものだけを見る)
#   - heredoc の本文 (別のスクリプトを書き出すことが多いので読まない)
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR" || { printf '✗ repo root へ移動できない\n'; exit 1; }

# テスト用の差し替え口: CHECK_EXIT_TRAP_FILES (改行区切りの対象の一覧。発見を飛ばす)
min=20   # shebang が合うファイルの下限 (これより少なければ発見の壊れ)
if [ -n "${CHECK_EXIT_TRAP_FILES:-}" ]; then
  files_raw="$CHECK_EXIT_TRAP_FILES"
  min=1
else
  files_raw="$(git ls-files -co --exclude-standard -- . ':(exclude)vendor')" || { printf '✗ git ls-files が失敗した。検査できないので緑にしない\n'; exit 1; }
fi

prog="$(cat <<'PERL'
use strict; use warnings;
my ($seen, $target, $bad) = (0, 0, 0);
my $lib_trap = qr/(?:^|[;&|!]|\bif\b)[ \t]*(wts_init|tt_cleanup_on_exit)\s/m;
my $sig = qr/(["']?)(?:[A-Za-z][A-Za-z0-9]*|\d+)\g{-1}/;
while (my $f = <STDIN>) {
  chomp $f;
  next if $f eq "" || -l $f || !-f $f;
  open(my $fh, "<:raw", $f) or die "open $f: $!\n";
  my $bang = <$fh> // "";
  next unless $bang =~ m{^#!\s*(?:/bin/(?:ba)?sh|/usr/bin/env\s+sh)(?:\s+(.*))?$};
  my $opts = $1 // "";
  $seen++;
  my ($code, @tags, $trap_line, $allow) = ("");
  while (my $l = <$fh>) {
    if (@tags) {
      (my $t = $l) =~ s/\r?\n\z//;
      $t =~ s/^\t+// if $tags[0][1];
      shift @tags if $t eq $tags[0][0];
      next;
    }
    next if $l =~ /^\s*#/;
    $trap_line //= $. if $l =~ /\btrap\s+(?!-\s).*\bEXIT\b/i || $l =~ $lib_trap;
    $code .= $l;
    $allow = 1 if $l =~ /\btrap\b.*exit-trap: allow \S/;
    while ($l =~ /(?<!<)<<(-?)\s*(["'\\]?)([A-Za-z_]\w*)/g) { push @tags, [$3, $1 ne ""]; }
  }
  if (@tags) { print "$f: heredoc ($tags[0][0]) の終わりが見つからない。検査が途中で状態を見失った可能性がある\n"; $bad++; next; }
  my $errexit = $opts =~ /(?:^|\s)-\w*e/ || $code =~ /^(?:set\s[^\n#]*[;&]\s*)?set\s(?!--\s)(?:[^\n;&#]*\s)?-(?:[a-zA-Z]*e[a-zA-Z]*\b|\w*o\s+errexit)/m;
  my $trap = $code =~ /\btrap\s+(?:--\s+)?(?:'[^']*'|"(?:[^"\\]|\\.)*"|[A-Za-z_]\w*|:)[ \t]+(?:$sig[ \t]+)*(["']?)(?:EXIT|0)\g{-1}(?:[ \t]+$sig)*[ \t]*(?:$|[;&|)}#<>]|\d+[<>])/im;
  my $lib = $code =~ $lib_trap ? $1 : "";
  next unless $errexit && ($trap || $lib);
  $target++;
  next if $allow;
  $code =~ s/[ \t]#.*$//mg;   # 行末コメントの中の目印を数えない
  next if $lib eq "tt_cleanup_on_exit" && $code =~ /(?:^|[;&{])[ \t]*tt_reached_end[ \t]*(?:$|[;&}])/m;
  next if $lib eq "wts_init" && $code =~ /\bWTS_FINISHED=0\b/ && $code =~ /\bWTS_FINISHED=1\b/;
  next if $code =~ /\bfinished=1\b/ && $code =~ /\$\{?finished\b|\(\([^)]*\bfinished\b(?!=[^=])/;
  print "$f:" . ($trap_line // 1) . "\n"; $bad++;
}
print STDERR "$seen $target\n";
exit($bad ? 3 : 0);
PERL
)"

count="$(mktemp)" || { printf '✗ mktemp に失敗した\n'; exit 1; }
trap 'rm -f "$count"' EXIT
out="$(perl -e "$prog" <<< "$files_raw" 2> "$count")"
rc=$?
if ! [[ $rc =~ ^(0|3)$ && "$(cat "$count")" =~ ^([0-9]+)\ ([0-9]+)$ ]]; then
  printf '✗ 走査に失敗した (rc=%d)。検査できないので緑にしない\n' "$rc"
  cat "$count"
  exit 1
fi
seen="${BASH_REMATCH[1]}" target="${BASH_REMATCH[2]}"
[ "$seen" -ge "$min" ] || { printf '✗ shebang が /bin/bash・/bin/sh のファイルが %d 件しかない (下限 %d。発見の壊れ)。緑にしない\n' "$seen" "$min"; exit 1; }
[ "$target" -gt 0 ] || [ -n "${CHECK_EXIT_TRAP_FILES:-}" ] || { printf '✗ set -e と EXIT trap を持つものが 0 件 (判定の壊れ)。緑にしない\n'; exit 1; }
if [ "$rc" -eq 3 ]; then
  printf '✗ bash 3.2 で途中で落ちると rc=0 で終わる (set -e と EXIT trap があり、finished の目印が無い):\n'
  printf '%s\n' "$out" | sed 's/^/    /'
  # shellcheck disable=SC2016
  printf '  直し方: scripts/check_exit_trap_finished.sh の冒頭の形にする。意図的な例外は trap の行に `exit-trap: allow <理由>` を書く\n'
  exit 1
fi
printf '✓ bash 3.2 の EXIT trap の目印: %d ファイルのうち対象 %d 件に漏れなし\n' "$seen" "$target"
