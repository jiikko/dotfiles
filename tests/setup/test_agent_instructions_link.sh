#!/bin/sh
set -eu
unset CDPATH CODEX_HOME

test_dir=$(cd "$(dirname "$0")" && pwd)
root_dir=$(cd "$test_dir/../.." && pwd)
tmp=$(mktemp -d)
finished=0
cleanup() {
  rc=$?
  rm -rf "$tmp"
  # /bin/sh (bash 3.2) は、展開のエラーで落ちても rc=0 でここへ来る
  if [ "$rc" -eq 0 ] && [ "$finished" -ne 1 ]; then echo "✗ 最後まで走らずに終わった" >&2; rc=1; fi
  exit "$rc"
}
trap cleanup EXIT

# 空白を含む一時 HOME で、実ユーザーの設定と共有 checkout に書かない。
export HOME="$tmp/test home"
mkdir -p "$HOME"
ln -s "$root_dir" "$HOME/dotfiles"
installer="$root_dir/scripts/install_agent_instructions.sh"
profile="$HOME/.codex"
target="$profile/AGENTS.md"
instructions="$HOME/dotfiles/_codex/AGENT.md"

check_absent() {
  if [ -e "$1" ] || [ -L "$1" ]; then
    printf 'Unexpected file or symlink: %s\n' "$1" >&2
    exit 1
  fi
}


backup_from_output() {
  sed -n 's/^INFO: 元の AGENTS.md を退避しました: //p' "$tmp/result"
}

check_no_backups() {
  set -- "$profile"/.AGENTS.md.backup.*
  test ! -d "$1"
}

check_link_text() {
  perl -e 'my $value = readlink($ARGV[0]); exit !(defined($value) && $value eq $ARGV[1]);' -- "$1" "$2"
}

# 案内の復旧スニペット自体を検査する。シェルの置換で readlink の改行を失わない。
rollback="$tmp/rollback.sh"
awk '
  /^## 元に戻す$/ { section = 1; next }
  section && /^```sh$/ { snippet = 1; next }
  snippet && /^```$/ { exit }
  snippet { print }
' "$root_dir/docs/agent-instructions.md" > "$rollback"
test -s "$rollback"

# 初回リンクが読めること、同じリンクの再実行で余計な退避を作らないこと。
"$installer"
check_link_text "$target" "$instructions"
cmp "$target" "$instructions"
printf '%s\n' 'preserve override' > "$profile/AGENTS.override.md"
CODEX_HOME="$profile" "$installer"
check_link_text "$target" "$instructions"
cmp "$target" "$instructions"
test "$(cat "$profile/AGENTS.override.md")" = 'preserve override'
check_no_backups
sh "$rollback"
check_absent "$target"

# 明示した別プロファイルも、既定の場所も変更しない。
mkdir -p "$tmp/alternate"
printf '%s\n' 'alternate rules' > "$tmp/alternate/AGENTS.md"
printf '%s\n' 'default rules' > "$target"
CODEX_HOME="$tmp/alternate" "$installer" 2>"$tmp/warning"
grep -q 'CODEX_HOME' "$tmp/warning"
test "$(cat "$target")" = 'default rules'
test "$(cat "$tmp/alternate/AGENTS.md")" = 'alternate rules'
check_no_backups
rm "$target"

# 通常ファイルの内容とモード、実 inode に書ける別名からの独立を確かめる。
printf 'existing rules\n\000second line\n' > "$target"
chmod 0640 "$target"
cp "$target" "$tmp/expected-original"
ln "$target" "$tmp/other-name"
"$installer" >"$tmp/result"
backup=$(backup_from_output)
check_link_text "$target" "$instructions"
test -f "$backup"
test ! -L "$backup"
cmp "$backup" "$tmp/expected-original"
test "$(find "$backup" -perm 0640 -print)" = "$backup"
test "$(find "$(dirname "$backup")" -perm 0700 -print)" = "$(dirname "$backup")"
printf '%s\n' 'changed via old file descriptor or alias' > "$tmp/other-name"
cmp "$backup" "$tmp/expected-original"
test "$(cat "$profile/AGENTS.override.md")" = 'preserve override'
"$installer" >"$tmp/result"
test -z "$(backup_from_output)"
rm "$target"

# 既存の別リンクはリンク自体を退避し、転送先を変更しない。
printf '%s\n' 'linked rules' > "$tmp/linked rules.md"
ln -s "$tmp/linked rules.md" "$target"
"$installer" >"$tmp/result"
other_backup=$(backup_from_output)
test "$other_backup" != "$backup"
check_link_text "$other_backup" "$tmp/linked rules.md"
test "$(cat "$tmp/linked rules.md")" = 'linked rules'
cmp "$backup" "$tmp/expected-original"
check_link_text "$target" "$instructions"
rm "$target"

# 改行を含む相対 dangling link は readlink の生の文字列を失わずに戻せる。
relative_link=$(printf '../missing rules.md\n\nx')
relative_link=${relative_link%x}
ln -s "$relative_link" "$target"
"$installer" >"$tmp/result"
relative_backup=$(backup_from_output)
test "$relative_backup" != "$other_backup"
check_link_text "$relative_backup" "$relative_link"
check_link_text "$target" "$instructions"
rm "$target"
mv "$relative_backup" "$target"
check_link_text "$target" "$relative_link"
rm "$target"

# 正本パス + 改行のリンクは、正本パスそのものとは違う。
newline_link="$instructions$(printf '\nx')"
newline_link=${newline_link%x}
ln -s "$newline_link" "$target"
sh "$rollback"
check_link_text "$target" "$newline_link"
"$installer" >"$tmp/result"
check_link_text "$(backup_from_output)" "$newline_link"
check_link_text "$target" "$instructions"
sh "$rollback"
check_absent "$target"

# 旧ルートのプレビュー版を指す壊れた絶対リンクも退避する。
old_preview="$HOME/dotfiles/agent.md"
ln -s "$old_preview" "$target"
"$installer" >"$tmp/result"
check_link_text "$(backup_from_output)" "$old_preview"
check_link_text "$target" "$instructions"
rm "$target"

# ディレクトリと特殊ファイルは退避も変更もしない。
mkdir "$target"
printf '%s\n' 'directory child' > "$target/canary"
"$installer" >"$tmp/result" 2>"$tmp/warning"
grep -q '通常ファイルでも' "$tmp/warning"
test -z "$(backup_from_output)"
test "$(cat "$target/canary")" = 'directory child'
rm "$target/canary"
rmdir "$target"
mkfifo "$target"
"$installer" >"$tmp/result" 2>"$tmp/warning"
grep -q '通常ファイルでも' "$tmp/warning"
test -p "$target"
test -z "$(backup_from_output)"
rm "$target"

# コピーできない場合は既存のファイルを変更しない。
mkdir "$tmp/failing-cp"
cat > "$tmp/failing-cp/cp" <<'COPY_FAILURE'
#!/bin/sh
exit 1
COPY_FAILURE
chmod +x "$tmp/failing-cp/cp"
printf '%s\n' 'do not lose old rules' > "$target"
if PATH="$tmp/failing-cp:$PATH" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success without a completed backup\n' >&2
  exit 1
fi
grep -q '退避できない' "$tmp/warning"
test ! -L "$target"
test "$(cat "$target")" = 'do not lose old rules'

# 最終 rename の失敗でも、既存のファイルと完全な退避が両方残る。
cat > "$tmp/FixtureRenameFails.pm" <<'RENAME_FAILURE'
package FixtureRenameFails;
use Errno qw(EACCES);
BEGIN { *CORE::GLOBAL::rename = sub { $! = EACCES; return 0; }; }
1;
RENAME_FAILURE
if PERL5LIB="$tmp" PERL5OPT=-MFixtureRenameFails "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success with a failed final rename\n' >&2
  exit 1
fi
grep -q '置き換えられない' "$tmp/warning"
failed_backup=$(sed -n 's/.*(退避先: \(.*\))$/\1/p' "$tmp/warning")
test ! -L "$target"
cmp "$target" "$failed_backup"
check_absent "$(dirname "$failed_backup")/.replacement"
rm "$target"

# シンボリックリンク化済みの親の先に書き込まない。
mv "$profile" "$tmp/previous"
mkdir "$tmp/redirected"
ln -s "$tmp/redirected" "$profile"
"$installer" 2>"$tmp/warning"
grep -q '実ディレクトリではない' "$tmp/warning"
check_link_text "$profile" "$tmp/redirected"
check_absent "$tmp/redirected/AGENTS.md"

# ソースのない HOME では壊れたリンクもディレクトリも作らない。
mkdir -p "$tmp/missing-home/dotfiles"
printf '%s\n' '旧パスを読み込まない' > "$tmp/missing-home/dotfiles/agent.md"
if HOME="$tmp/missing-home" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success without _codex/AGENT.md\n' >&2
  exit 1
fi
grep -qF 'ERROR: ~/dotfiles/_codex/AGENT.md' "$tmp/warning"
check_absent "$tmp/missing-home/.codex"

# リンクだけが残っている場合もリンクを消さず、ソース欠落を報告する。
missing_profile="$tmp/missing-home/.codex"
missing_source="$tmp/missing-home/dotfiles/_codex/AGENT.md"
mkdir "$missing_profile"
ln -s "$missing_source" "$missing_profile/AGENTS.md"
if HOME="$tmp/missing-home" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success with a missing managed source\n' >&2
  exit 1
fi
grep -qF 'ERROR: ~/dotfiles/_codex/AGENT.md' "$tmp/warning"
test "$(readlink "$missing_profile/AGENTS.md")" = "$missing_source"


# 空のソースでは既存の通常ファイルを切り替えない。
mkdir -p "$tmp/empty-home/dotfiles/_codex" "$tmp/empty-home/.codex"
: > "$tmp/empty-home/dotfiles/_codex/AGENT.md"
printf '%s\n' 'keep original' > "$tmp/empty-home/.codex/AGENTS.md"
if HOME="$tmp/empty-home" "$installer" 2>"$tmp/warning"; then
  printf 'Unexpected success with an empty managed source\n' >&2
  exit 1
fi
test "$(cat "$tmp/empty-home/.codex/AGENTS.md")" = 'keep original'

printf '%s\n' '[test-agent-instructions-link] fresh, idempotent, exact backup, rollback, conflicts and failures passed'
finished=1
