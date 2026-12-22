#!/usr/bin/env bash
# test-scope: local 走査するのは一時の repo (git -C <一時 dir>)
# scripts/issue_number_drafts.sh の検査。
#
# 使い捨ての repo に origin/master 相当の ref を作り、
#   ① 番号は working tree と ref の両方の最大 + 1 から振られる (ref にだけある番号を跨ぐ)
#   ② 改名・見出し・他のファイルからの参照が新しい名前になる
#   ③ 止める形では何も動かさない
# を確かめる。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT_DIR/scripts/issue_number_drafts.sh"
[ -x "$SCRIPT" ] || { printf '✗ scripts/issue_number_drafts.sh が無い / 実行できない\n' >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail() { printf '✗ %s\n' "$1" >&2; exit 1; }

g() { git -C "$1" -c user.email=t@t -c user.name=t "${@:2}"; }

# fixture: working tree の最大は 520、ref (= 他の session が先に push した master) の最大は 530。
# 仮の名前の issue 2 本と、それを参照する既存の issue と docs
make_fixture() {
  local d="$1"
  mkdir -p "$d/issues/epic/415" "$d/issues/done" "$d/docs"
  : > "$d/issues/done/520-bug-old.md"
  g "$d" init -q
  g "$d" add -A
  g "$d" commit -qm base
  : > "$d/issues/epic/415/530-bug-other.md"
  g "$d" add -A
  g "$d" commit -qm other
  g "$d" update-ref refs/remotes/origin/master HEAD
  g "$d" reset -q --hard HEAD~1
  mkdir -p "$d/issues/epic/415"  # reset で空になったディレクトリは消える
  cat > "$d/issues/epic/415/new-bug-first.md" <<'EOF'
# new (bug): 1 本目

- [2 本目](../../new-feat-second.md)
EOF
  cat > "$d/issues/new-feat-second.md" <<'EOF'
# new (feat): 2 本目

- [1 本目](epic/415/new-bug-first.md)
EOF
  cat > "$d/docs/x.md" <<'EOF'
- `issues/epic/415/new-bug-first.md` を参照
EOF
  g "$d" add -A
  g "$d" commit -qm drafts
}

# ① ② 正常系
d="$work/ok"
make_fixture "$d"
out="$(cd "$d" && "$SCRIPT")" || fail "正常系で失敗した: $out"
[ -f "$d/issues/epic/415/0531-bug-first.md" ] || fail "パスの辞書順で最初の仮の名前が 0531 になっていない (ref の 530 を跨いでいない?): $(find "$d/issues" -name '*.md')"
[ -f "$d/issues/0532-feat-second.md" ] || fail "2 本目が 0532 になっていない"
[ -f "$d/issues/done/520-bug-old.md" ] || fail "既存の 3 桁のファイル名が変わった"
[ -z "$(find "$d/issues" -name 'new-*')" ] || fail "仮の名前が残っている"
grep -qxF '# 0531 (bug): 1 本目' <<< "$(head -1 "$d/issues/epic/415/0531-bug-first.md")" || fail "見出しの番号が書き換わっていない"
grep -qF '](../../0532-feat-second.md)' "$d/issues/epic/415/0531-bug-first.md" || fail "改名した issue の中の参照が張り替わっていない"
grep -qF '](epic/415/0531-bug-first.md)' "$d/issues/0532-feat-second.md" || fail "他の issue からの参照が張り替わっていない"
grep -qF 'issues/epic/415/0531-bug-first.md' "$d/docs/x.md" || fail "issues/ の外からの参照が張り替わっていない"
[ -z "$(git -C "$d" grep -lF 'new-' || true)" ] || fail "旧名の参照が残っている"
grep -q '^R' <<< "$(git -C "$d" diff --cached --name-status)" || fail "git mv で改名していない (index に rename が無い)"

# 仮の名前が無ければ何もしない
out="$(cd "$d" && "$SCRIPT")" || fail "仮の名前が無いときに失敗した"
[ -z "$out" ] || fail "仮の名前が無いのに何か出した: $out"

# ③ 止める形: 何も動かさない
refuse() {  # $1=名前 $2=fixture を崩すコマンド
  local d="$work/$1"
  make_fixture "$d"
  (cd "$d" && eval "$2")
  local before; before="$(cd "$d" && find issues | LC_ALL=C sort)"
  if (cd "$d" && "$SCRIPT" >/dev/null 2>&1); then fail "$1 で止まらなかった"; fi
  [ "$before" = "$(cd "$d" && find issues | LC_ALL=C sort)" ] || fail "$1 で止まったのにファイルを動かした"
}
refuse no-ref 'git update-ref -d refs/remotes/origin/master'
refuse dup 'mkdir -p issues/done && cp issues/new-feat-second.md issues/done/new-feat-second.md'
refuse bad-name 'mv issues/new-feat-second.md issues/new-Feat_second.md'
refuse claim 'mkdir -p issues/next && ln -s ../new-feat-second.md issues/next/new-feat-second.md'

# ④ 999 と 1000 を跨ぐ: 番号を数値で比べる (3 桁で切り出すと最大が 999 のままで 1000 を取り直す)
d="$work/four"
mkdir -p "$d/issues/done"
: > "$d/issues/done/999-a.md"
: > "$d/issues/1000-b.md"
printf '# new (bug): x\n' > "$d/issues/new-bug-x.md"
g "$d" init -q; g "$d" add -A; g "$d" commit -qm base
g "$d" update-ref refs/remotes/origin/master HEAD
out="$(cd "$d" && "$SCRIPT")" || fail "999 と 1000 があるときに失敗した: $out"
[ -f "$d/issues/1001-bug-x.md" ] || fail "999 と 1000 があるとき仮の名前が 1001 にならない: $(find "$d/issues" -name '*.md')"

# ⑤ 番号なしから複数の仮ファイルを採番し、最低幅を維持する。
d="$work/first"
mkdir -p "$d/issues"
printf '# new (bug): a\n' > "$d/issues/new-bug-a.md"
printf '# new (bug): b\n' > "$d/issues/new-bug-b.md"
g "$d" init -q; g "$d" add -A; g "$d" commit -qm drafts
g "$d" update-ref refs/remotes/origin/master HEAD
out="$(cd "$d" && "$SCRIPT")" || fail "番号なしの repo で失敗した: $out"
grep -qxF '# 0001 (bug): a' "$d/issues/0001-bug-a.md" || fail "最初の仮の名前や見出しが 0001 になっていない"
grep -qxF '# 0002 (bug): b' "$d/issues/0002-bug-b.md" || fail "2 つ目の仮の名前や見出しが 0002 になっていない"

printf '✓ issue_number_drafts.sh\n'
