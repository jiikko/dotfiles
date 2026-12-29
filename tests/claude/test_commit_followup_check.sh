#!/usr/bin/env bash
# _claude/hooks/commit-followup-check.sh (Stop で、commit があれば skill refresh-on-session と、実装の commit なら skill codex-review (codex が許可されているマシンだけ)・skill domain-review-on-session・skill rule-harvest を促す) の unit テスト。
#
# なぜ: この hook は止める条件を誤ると、黙る (見直し・rule に落とす機会が消える) か、見直しや rule を足す commit のたびに止め直す (ループ) かになる。
# 数える commit (実装を変えた・見直しだけの md) と数えない commit (issue の置き場 (root と入れ子 1 段の issues/・issue/) と root の tmp/ の下の md・submodule の参照だけ・失敗した commit・commit でないコマンド)、
# 1 セッション 1 回の抑制、止めない条件、repo を特定できない sha の扱いを固定する。
# test-scope: reads _claude/hooks/lib/transcript_bash.py
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/commit-followup-check.sh"
fails=0
if ! command -v python3 >/dev/null 2>&1; then echo "SKIP: python3 が無い環境"; exit 77; fi
if ! command -v jq >/dev/null 2>&1; then echo "SKIP: jq が無い環境"; exit 77; fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/commit-followup.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
export XDG_CACHE_HOME="$WORK/cache"
unset CLAUDE_RULE_HARVEST CLAUDE_COMMIT_FOLLOWUP CLAUDE_REFRESH_ON_SESSION CLAUDE_DOMAIN_REVIEW
# codex-review の段は 1b で見る。ほかのケースは codex が許可されていないマシンの段の並びで見る
export CLAUDE_CODEX=on-request
# bin/codex-allowed は環境変数が無いと settings.local.json を読むので、手元のマシンの設定から切り離す
export CLAUDE_CONFIG_DIR="$WORK/claude"
repo="$WORK/repo"; other="$WORK/other"
mkdir -p "$repo/src" "$repo/issues" "$repo/docs" "$other"
git -C "$repo" init -q . && git -C "$repo" config user.email t@t && git -C "$repo" config user.name t
# 準備の commit は reflog の時刻を過去にする (-q の commit を時刻の窓で引く 4f で、窓の外の commit を拾わないことを見るため)
export GIT_COMMITTER_DATE="@1000000000 +0000"
echo base >"$repo/src/a.go"
git -C "$repo" add -A && git -C "$repo" commit -qm "init"

commit() { # $1=subject → 短い sha
  git -C "$repo" add -A && git -C "$repo" commit -qm "$1" && git -C "$repo" rev-parse --short=8 HEAD
}
echo impl >>"$repo/src/a.go"; impl=$(commit "feat: 実装を変える")
echo doc >"$repo/docs/x.md"; mdonly=$(commit "docs: md だけ")
echo i >"$repo/issues/101-feat-x.md"; issuesonly=$(commit "issue: issues だけ")
mkdir -p "$repo/issues/done" "$repo/issues/next"; git -C "$repo" mv issues/101-feat-x.md issues/done/101-feat-x.md
ln -s ../101-feat-y.md "$repo/issues/next/101-feat-y.md"; issuesdeep=$(commit "issue: done への移動と next の目印")
mkdir -p "$repo/macOS/issues/next" "$repo/issue" "$repo/app/issue"; echo n >"$repo/macOS/issues/next/0205-x.md"; echo s >"$repo/issue/7-x.md"
echo a >"$repo/app/issue/8-x.md"
nestedissue=$(commit "issue: 入れ子の issues/ と単数の issue/")
mkdir -p "$repo/a/b/issues"; echo d >"$repo/a/b/issues/x.md"; deepissue=$(commit "docs: 2 段より深い issues/ の md")
mkdir -p "$repo/tmp"; echo t >"$repo/tmp/report.md"; git -C "$repo" add -f tmp/report.md; tmponly=$(commit "chore: tmp の md だけ")
git -C "$repo" update-index --add --cacheinfo "160000,$(git -C "$repo" rev-parse HEAD),sub" && git -C "$repo" commit -qm "chore: submodule の参照だけ"
gitlink=$(git -C "$repo" rev-parse --short=8 HEAD)
git -C "$repo" update-index --force-remove sub && git -C "$repo" commit -qm "chore: 参照を外す"
echo x >"$repo/src/b.go"; ctl=$(commit "feat: x$(printf '\001')y の件名")
echo y >"$repo/docs/設計.md"; jadoc=$(commit "docs: 日本語名の md だけ")
mkdir -p "$repo/Sources/issues"; echo x >"$repo/Sources/issues/Foo.swift"; nested=$(commit "feat: issues という名前の dir の下のコード")
unset GIT_COMMITTER_DATE

# transcript を作る。引数は「コマンド<TAB>結果<TAB>is_error」の行。cwd は $tcwd
tcwd="$repo"
transcript() { # $1=ファイル名 stdin=行。TS0 / TS1 (ISO 8601) があれば、tool_use / tool_result の行の時刻にする
  local f="$WORK/$1.jsonl" i=0 cmd out err
  : >"$f"
  printf '{"type":"user","cwd":"%s","message":{"role":"user","content":"go"}}\n' "$tcwd" >>"$f"
  while IFS=$'\t' read -r cmd out err; do
    i=$((i+1))
    jq -cn --arg cwd "$tcwd" --arg cmd "$cmd" --arg id "t$i" --arg ts "${TS0:-}" \
      '{type:"assistant",cwd:$cwd,message:{role:"assistant",content:[{type:"tool_use",id:$id,name:"Bash",input:{command:$cmd}}]}} + (if $ts != "" then {timestamp:$ts} else {} end)' >>"$f"
    jq -cn --arg cwd "$tcwd" --arg out "$out" --arg id "t$i" --argjson err "${err:-false}" --arg ts "${TS1:-}" \
      '{type:"user",cwd:$cwd,message:{role:"user",content:[{type:"tool_result",tool_use_id:$id,content:$out,is_error:$err}]}} + (if $ts != "" then {timestamp:$ts} else {} end)' >>"$f"
  done
  printf '%s' "$f"
}
run() { # $1=session $2=transcript path $3=extra json
  printf '{"session_id":"%s","transcript_path":"%s","cwd":"%s"%s}' "$1" "$2" "$tcwd" "${3:-}" | "$HOOK" 2>/dev/null || echo "__ERROR__"
}
reason() { local out; out=$(run "$@"); [ -n "$out" ] || return 0; printf '%s' "$out" | jq -r 'if .decision=="block" then .reason else "__NOBLOCK__" end'; }
check() { local desc="$1" want="$2" got="$3"
  if [ -z "$want" ]; then [ -z "$got" ] && return 0; echo "NG: $desc — 無出力のはず:"; printf '%s\n' "$got"; fails=$((fails+1)); return; fi
  grep -Eq -- "$want" <<<"$got" && return 0
  echo "NG: $desc — /$want/ が無い:"; printf '%s\n' "${got:-(無出力)}"; fails=$((fails+1)); }
line() { printf '%s\t%s\t%s\n' "$1" "$2" "${3:-false}"; }
# block の文の段: 番号の付いた段は「1. skill x」、番号の無い 1 段は「(skill x)」で、出た順に並べる
steps() { grep -oE '^[0-9]+\. skill [a-z-]+|skill (codex-review|refresh-on-session|domain-review-on-session|rule-harvest) ?(を|で|の手順)' <<<"$1" \
  | sed -E 's/^([0-9]+)\. skill ([a-z-]+)/\1:\2/; s/^skill ([a-z-]+).*/-:\1/' | awk '!seen[$0]++' | tr '\n' ' '; }

# 1. 実装を変えた commit → 止め、repo・sha・subject と skill を挙げる
t1=$(line "git commit -m x -- src/a.go" "[master $impl] feat: 実装を変える
 1 file changed" | transcript t1)
got=$(reason s1 "$t1")
check "実装を変えた commit で止める" "repo ${impl}[0-9a-f]* feat: 実装を変える" "$got"
check "実装の commit: 見直し → 振り返り → rule-harvest の順に番号を振る" "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$got")"
check "振り返りの段はコードを書き換えないと言う" "domain-review-on-session.*この段ではコードを書き換えない" "$got"
got=$(CLAUDE_REFRESH_ON_SESSION=off reason s19 "$t1")
check "CLAUDE_REFRESH_ON_SESSION=off で見直しの段だけを外し、番号を振り直す" "^1:domain-review-on-session 2:rule-harvest $" "$(steps "$got")"
got=$(CLAUDE_DOMAIN_REVIEW=off reason s27 "$t1")
check "CLAUDE_DOMAIN_REVIEW=off で振り返りの段だけを外す" "^1:refresh-on-session 2:rule-harvest $" "$(steps "$got")"
got=$(CLAUDE_DOMAIN_REVIEW=off CLAUDE_REFRESH_ON_SESSION=off reason s28 "$t1")
check "段が rule-harvest だけなら番号を付けない" "^-:rule-harvest $" "$(steps "$got")"
check "段が 1 つでも commit を挙げる" "$impl" "$got"
for v in 0 false OFF; do
  check "CLAUDE_DOMAIN_REVIEW=$v でも振り返りの段を外す" "^1:refresh-on-session 2:rule-harvest $" "$(steps "$(CLAUDE_DOMAIN_REVIEW=$v reason "s29$v" "$t1")")"
done
check "振り返りの段は答えを待たずに次の段へ進むと言う" "domain-review-on-session.*答えを待たずに次の段へ進む" "$(reason s29all "$t1")"
# 1b. codex が許可されているマシン (CLAUDE_CODEX が未設定か on で、PATH に codex がある) では、実装の commit の最初の段で codex-review を起こす
fakebin="$WORK/fakebin"; mkdir -p "$fakebin"; printf '#!/bin/sh\nexit 0\n' >"$fakebin/codex"; chmod +x "$fakebin/codex"
withcodex() { PATH="$fakebin:$PATH" "$@"; }
got=$(unset CLAUDE_CODEX; withcodex reason s30 "$t1")
check "CLAUDE_CODEX が無ければ codex-review を最初の段に置く" "^1:codex-review 2:refresh-on-session 3:domain-review-on-session 4:rule-harvest $" "$(steps "$got")"
check "codex-review の段は、背景で起こして待たずに次へ進み、終わってから台帳の指摘を裏取りして報告すると言う" "codex-review.*背景で起こし、結果を待たずに次の段へ進む.*終わりの通知が来たら、台帳.*の指摘を裏取りして報告する" "$got"
check "codex-review の段は、commit を作った worktree が消えていれば本体の checkout を渡すと言う" "codex-review.*統合されて既に消えていれば、-C で本体の checkout を渡す" "$got"
check "codex-review の段は、起こせなければ答えを待たずに飛ばすと言う" "codex-review.*rc=4.*答えを待たずにこの段を飛ばし" "$got"
check "codex-review の段は、途中で枠が切れたら終わった分を報告すると言う" "codex-review.*rc=5.*終わった分の指摘を裏取りして報告し、続きを回すかは聞かない" "$got"
check "codex-review の段は、ラベルだけの変更なら簡易で回すと言う" "codex-review.*ラベル・文言だけなら.*簡易" "$got"
for v in on ' ON ' ''; do
  check "CLAUDE_CODEX='$v' なら codex-review を出す" "^1:codex-review " "$(steps "$(CLAUDE_CODEX="$v" withcodex reason "s30x$v" "$t1")")"
done
check "見直しと振り返りを外しても codex-review と rule-harvest を残す" "^1:codex-review 2:rule-harvest $" \
  "$(steps "$(unset CLAUDE_CODEX; CLAUDE_REFRESH_ON_SESSION=off CLAUDE_DOMAIN_REVIEW=off withcodex reason s30y "$t1")")"
for v in on-request off ON-REQUEST ' on-request ' 0 false; do
  check "CLAUDE_CODEX='$v' では codex-review の段を出さない" "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$(CLAUDE_CODEX="$v" withcodex reason "s31$v" "$t1")")"
done
got=$(CLAUDE_CODEX=on_request withcodex reason s31u "$t1")
check "知らない値 (書き間違い) は codex を使わない側に倒す" "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$got")"
check "知らない値は warn を残す" "CLAUDE_CODEX の値を知らない.*on_request" "$(cat "$XDG_CACHE_HOME/claude-hook-marks.log" 2>/dev/null || true)"
mkdir -p "$CLAUDE_CONFIG_DIR"; printf '{"env":{"CLAUDE_CODEX":"on-request"}}\n' >"$CLAUDE_CONFIG_DIR/settings.local.json"
check "環境変数が無くても、settings.local.json の env が on-request なら codex-review の段を出さない (設定より前に起動した session)" \
  "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$(unset CLAUDE_CODEX; withcodex reason s31s "$t1")")"
check "環境変数があれば settings.local.json より先に読む" "^1:codex-review " "$(steps "$(CLAUDE_CODEX=on withcodex reason s31t "$t1")")"
printf '{"env":' >"$CLAUDE_CONFIG_DIR/settings.local.json"
check "settings.local.json が壊れていれば codex-review の段を出さない" \
  "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$(unset CLAUDE_CODEX; withcodex reason s31b "$t1")")"
printf '{"env":[]}\n' >"$CLAUDE_CONFIG_DIR/settings.local.json"
check "settings.local.json の env が object でなければ codex-review の段を出さない" \
  "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" "$(steps "$(unset CLAUDE_CODEX; withcodex reason s31e "$t1")")"
rm -f "$CLAUDE_CONFIG_DIR/settings.local.json"
nocodex="$WORK/nocodex"; mkdir -p "$nocodex"; for t in python3 git jq dirname bash cat; do ln -sf "$(command -v "$t")" "$nocodex/$t"; done
check "PATH に codex が無ければ codex-review の段を出さない" "^1:refresh-on-session 2:domain-review-on-session 3:rule-harvest $" \
  "$(steps "$(unset CLAUDE_CODEX; PATH="$nocodex" reason s31n "$t1")")"
# 2. 同じ sha では 1 セッション 1 回 / 別のセッションでは止める
check "同じ sha は再び止めない" "" "$(reason s1 "$t1")"
marks_lines() { grep -c "^s1	" "$XDG_CACHE_HOME/claude-rule-harvest.marks" || true; }
before=$(marks_lines); reason s1 "$t1" >/dev/null
check "報告済みの sha の印を書き足さない" "^$before\$" "$(marks_lines)"
check "別のセッションでは止める (2 の対照)" "$impl" "$(reason s2 "$t1")"
# 3. stop_hook_active・CLAUDE_COMMIT_FOLLOWUP=off (前の名前の CLAUDE_RULE_HARVEST=off も) では黙る
check "stop_hook_active で黙る" "" "$(reason s3 "$t1" ',"stop_hook_active":true')"
# 続きの turn では印だけを書く (この skill の続きで作った commit を、次の turn にもう一度報告しない)
check "stop_hook_active で印を書いた sha は、次の turn でも止めない" "" "$(reason s3 "$t1")"
# 3b. next-step-check が差し戻した続きは、頼まれた作業の本体なので、ふつうの turn と同じに報告する
blocked_by() { # $1=終わりの ID $2...=その終わりを差し戻した hook → transcript の行
  local stop="$1" h; shift
  for h in "$@"; do jq -cn --arg s "$stop" --arg h "$h" '{type:"attachment",attachment:{type:"hook_blocking_error",hookName:"Stop",hookEvent:"Stop",toolUseID:$s,blockingError:{blockingError:"x",command:"~/dotfiles/_claude/hooks/\($h)"}}}'; done
}
continuation() { # $1=session $2=blocked_by の行 → 続きの終わりの文
  { cat "$t1"; printf '%s\n' "$2"; } >"$WORK/$1.jsonl"; reason "$1" "$WORK/$1.jsonl" ',"stop_hook_active":true'
}
check "next-step-check の続きの commit は報告する" "$impl" "$(continuation c1 "$(blocked_by a next-step-check.sh)")"
check "この hook と next-step-check が同じ終わりを差し戻した続きも報告する" "$impl" "$(continuation c2 "$(blocked_by a commit-followup-check.sh next-step-check.sh)")"
check "この hook だけの続きでは黙る" "" "$(continuation c3 "$(blocked_by a commit-followup-check.sh)")"
check "前の終わりの next-step-check は、今の続きに数えない" "" "$(continuation c4 "$(blocked_by a next-step-check.sh; blocked_by b commit-followup-check.sh)")"
named=$(sed -n 's/^NEXT_STEP_HOOK = "\(.*\)"$/\1/p' "$ROOT_DIR/_claude/hooks/lib/commit_followup_check.py")
check "名指す hook が settings.json の Stop に在る" "^~/dotfiles/_claude/hooks/$named$" "$(jq -r '.hooks.Stop[].hooks[].command' "$ROOT_DIR/_claude/settings.json" | grep -F "/$named" || true)"
check "CLAUDE_COMMIT_FOLLOWUP=off で黙る" "" "$(CLAUDE_COMMIT_FOLLOWUP=off reason s4 "$t1")"
check "前の名前の CLAUDE_RULE_HARVEST=off でも黙る" "" "$(CLAUDE_RULE_HARVEST=off reason s4b "$t1")"
check "3 の対照: 印の無いセッションは止める" "$impl" "$(reason s5 "$t1")"
# 前の名前の入口 (_claude/hooks/rule-harvest-check.sh) も同じ判定に届く。pull の前に起動した session の settings はこのパスを呼ぶ
check "前の名前の入口でも止める" "$impl" "$(HOOK="$ROOT_DIR/_claude/hooks/rule-harvest-check.sh" reason s5b "$t1")"

# 4. issues だけ・submodule の参照だけの commit では止めない
t4=$( { line "git commit -m i" "[master $issuesonly] issue: issues だけ"
        line "git commit -m s" "[master $gitlink] chore: submodule の参照だけ"; } | transcript t4)
check "issues・submodule の参照だけなら黙る" "" "$(reason s6 "$t4")"
t4i=$(line "git commit -m i" "[master $issuesdeep] issue: done への移動と next の目印" | transcript t4i)
check "issues/ の下の dir (done・next) の md だけなら黙る" "" "$(reason s22 "$t4i")"
t4n=$(line "git commit -m n" "[master $nestedissue] issue: 入れ子の issues/ と単数の issue/" | transcript t4n)
check "入れ子 1 段の issues/ と単数の issue/ の md だけなら黙る (issue_hook_resolve_dir と同じ置き場)" "" "$(reason s25 "$t4n")"
t4p=$(line "git commit -m p" "[master $deepissue] docs: 2 段より深い issues/ の md" | transcript t4p)
check "4n の対照: 2 段より深い issues/ の md は見直しに数える" "$deepissue" "$(reason s26 "$t4p")"
t4t=$(line "git commit -m t" "[master $tmponly] chore: tmp の md だけ" | transcript t4t)
check "tmp/ の下の md だけなら黙る" "" "$(reason s23 "$t4t")"
# 4a. md だけの commit は見直しだけを促す (rule-harvest は促さない)
t4a=$(line "git commit -m d" "[master $mdonly] docs: md だけ" | transcript t4a)
got=$(reason s20 "$t4a")
check "md だけの commit で見直しを促す" "refresh-on-session" "$got"
check "md だけの commit を見直しの対象に挙げる" "md だけの commit .*見直しだけ" "$got"
check "md だけの commit を挙げる" "$mdonly" "$got"
check "md だけの commit では見直しだけを促し、番号を付けない (振り返りと rule-harvest は実装の commit だけ)" "^-:refresh-on-session $" "$(steps "$got")"
check "CLAUDE_CODEX が無くても、md だけの commit では codex-review の段を出さない" "^-:refresh-on-session $" "$(steps "$(unset CLAUDE_CODEX; reason s32 "$t4a")")"
check "CLAUDE_REFRESH_ON_SESSION=off なら md だけの commit で黙る" "" "$(CLAUDE_REFRESH_ON_SESSION=off reason s21 "$t4a")"
# 見直しの続き (stop_hook_active) で作った md だけの commit は、次の普通の turn でも止めない (見直しが自分の commit で止め直さない)
check "md だけの commit: stop_hook_active で黙る" "" "$(reason s24 "$t4a" ',"stop_hook_active":true')"
check "md だけの commit: 続きで印を書いた sha は次の turn でも止めない" "" "$(reason s24 "$t4a")"
# 4 の対照: 同じ transcript に実装の commit が混ざれば、実装の commit を rule-harvest に、md だけの commit を見直しだけに分けて挙げる
t4b=$( { line "git commit -m d" "[master $mdonly] docs: md だけ"
         line "git commit -m x" "[master $impl] feat: 実装を変える"; } | transcript t4b)
got=$(reason s7 "$t4b")
check "混ざった実装の commit を rule-harvest に挙げる" "実装・仕組みを変えた commit:
- repo $impl" "$(sed -n '/実装・仕組みを変えた commit:/,+1p' <<<"$got")"
check "md だけの commit は見直しだけの側に挙げる" "^- repo $mdonly" "$(sed -n '/md だけの commit/,+1p' <<<"$got" | tail -1)"

# 4c. issues という名前の dir の下でも、md でないコードは数える (外すのは md で、dir の名前では外さない)
t4c=$(line "git commit -m n" "[master $nested] feat: issues という名前の dir の下のコード" | transcript t4c)
check "Sources/issues/ の下のコードは数える" "$nested" "$(reason s13 "$t4c")"

# 4d. 件名に制御文字がある実装の commit も数える / 日本語名の md だけの commit は数えない (core.quotepath が true の git でも)
t4d=$(line "git commit -m c" "[master $ctl] feat: 制御文字" | transcript t4d)
check "件名に \\x01 がある実装の commit も数える" "$ctl" "$(reason s14 "$t4d")"
t4e=$(line "git commit -m j" "[master $jadoc] docs: 日本語名の md だけ" | transcript t4e)
got=$(git -C "$repo" config core.quotepath true; reason s15 "$t4e")
check "日本語名の md だけの commit は見直しだけに数える" "^__ABSENT__ $jadoc$" "$(grep -q 'skill rule-harvest' <<<"$got" && echo __PRESENT__ || echo __ABSENT__) $(grep -o "$jadoc" <<<"$got" | head -1)"

# 4f. -q で打った commit (出力に [branch sha] の行が無い) も、打った時刻の窓の reflog から拾う。窓の外の commit は拾わない
ts0=$(date -u +%Y-%m-%dT%H:%M:%SZ); echo q >>"$repo/src/a.go"; quiet=$(commit "feat: -q で打った実装"); ts1=$(date -u +%Y-%m-%dT%H:%M:%SZ)
t4f=$(line "git commit -q -m q" "" | TS0=$ts0 TS1=$ts1 transcript t4f)
got=$(reason s16 "$t4f")
check "-q の commit を reflog から拾う" "${quiet}[0-9a-f]* feat: -q で打った実装" "$got"
check "窓の外の commit は拾わない" "" "$(grep -F -- "$impl" <<<"$got" || true)"
check "-q の commit も 1 回だけ" "" "$(reason s16 "$t4f")"
# 出力の短い sha と reflog の完全な sha が同じ commit を指しても、1 行だけ挙げる
t4g=$(line "git commit -m q" "[master $quiet] feat: -q で打った実装" | TS0=$ts0 TS1=$ts1 transcript t4g)
check "同じ commit は 1 行だけ" "^1$" "$(reason s17 "$t4g" | grep -c -- "$quiet" || true)"
t4h=$(line "git commit -q -m q" "" | transcript t4h)
check "4f の対照: 時刻の無い transcript では reflog を引かない" "" "$(reason s18 "$t4h")"

# 5. 失敗した commit・commit でないコマンドの出力は数えない
t5=$( { line "git commit -m x" "[master $impl] feat: 実装を変える" true
        line "git log -1 --format=x" "[master $impl] feat: 実装を変える"; } | transcript t5)
check "is_error の commit と commit でないコマンドは数えない" "" "$(reason s8 "$t5")"

# 6. cwd が別の dir でも、コマンドの git -C の先から repo を見つける
tcwd="$other"
t6=$(line "git -C $repo commit -m x" "[master $impl] feat: 実装を変える" | transcript t6)
check "git -C の先の repo で sha を引く" "repo $impl" "$(reason s9 "$t6")"
# 7. どの dir でも見つからない sha は、中身を見られないので止める (repo を特定できなかったと書く)
t7=$(line "git commit -m x" "[master deadbeef1] feat: どこかの repo" | transcript t7)
check "repo を特定できない sha でも止める" "deadbeef1 \(repo を特定できなかった" "$(reason s10 "$t7")"
tcwd="$repo"

# 8. transcript が無い → 黙る。assistant の行が無い transcript → 黙り、warn を残す
check "transcript が無ければ黙る" "" "$(reason s11 "$WORK/none.jsonl")"
printf '{"type":"user","message":{"role":"user","content":"x"}}\n' >"$WORK/empty.jsonl"
check "assistant の行が無ければ黙る" "" "$(reason s12 "$WORK/empty.jsonl")"
check "assistant の行が無いと warn を残す" "commit-followup-check: transcript に assistant の行が無い" "$(cat "$XDG_CACHE_HOME/claude-hook-marks.log" 2>/dev/null || true)"

# 8b. block の文が名指す skill は全部実在する (改名・削除しても、存在しない skill を促し続けない)
named=$(grep -oE 'skill [a-z][a-z-]+' "$ROOT_DIR/_claude/hooks/lib/commit_followup_check.py" | sed 's/^skill //' | sort -u)
check "block の文から skill の名前を拾える (0 件なら検査が空振り)" "^4$" "$(grep -c . <<<"$named")"
for n in $named; do check "block の文が名指す skill $n が実在する" "^ok$" "$([ -f "$ROOT_DIR/_claude/skills/$n/SKILL.md" ] && echo ok || echo missing)"; done

# 8c. 一覧が打ち切られても、並ばなかった commit の短い sha は全部出す (打ち切った commit にも印を書くので、二度と並ばない)
many=""; for i in $(seq 1 12); do echo "m$i" >>"$repo/src/m.go"; many="$many $(commit "feat: 多数 $i")"; done
tm=$(for h in $many; do line "git commit -m x" "[master $h] feat: 多数"; done | transcript tm)
got=$(reason s30 "$tm")
for h in $many; do check "12 件のうち $h が block の文に出る" "$h" "$got"; done
check "打ち切りの行に件数が出る" "ほか 2 件: " "$got"
# repo を特定できない短い sha (7 桁) が打ち切りの側に入っても止め、repo の付いた参照と並べて出す
tm2=$( (for h in $many; do line "git commit -m x" "[master $h] feat: 多数"; done; line "git commit -m x" "[master abc1234] feat: どこか"; line "git commit -m x" "[master fedcba9] feat: どこか") | transcript tm2)
got=$(reason s31 "$tm2")
check "打ち切りの側の repo を特定できない 7 桁の sha も出す" "ほか 4 件: .*repo:[0-9a-f]{9} .*abc1234 fedcba9" "$got"

# 9. 入力が JSON でない → 黙る (Stop を止めない)
check "JSON でない入力で黙る" "" "$(printf 'not json' | "$HOOK" 2>/dev/null || echo __ERROR__)"

if [ "$fails" -gt 0 ]; then echo "FAIL: $fails 件"; exit 1; fi
echo "OK: commit-followup-check"
