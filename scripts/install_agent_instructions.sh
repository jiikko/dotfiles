#!/bin/sh
# setup.sh から標準の Codex プロファイルに共通指示へのリンクを設定する。
set -u

instructions="$HOME/dotfiles/_codex/AGENT.md"
profile="$HOME/.codex"

if [ -n "${CODEX_HOME:-}" ] && [ "$CODEX_HOME" != "$profile" ]; then
  printf '%s\n' 'WARN: CODEX_HOME が既定と異なるため ~/.codex/AGENTS.md は変更しない' >&2
  exit 0
fi
if [ -L "$profile" ] || { [ -e "$profile" ] && [ ! -d "$profile" ]; }; then
  printf '%s\n' 'WARN: ~/.codex が実ディレクトリではないため共通指示を設定しない' >&2
  exit 0
fi
if [ ! -f "$instructions" ] || [ ! -r "$instructions" ] || [ ! -s "$instructions" ]; then
  printf '%s\n' 'ERROR: ~/dotfiles/_codex/AGENT.md を読めないか空のためリンクを変更しない' >&2
  exit 1
fi

mkdir -p "$profile" || exit 1
# 同名のディレクトリへ入る ln/mv の挙動を避け、指定した名前にだけ操作する。
perl - "$instructions" "$profile" <<'PERL'
use strict;
use warnings;
use Errno qw(ENOENT);
use Fcntl qw(S_ISDIR S_ISLNK S_ISREG);
use File::Compare qw(compare);
use File::Temp qw(tempdir);

my ($instructions, $profile) = @ARGV;
my $target = 'AGENTS.md';

sub entry {
    my ($path) = @_;
    my @st = lstat($path);
    return \@st if @st;
    return undef if $! == ENOENT;
    die "lstat $path: $!\n";
}

sub same_entry {
    my ($first, $second, @fields) = @_;
    return 0 unless $first && $second;
    for my $field (@fields) {
        return 0 if $first->[$field] != $second->[$field];
    }
    return 1;
}

my $directory = entry($profile);
die "ERROR: ~/.codex が実ディレクトリではないため変更しない\n"
    unless $directory && S_ISDIR($directory->[2]);
chdir($profile) or die "chdir $profile: $!\n";
sub profile_unchanged {
    return same_entry($directory, entry('.'), 0, 1, 2)
        && same_entry($directory, entry($profile), 0, 1, 2);
}
die "ERROR: ~/.codex が変化したため変更しない\n" unless profile_unchanged();

my $original = entry($target);
if (!$original) {
    # 新規の場合も、後からできたエントリーを上書きしない。
    symlink($instructions, $target) or die "symlink $target: $!\n";
    exit 0;
}

my $text;
if (S_ISLNK($original->[2])) {
    $text = readlink($target);
    die "readlink $target: $!\n" unless defined $text;
    exit 0 if $text eq $instructions;
} elsif (!S_ISREG($original->[2])) {
    warn "WARN: 既存の ~/.codex/AGENTS.md が通常ファイルでもシンボリックリンクでもないため変更しない\n";
    exit 0;
}

my $dir = tempdir('.AGENTS.md.backup.XXXXXXXX', DIR => '.');
$dir =~ s{^\./}{};
my $backup = "$dir/$target";
my $backup_path = "$profile/$backup";
my $staged = "$dir/.replacement";
# 相対リンクや壊れたリンクの転送先は読まず、リンクの文字列だけを保つ。
if (defined $text) {
    symlink($text, $backup) or die "symlink $backup_path: $!\n";
} else {
    # ハードリンクでは、古い inode を開いていたエディタの後続保存まで退避に反映される。
    # 独立したコピーを作り、元データとモードを照合してから切り替える。
    my $copied = system('cp', '-pP', $target, $backup);
    my $backup_entry = entry($backup);
    if ($copied != 0 || !$backup_entry || !S_ISREG($backup_entry->[2])
        || $backup_entry->[2] != $original->[2]
        || !same_entry($original, entry($target), 0, 1, 2, 4, 5, 7, 9, 10)
        || compare($target, $backup) != 0) {
        unlink($backup) if $backup_entry;
        rmdir($dir);
        die "ERROR: 既存の ~/.codex/AGENTS.md を退避できないため変更しない\n";
    }
}

symlink($instructions, $staged) or die "symlink $staged: $! (退避先: $backup_path)\n";
# setup と別のプロセスが元ファイルやプロファイルを差し替えた場合は中止する。
my $current = entry($target);
my $current_text = defined($text) ? readlink($target) : undef;
unless (profile_unchanged()
    && same_entry($original, $current, 0, 1, 2, 4, 5, 7, 9, 10)
    && (!defined($text) || (defined($current_text) && $current_text eq $text))
    && -f $instructions && -r _ && -s _) {
    unlink($staged);
    die "ERROR: 指示ファイルかプロファイルが変化したため変更しない (退避先: $backup_path)\n";
}
# 元のエントリーを空けずに置き換える。失敗しても前の名前と退避が残る。
unless (rename($staged, $target)) {
    my $error = "$!";
    unlink($staged);
    die "ERROR: ~/.codex/AGENTS.md を置き換えられない: $error (退避先: $backup_path)\n";
}
print "INFO: 元の AGENTS.md を退避しました: $backup_path\n";
PERL
