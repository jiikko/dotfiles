#!/usr/bin/env bash
# _claude/hooks/ci-pushed-tip-check.sh (Stop で、このセッションが push した先端の CI を引き、赤なら 1 run につき 1 回止める) の unit テスト。
#
# なぜ: この hook は判定を誤ると、赤を黙って通す (完了の報告が赤を書かない) か、他人の赤・走っている run で止める (知らせが読まれなくなる) かになる。
# gh を差し替えて、赤 / 走っている / 取り消し / 緑 / gh の失敗 / 時間の上限 の扱いと、拾う push・対象の repo の範囲を固定する。
# test-scope: reads _claude/hooks/lib/transcript_bash.py
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/ci-pushed-tip-check.sh"
fails=0
if ! command -v python3 >/dev/null 2>&1; then echo "SKIP: python3 が無い環境"; exit 77; fi
if ! command -v jq >/dev/null 2>&1; then echo "SKIP: jq が無い環境"; exit 77; fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/ci-pushed-tip.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
export XDG_CACHE_HOME="$WORK/cache"
unset CLAUDE_STOP_CI_CHECK CLAUDE_STOP_CI_BUDGET_SEC
export GIT_CONFIG_GLOBAL=/dev/null

# gh の代わり: run list の --commit <sha> に FAKE の下の commit-<sha>.json (無ければ only-commit-<branch>-<sha>.json) を、
# --branch <b> に branch-<b>.json と全部の commit-*.json を合わせたもの (本物の branch の一覧は、その branch の commit の run を含む) を返す。
# FAKE/fail があれば rc=1、FAKE/delay があればその秒数だけ待つ。呼ばれた引数を FAKE/calls に足す
FAKE="$WORK/fake"; mkdir -p "$FAKE"
# sleep-ok: stub: 偽の gh の本文の sleep は、hook の時間の上限を越える遅い gh を演じる
cat >"$WORK/gh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$FAKE/calls"
[ -f "$FAKE/delay" ] && sleep "$(cat "$FAKE/delay")"
[ -f "$FAKE/fail" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
commit="" branch=""
while [ "$#" -gt 0 ]; do
  case "$1" in --commit) commit="$2"; shift ;; --branch) branch="$2"; shift ;; esac
  shift
done
if [ -n "$commit" ]; then cat "$FAKE/commit-$commit.json" 2>/dev/null || cat "$FAKE/only-commit-$branch-$commit.json" 2>/dev/null || echo '[]'; exit 0; fi
shopt -s nullglob
files=("$FAKE/branch-$branch.json" "$FAKE"/commit-*.json)
existing=(); for f in "${files[@]}"; do [ -f "$f" ] && existing+=("$f"); done
if [ "${#existing[@]}" -eq 0 ]; then echo '[]'; else jq -s 'add' "${existing[@]}"; fi
EOF
chmod +x "$WORK/gh"
export FAKE CLAUDE_STOP_CI_GH="$WORK/gh"

mkrepo() { # $1=dir $2=remote の URL $3=有効化のファイル (.claude/ci-check-on-stop) を置くか (1/0)
  mkdir -p "$1" && git -C "$1" init -q . && git -C "$1" config user.email t@t && git -C "$1" config user.name t
  git -C "$1" remote add origin "$2"
  if [ "$3" = 1 ]; then mkdir -p "$1/.claude" && echo x >"$1/.claude/ci-check-on-stop"; fi
  echo base >"$1/a" && git -C "$1" add -A && git -C "$1" commit -qm "base $1"  # repo ごとに sha を変える (同じ秒・同じ木だと sha が重なる)
  said "$(git -C "$1" rev-parse HEAD)"
}
SAID=""  # 結果に載せる push の出力 (hook は push の出力の形で新しい側に sha の出た先端だけを自分の push と読む)
said() { SAID="$SAID"$'\n'"land: pushed $1 to origin/master"; }
repo="$WORK/repo"; mkrepo "$repo" git@github.com:x/y.git 1
tip=$(git -C "$repo" rev-parse HEAD)
echo later >>"$repo/a" && git -C "$repo" commit -qam later; later=$(git -C "$repo" rev-parse HEAD); said "$later"
git -C "$repo" checkout -q --detach "$tip"
side=$(git -C "$repo" commit-tree "$(git -C "$repo" write-tree)" -m side)  # 親の無い commit = tip を祖先に持たない

T=1700000000  # push の時刻 (秒、2023 年)。transcript の時刻の窓はこの前後
iso() { python3 -c 'import datetime,sys;print(datetime.datetime.fromtimestamp(int(sys.argv[1]),datetime.timezone.utc).isoformat())' "$1"; }
push_at() { # $1=repo $2=sha $3=時刻: refs/remotes/origin/master へ「update by push」の行を足す
  GIT_COMMITTER_DATE="@$3 +0000" git -C "$1" update-ref -m "update by push" refs/remotes/origin/master "$2"
}
push_at "$repo" "$tip" "$T"

transcript() { # $1=名前 $2=コマンド $3=cwd $4=打った時刻 $5=返った時刻 $6=結果の文 (省くと SAID)
  local f="$WORK/$1.jsonl" text="${6-$SAID}"
  jq -cn --arg cwd "$3" '{type:"user",cwd:$cwd,message:{role:"user",content:"go"}}' >"$f"
  jq -cn --arg cwd "$3" --arg cmd "$2" --arg ts "$(iso "$4")" \
    '{type:"assistant",cwd:$cwd,timestamp:$ts,message:{role:"assistant",content:[{type:"tool_use",id:"t1",name:"Bash",input:{command:$cmd}}]}}' >>"$f"
  jq -cn --arg cwd "$3" --arg ts "$(iso "$5")" --arg text "$text" \
    '{type:"user",cwd:$cwd,timestamp:$ts,message:{role:"user",content:[{type:"tool_result",tool_use_id:"t1",content:$text,is_error:false}]}}' >>"$f"
  printf '%s' "$f"
}
run() { # $1=session $2=transcript $3=cwd $4=追加の JSON
  printf '{"session_id":"%s","transcript_path":"%s","cwd":"%s"%s}' "$1" "$2" "$3" "${4:-}" | "$HOOK" 2>/dev/null || echo "__ERROR__"
}
field() { jq -r --arg k "$1" '.[$k] // empty' 2>/dev/null; }
check() { local desc="$1" want="$2" got="$3"
  if [ -z "$want" ]; then [ -z "$got" ] && return 0; echo "NG: $desc — 無出力のはず:"; printf '%s\n' "$got"; fails=$((fails+1)); return; fi
  case "$got" in *$want*) return 0 ;; esac
  echo "NG: $desc — [$want] が無い:"; printf '%s\n' "${got:-(無出力)}"; fails=$((fails+1)); }
runs() { # $1=ファイル $2... = 「workflow|status|conclusion|id|headSha|createdAt」 (createdAt が : を含むので | で区切る)
  local f="$FAKE/$1"; shift
  printf '%s\n' "$@" | jq -Rn '[inputs | split("|") | {workflowName:.[0],status:.[1],conclusion:.[2],databaseId:(.[3]|tonumber),headSha:.[4],createdAt:.[5]}]' >"$f"
}
reset_fake() { rm -f "$FAKE"/*.json "$FAKE/fail" "$FAKE/delay" "$FAKE/calls"; }
pushed=$(transcript pushed "git push origin HEAD:master" "$repo" $((T-5)) $((T+5)))

# 1. 赤 → block。workflow と run の ID を挙げ、同じ run では 2 回目を止めない
reset_fake; runs "commit-$tip.json" "Lint|completed|failure|11|$tip|2027-01-01T00:00:01Z" "Tests|completed|success|12|$tip|2027-01-01T00:00:01Z"
out=$(run s1 "$pushed" "$repo")
check "赤で block する" '"decision": "block"' "$(printf '%s' "$out" | jq '{decision}')"
check "赤の workflow と run の ID を挙げる" "- Lint: run 11" "$(printf '%s' "$out" | field reason)"
check "緑の workflow は挙げない" "" "$(printf '%s' "$out" | field reason | grep Tests || true)"
check "同じ run では 2 回目を止めない" "" "$(run s1 "$pushed" "$repo")"
check "別のセッションでは止める (1 の対照)" "run 11" "$(run s1b "$pushed" "$repo" | field reason)"

# 2. 走っている → 止めず systemMessage。印を付けないので、赤になった後の Stop で止める
reset_fake; runs "commit-$tip.json" "Tests|in_progress||21|$tip|2027-01-01T00:00:01Z"
out=$(run s2 "$pushed" "$repo")
check "走っているは block しない" "" "$(printf '%s' "$out" | field decision)"
check "走っているを systemMessage に出す" "走っている: Tests" "$(printf '%s' "$out" | field systemMessage)"
runs "commit-$tip.json" "Tests|completed|failure|21|$tip|2027-01-01T00:00:01Z"
check "走っていた run が赤になった次の Stop で止める" "- Tests: run 21" "$(run s2 "$pushed" "$repo" | field reason)"

# 3. 取り消し: 後の run (先端を祖先に持つ commit) が緑なら黙る / 赤なら判定できない (block しない) / 無ければ待っている
reset_fake; runs "commit-$tip.json" "Bench|completed|cancelled|31|$tip|2027-01-01T00:00:01Z"
runs "branch-master.json" "Bench|completed|success|32|$later|2027-01-01T00:01:00Z"
check "取り消しの後の run が緑なら黙る" "" "$(run s3 "$pushed" "$repo")"
runs "branch-master.json" "Bench|completed|failure|33|$later|2027-01-01T00:01:00Z"
out=$(run s3b "$pushed" "$repo")
check "後の commit の赤では block しない" "" "$(printf '%s' "$out" | field decision)"
check "後の commit の赤は判定できないと出す" "判定できない: Bench" "$(printf '%s' "$out" | field systemMessage)"
runs "branch-master.json" "Bench|completed|failure|34|$side|2027-01-01T00:01:00Z"
check "先端を祖先に持たない commit の run は見ない" "取り消し (後の run を待っている): Bench" "$(run s3c "$pushed" "$repo" | field systemMessage)"
runs "branch-master.json" "Bench|completed|success|35|$later|2026-01-01T00:00:00Z"
check "取り消しより前の run は見ない" "取り消し (後の run を待っている): Bench" "$(run s3d "$pushed" "$repo" | field systemMessage)"

# 4. 緑 → 何も出さない
reset_fake; runs "commit-$tip.json" "Lint|completed|success|41|$tip|2027-01-01T00:00:01Z"
check "緑は無出力" "" "$(run s4 "$pushed" "$repo")"

# 5. gh の失敗 → 黙り、warn を残す
reset_fake; touch "$FAKE/fail"
check "gh の失敗は無出力" "" "$(run s5 "$pushed" "$repo")"
check "gh の失敗を warn に残す" "gh run list が rc=1" "$(cat "$XDG_CACHE_HOME/claude-hook-marks.log" 2>/dev/null)"

# 6. 時間の上限: 遅い gh でも上限で抜け、Stop を止めない
reset_fake; echo 5 >"$FAKE/delay"; runs "commit-$tip.json" "Lint|completed|failure|61|$tip|2027-01-01T00:00:01Z"
s=$(date +%s); out=$(CLAUDE_STOP_CI_BUDGET_SEC=2 run s6 "$pushed" "$repo"); e=$(( $(date +%s) - s ))
check "上限を越えた gh の結果では止めない" "" "$out"
check "上限で抜ける (5 秒待つ gh を待たない)" "fast" "$([ "$e" -lt 5 ] && echo fast || echo "slow ${e}s")"
rm -f "$FAKE/delay"

# 7. 拾う push の範囲: push を打っていない・窓の外の push・有効化のファイルの無い repo・GitHub でない remote・off では gh を呼ばない
reset_fake; runs "commit-$tip.json" "Lint|completed|failure|71|$tip|2027-01-01T00:00:01Z"
check "push でないコマンドでは黙る" "" "$(run s7a "$(transcript nopush "git status" "$repo" $((T-5)) $((T+5)))" "$repo")"
check "窓の外の push では黙る" "" "$(run s7b "$(transcript outside "git push" "$repo" $((T+60)) $((T+70)))" "$repo")"
check "bin/land の push も拾う" "run 71" "$(run s7c "$(transcript land "bin/land" "$repo" $((T-5)) $((T+5)))" "$repo" | field reason)"
# 有効化のファイルの無い repo・GitHub でない remote の先端にも赤の run を用意する (判定を外したときに block が出る形にする)
plain="$WORK/plain"; mkrepo "$plain" git@github.com:x/z.git 0; push_at "$plain" "$(git -C "$plain" rev-parse HEAD)" "$T"
h=$(git -C "$plain" rev-parse HEAD); runs "commit-$h.json" "Lint|completed|failure|72|$h|2027-01-01T00:00:01Z"
check "有効化のファイルの無い repo では黙る" "" "$(run s7d "$(transcript plain "git push" "$plain" $((T-5)) $((T+5)))" "$plain")"
gl="$WORK/gl"; mkrepo "$gl" git@gitlab.com:x/z.git 1; push_at "$gl" "$(git -C "$gl" rev-parse HEAD)" "$T"
h=$(git -C "$gl" rev-parse HEAD); runs "commit-$h.json" "Lint|completed|failure|73|$h|2027-01-01T00:00:01Z"
check "GitHub でない remote では黙る" "" "$(run s7e "$(transcript gl "git push" "$gl" $((T-5)) $((T+5)))" "$gl")"
n=$(grep -c . "$FAKE/calls" 2>/dev/null || true)
check "7 で gh を呼んだのは bin/land の 1 回だけ (有効化のファイルの無い repo・GitHub でない remote・push でないコマンドでは呼ばない)" "calls=1." "calls=$n."
check "CLAUDE_STOP_CI_CHECK=off で黙る" "" "$(CLAUDE_STOP_CI_CHECK=off run s7f "$pushed" "$repo")"

# 8. run がまだ無い: push の直後なら systemMessage、時間がたっていれば黙る
reset_fake; now=$(date +%s); push_at "$repo" "$later" "$now"
recent=$(transcript recent "git push" "$repo" $((now-5)) $((now+5)))
check "push の直後で run が無ければ知らせる" "run がまだ無い" "$(run s8 "$recent" "$repo" | field systemMessage)"
check "時間がたった push で run が無ければ黙る" "" "$(run s8b "$pushed" "$repo")"

# 9. block の続き (stop_hook_active) でも新しい赤では止める (印があるので同じ赤で繰り返さない)
reset_fake; runs "commit-$tip.json" "Lint|completed|failure|91|$tip|2027-01-01T00:00:01Z"
check "stop_hook_active でも新しい赤で止める" "run 91" "$(run s9 "$pushed" "$repo" ',"stop_hook_active":true' | field reason)"
check "stop_hook_active で同じ赤では繰り返さない" "" "$(run s9 "$pushed" "$repo" ',"stop_hook_active":true')"

# 10. 窓に入る先端を全部見る: 前の先端の赤は、後の先端 (issues/ だけで run が無い) に隠れない。後の自分の先端で緑になった workflow では止めない
multi="$WORK/multi"; mkrepo "$multi" https://github.com/x/m.git 1
mA=$(git -C "$multi" rev-parse HEAD); echo b >>"$multi/a" && git -C "$multi" commit -qam b; mB=$(git -C "$multi" rev-parse HEAD); said "$mB"
push_at "$multi" "$mA" "$T"; push_at "$multi" "$mB" $((T+20))
two=$(transcript two "git push" "$multi" $((T-5)) $((T+25)))
reset_fake; runs "commit-$mA.json" "Lint|completed|failure|101|$mA|2027-01-01T00:00:01Z"
check "前の先端の赤で止める (後の先端に run が無くても)" "- Lint: run 101" "$(run s10 "$two" "$multi" | field reason)"
runs "commit-$mB.json" "Lint|completed|success|102|$mB|2027-01-01T00:01:00Z"
check "後の自分の先端で緑になった workflow の前の赤では止めない" "" "$(run s10b "$two" "$multi")"
runs "commit-$mA.json" "Bench|completed|cancelled|103|$mA|2027-01-01T00:00:01Z"
runs "branch-master.json" "Bench|in_progress||104|$mB|2027-01-01T00:01:00Z"
runs "commit-$mB.json" "Bench|in_progress||104|$mB|2027-01-01T00:01:00Z"
out=$(run s10c "$two" "$multi" | field systemMessage)
check "前の先端の取り消しは、後の自分の先端の run で取り消されたものとして黙る" "" "$(printf '%s' "$out" | grep '取り消し' || true)"
check "その先端の判定が走っているを出す" "走っている: Bench" "$out"
check "gh に -R で repo を渡す" "-R x/m" "$(cat "$FAKE/calls")"
# 前の先端の取り消しは見ない (後の他人の commit の run が赤でも「判定できない」を出さない。最後の先端の取り消しだけを見る)
echo c >>"$multi/a" && git -C "$multi" commit -qam c; mC=$(git -C "$multi" rev-parse HEAD)  # 他人の commit (sha を transcript に出さない)
reset_fake; runs "commit-$mA.json" "Bench|completed|cancelled|105|$mA|2027-01-01T00:00:01Z"
runs "branch-master.json" "Bench|completed|failure|106|$mC|2027-01-01T00:02:00Z"
check "前の先端の取り消しには判定できないを出さない" "" "$(run s10d "$two" "$multi")"

# 11. 背景で起こした push: 結果は起動の直後に返るので、窓は完了の通知まで (通知がまだなら今まで)
bg() { # $1=名前 $2=通知の時刻 (空なら通知なし) $3=通知の形 (user / attachment / moved = 前景から自動で背景へ回された形。省くと user)
  # 本物の起動の結果は push の出力を含まない。出力はハーネスが書くファイルにあり、結果はそのパスを指す
  local f="$WORK/$1.jsonl" form="${3:-user}" inbg=true out="$WORK/$1.output"
  local result="Command running in background with ID: b1. Output is being written to: $out. You will be notified when it completes."
  printf '%s\n' "$SAID" >"$out"
  if [ "$form" = moved ]; then inbg=false; result="Command did not complete within its 600s timeout and was moved to the background (ID: b1). Output is being written to: $out. You will be notified"; fi
  jq -cn --arg cwd "$multi" --arg ts "$(iso $((T-30)))" --argjson inbg "$inbg" \
    '{type:"assistant",cwd:$cwd,timestamp:$ts,message:{role:"assistant",content:[{type:"tool_use",id:"tb",name:"Bash",input:{command:"bin/land",run_in_background:$inbg}}]}}' >"$f"
  jq -cn --arg cwd "$multi" --arg ts "$(iso $((T-29)))" --arg r "$result" \
    '{type:"user",cwd:$cwd,timestamp:$ts,message:{role:"user",content:[{type:"tool_result",tool_use_id:"tb",content:$r,is_error:false}]}}' >>"$f"
  local note="<task-notification><task-id>b1</task-id><tool-use-id>tb</tool-use-id><status>completed</status></task-notification>"
  if [ -n "$2" ] && [ "$form" = attachment ]; then
    jq -cn --arg cwd "$multi" --arg ts "$(iso "$2")" --arg n "$note" '{type:"attachment",cwd:$cwd,timestamp:$ts,attachment:{type:"queued_command",prompt:$n}}' >>"$f"
  elif [ -n "$2" ]; then
    jq -cn --arg cwd "$multi" --arg ts "$(iso "$2")" --arg n "$note" '{type:"user",cwd:$cwd,timestamp:$ts,message:{role:"user",content:$n}}' >>"$f"
  fi
  # assistant の行が通知の文を引用しても通知に数えない (自分のコマンドが通知を grep する等)
  jq -cn --arg cwd "$multi" --arg ts "$(iso $((T-20)))" --arg n "$note" \
    '{type:"assistant",cwd:$cwd,timestamp:$ts,message:{role:"assistant",content:[{type:"text",text:$n}]}}' >>"$f"
  printf '%s' "$f"
}
reset_fake; runs "commit-$mA.json" "Lint|completed|failure|111|$mA|2027-01-01T00:00:01Z"
check "背景の push は完了の通知までを窓にする" "run 111" "$(run s11 "$(bg bgdone $((T+25)))" "$multi" | field reason)"
check "通知がまだの背景の push は今までを窓にする" "run 111" "$(run s11b "$(bg bgrun "")" "$multi" | field reason)"
check "通知が先端より前なら拾わない (11 の対照)" "" "$(run s11c "$(bg bgearly $((T-10)))" "$multi")"
check "attachment で来た通知の時刻で窓を閉じる" "" "$(run s11d "$(bg bgatt $((T-10)) attachment)" "$multi")"
check "attachment で来た通知までを窓にする (11d の対照)" "run 111" "$(run s11e "$(bg bgatt2 $((T+25)) attachment)" "$multi" | field reason)"
check "前景から自動で背景へ回されたコマンドは通知までを窓にする" "run 111" "$(run s11f "$(bg bgmoved $((T+25)) moved)" "$multi" | field reason)"
check "通知の無い背景のコマンドの窓は起動から上限まで" "" "$(cd "$multi" && T0=$((T-8000)) python3 -I -B -c '
import os, sys
sys.path.insert(0, sys.argv[1])
import transcript_bash as tb
c = tb.BashCall("bin/land", [], int(os.environ["T0"]), None, "", False, True)
print("" if tb.end_of(c, 2000000000) == int(os.environ["T0"]) + tb.BG_CAP_SEC else "cap が効かない")' "$ROOT_DIR/_claude/hooks/lib")"

# 12. push の書き方: 再試行のループ・if・bash 経由・引用符を含む -c の値も拾う。sha が transcript に出ない先端は他人の push として見ない
reset_fake; runs "commit-$mA.json" "Lint|completed|failure|121|$mA|2027-01-01T00:00:01Z"
n=0
for c in 'for i in 1 2 3; do git push origin HEAD:master > l 2>&1 && break; done' 'if ! git push; then echo x; fi' \
         'bash scripts/issue_claim.sh 12' "git -c credential.helper= -c credential.helper='!gh auth git-credential' push" \
         'GIT_SSH_COMMAND="ssh -i k" git push'; do
  n=$((n+1)); check "push の書き方 $n を拾う: $c" "run 121" "$(run "s12-$n" "$(transcript "form$n" "$c" "$multi" $((T-5)) $((T+25)))" "$multi" | field reason)"
done
check "push の出力に sha が出ない先端は見ない (窓に入った他人の push)" "" "$(run s12x "$(transcript nosha "git push" "$multi" $((T-5)) $((T+25)) "")" "$multi")"
check "前の先端だけ push の出力に出ていれば、それを見る" "run 121" "$(run s12y "$(transcript onlya "git push" "$multi" $((T-5)) $((T+25)) "land: pushed $mA to origin/master")" "$multi" | field reason)"
check "git push の出力の新しい側の sha を自分の push と読む" "run 121" "$(run s12z "$(transcript gp "git push" "$multi" $((T-5)) $((T+25)) "To github.com:x/m.git
   0123456..${mA:0:9}  HEAD -> master")" "$multi" | field reason)"
check "git push --porcelain の行の新しい側の sha を自分の push と読む" "run 121" "$(run s12p "$(transcript gpp "git push --porcelain" "$multi" $((T-5)) $((T+25)) "To github.com:x/m.git
 	${mA}:refs/heads/master	0123456..${mA:0:9}
Done")" "$multi" | field reason)"
check "取り込みの行・古い側に出た sha は自分の push と読まない (land の再試行が出す他人の sha)" "" "$(run s12q "$(transcript rb "bin/land" "$multi" $((T-5)) $((T+25)) "land: rebase で origin の commit を取り込んだ (0123456ab..${mA:0:9}):
   ${mA:0:9}..fedcba987  HEAD -> master")" "$multi")"
check "\\ で継いだ行の git push も拾う" "run 121" "$(run s12c "$(transcript cont "git -C /x/y \\
  push origin HEAD:master" "$multi" $((T-5)) $((T+25)) "land: pushed $mA to origin/master")" "$multi" | field reason)"
check "大きすぎて先頭だけ載った出力は、保存したファイルから読む" "run 121" "$(printf 'x\nland: pushed %s to origin/master\n' "$mA" >"$WORK/persisted.txt"; run s12l "$(transcript big "bin/land" "$multi" $((T-5)) $((T+25)) "<persisted-output>
Output too large (40.1KB). Full output saved to: $WORK/persisted.txt

Preview (first 2KB):
land: ...")" "$multi" | field reason)"
check "行の途中に引用された「moved to the background」の文では背景と読まない (grep の出力など)" "" "$(run s12m "$(transcript mid "git push" "$multi" $((T-60)) $((T-50)) "land: pushed $mA to origin/master
x.sh:12:  result=\"Command did not complete within its 600s timeout and was moved to the background (ID: b1). Output is being written to: /x\"")" "$multi")"
printf 'land: pushed %s to origin/master\n' "$mA" >"$WORK/mid.output"
check "途中まで出力してから背景へ回されたコマンドは、通知まで (まだなら今まで) を窓にする" "run 121" "$(run s12n "$(transcript midbg "bin/land" "$multi" $((T-60)) $((T-50)) "land: rebase は要らない
Command did not complete within its 600s timeout and was moved to the background (ID: b9). Output is being written to: $WORK/mid.output. You will be notified")" "$multi" | field reason)"
check "時間がかかって自動で背景へ回された形 (after running for) も背景と読む" "run 121" "$(run s12o "$(transcript midbg2 "bin/land" "$multi" $((T-60)) $((T-50)) "land: rebase は要らない
Command was moved to the background (ID: b8) after running for 180s. Output is being written to: $WORK/mid.output. You will be notified")" "$multi" | field reason)"

# 6b. 時間の上限を過ぎたら、残りの repo (git の呼び出し) を見ずに終える
reset_fake; echo 3 >"$FAKE/delay"; rm -f "$XDG_CACHE_HOME/claude-hook-marks.log"
f6b=$(transcript two6b "git -C $repo push && git -C $multi push" "$multi" $((T-5)) $((T+25)))
CLAUDE_STOP_CI_BUDGET_SEC=2 run s6b "$f6b" "$multi" >/dev/null
check "時間の上限を過ぎたら残りの repo を見ない" "残りの repo を見ずに終えた" "$(cat "$XDG_CACHE_HOME/claude-hook-marks.log" 2>/dev/null)"
rm -f "$FAKE/delay"

# 13. action_required・stale は判定できないと出し、止めない
reset_fake; runs "commit-$mA.json" "Deploy|completed|action_required|131|$mA|2027-01-01T00:00:01Z"
out=$(run s13 "$two" "$multi")
check "action_required では止めない" "" "$(printf '%s' "$out" | field decision)"
check "action_required は判定できないと出す" "判定できない: Deploy (action_required" "$(printf '%s' "$out" | field systemMessage)"

# 13b. 時間の上限が近いと、取り消しの後の run を見ずに「判定できない」と出す (「待っている」と出さない)
reset_fake; runs "commit-$mB.json" "Bench|completed|cancelled|135|$mB|2027-01-01T00:00:01Z"
runs "branch-master.json" "Bench|completed|success|136|$mC|2027-01-01T00:01:00Z"
out=$(CLAUDE_STOP_CI_BUDGET_SEC=4 run s13b "$two" "$multi" | field systemMessage)
check "時間の上限が近いときは判定できないと出す" "時間の上限で後の run を見ていない" "$out"

# 14. branch の一覧が上限 (100 本) で埋まり push より前まで届かないときは commit で引く
reset_fake
jq -n --arg sha "$mB" '[range(100) | {workflowName:"Other",status:"completed",conclusion:"success",databaseId:(1400+.),headSha:$sha,createdAt:"2027-01-02T00:00:00Z"}]' >"$FAKE/branch-master.json"
runs "only-commit-master-$mA.json" "Lint|completed|failure|141|$mA|2027-01-01T00:00:01Z"
check "一覧に無い先端を commit で引いて赤を見る" "run 141" "$(run s14 "$two" "$multi" | field reason)"
check "同じ sha の他の branch の run を混ぜない" "--branch master" "$(grep -F -- "--commit $mA" "$FAKE/calls" || true)"
jq -n --arg sha "$mB" --arg a "$mA" '[range(99) | {workflowName:"Other",status:"completed",conclusion:"success",databaseId:(1500+.),headSha:$sha,createdAt:"2027-01-02T00:00:00Z"}]
  + [{workflowName:"Bench",status:"completed",conclusion:"success",databaseId:1599,headSha:$a,createdAt:"2027-01-02T00:00:00Z"}]' >"$FAKE/branch-master.json"
check "一覧に先端の run が一部しか無いときも commit で引いて残りの赤を見る" "run 141" "$(run s14b "$two" "$multi" | field reason)"
jq -n --arg sha "$mB" '[range(99) | {workflowName:"Other",status:"completed",conclusion:"success",databaseId:(1600+.),headSha:$sha,createdAt:"2027-01-02T00:00:00Z"}]
  + [{workflowName:"Other",status:"completed",conclusion:"success",databaseId:1699,headSha:$sha,createdAt:""}]' >"$FAKE/branch-master.json"
check "時刻を読めない run が一覧にあれば、届いたと見ずに commit で引く" "run 141" "$(run s14c "$two" "$multi" | field reason)"
jq -n --arg sha "$mB" --arg old "$(iso $((T-30)))" '[range(99) | {workflowName:"Other",status:"completed",conclusion:"success",databaseId:(1700+.),headSha:$sha,createdAt:"2027-01-02T00:00:00Z"}]
  + [{workflowName:"Other",status:"completed",conclusion:"success",databaseId:1799,headSha:$sha,createdAt:$old}]' >"$FAKE/branch-master.json"
check "一覧の最も古い run が時計のずれの見込みの内側なら、届いたと見ずに commit で引く" "run 141" "$(run s14d "$two" "$multi" | field reason)"
rm -f "$FAKE/only-commit-master-$mA.json"

# 15. 前の赤を黙らせる「後の先端の緑」は同じ branch のものだけ
reset_fake; GIT_COMMITTER_DATE="@$((T+10)) +0000" git -C "$multi" update-ref -m "update by push" refs/remotes/origin/dev "$mA"
runs "commit-$mA.json" "Lint|completed|failure|151|$mA|2027-01-01T00:00:01Z"
runs "commit-$mB.json" "Lint|completed|success|152|$mB|2027-01-01T00:01:00Z"
out=$(run s15 "$two" "$multi" | field reason)
check "別の branch の後の緑では前の赤を黙らせない" "origin/dev" "$out"
git -C "$multi" update-ref -d refs/remotes/origin/dev

# 15b. dev の push では起動しなかった CI が、同じ commit を master に送ると赤になる
reset_fake
GIT_COMMITTER_DATE="@$((T+10)) +0000" git -C "$multi" update-ref -m "update by push" refs/remotes/origin/dev "$mB"
dev=$(transcript dev "git push origin HEAD:dev" "$multi" $((T+8)) $((T+12)) "land: pushed $mB to origin/dev")
both=$(transcript both "git push origin HEAD:dev && git push origin HEAD:master" "$multi" $((T+8)) $((T+25)) "land: pushed $mB to origin/dev
land: pushed $mB to origin/master")
check "dev には run が無い" "" "$(run s15b "$dev" "$multi")"
runs "branch-master.json" "Lint|completed|failure|153|$mB|2027-01-01T00:00:01Z"
out=$(run s15b "$both" "$multi" | field reason)
check "dev の終わりの印で次の Stop の master の赤を消さない" "run 153" "$out"
check "赤は master として報告する" "origin/master" "$out"
check "どちらの先端も終わった後は再照会しない" "" "$(run s15b "$both" "$multi")"
check "dev と master を 1 回ずつ照会する" "calls=2." "calls=$(grep -c . "$FAKE/calls")."
git -C "$multi" update-ref -d refs/remotes/origin/dev

# 15c. 旧版の印には push 先が無いので、終わりを見たのが master かは分からない
printf 's15c\tdone\t["%s", []]\n' "$mB" >>"$XDG_CACHE_HOME/claude-ci-pushed-tip.marks"
check "sha だけの印は使わずに引き直す" "run 153" "$(run s15c "$both" "$multi" | field reason)"

# 16. ssh の Host の別名 (github.com-<別名>) の remote も GitHub として見る
alias_r="$WORK/alias"; mkrepo "$alias_r" git@github.com-work:x/al.git 1; push_at "$alias_r" "$(git -C "$alias_r" rev-parse HEAD)" "$T"
reset_fake; h=$(git -C "$alias_r" rev-parse HEAD); runs "commit-$h.json" "Lint|completed|failure|161|$h|2027-01-01T00:00:01Z"
out=$(run s16 "$(transcript al "git push" "$alias_r" $((T-5)) $((T+5)))" "$alias_r" | field reason)
check "github.com-<別名> の remote でも見る" "run 161" "$out"
check "github.com-<別名> の remote から -R の repo を取る" "-R x/al" "$(cat "$FAKE/calls")"

# 17. 印を書けないときは、同じ赤で止め続けないよう止めずに systemMessage に出す
reset_fake; runs "commit-$mA.json" "Lint|completed|failure|171|$mA|2027-01-01T00:00:01Z"
: >"$WORK/notadir"
out=$(XDG_CACHE_HOME="$WORK/notadir" run s17 "$two" "$multi")
check "印を書けないときは止めない" "" "$(printf '%s' "$out" | field decision)"
check "印を書けないときは赤を systemMessage に出す" "印を書けないので止めない" "$(printf '%s' "$out" | field systemMessage)"
# 17b. 追記はできて詰め直しだけが失敗する (上限を越えた印のファイル (claude-ci-pushed-tip.marks) の .tmp が dir) ときは、印が残るので止める
c17="$WORK/cache17"; mkdir -p "$c17/claude-ci-pushed-tip.marks.tmp"
head -c 70000 /dev/zero | tr '\0' 'x' >"$c17/claude-ci-pushed-tip.marks"
check "詰め直しだけの失敗では止める" "run 171" "$(XDG_CACHE_HOME="$c17" run s17b "$two" "$multi" | field reason)"
check "詰め直しだけの失敗の後も、同じ赤では繰り返さない" "" "$(XDG_CACHE_HOME="$c17" run s17b "$two" "$multi")"

# 18. 終わりを見た先端の緑は、前の先端の後から出た赤を黙らせる (gh を引かないことは 18b)
reset_fake; runs "commit-$mA.json" "Lint|in_progress||181|$mA|2027-01-01T00:00:01Z"
runs "commit-$mB.json" "Lint|completed|success|182|$mB|2027-01-01T00:01:00Z"
run s18 "$two" "$multi" >/dev/null
runs "commit-$mA.json" "Lint|completed|failure|181|$mA|2027-01-01T00:00:01Z"
check "終わった後の先端の緑で、前の先端の後から出た赤を黙らせる" "" "$(run s18 "$two" "$multi" | field decision)"

# 18b. 前の先端の取り消しは終わりと見る (最後の先端の取り消しは後の run を待つので見直す)
reset_fake; runs "commit-$mA.json" "Bench|completed|cancelled|183|$mA|2027-01-01T00:00:01Z"
runs "commit-$mB.json" "Bench|completed|success|184|$mB|2027-01-01T00:01:00Z"
run s18b "$two" "$multi" >/dev/null; n1=$(grep -c . "$FAKE/calls")
run s18b "$two" "$multi" >/dev/null
check "前の先端の取り消しと最後の先端の緑は、次の Stop で gh を引かない" "calls=$n1." "calls=$(grep -c . "$FAKE/calls")."
reset_fake; runs "commit-$mB.json" "Bench|completed|cancelled|185|$mB|2027-01-01T00:01:00Z"
run s18c "$two" "$multi" >/dev/null; n1=$(grep -c . "$FAKE/calls")
run s18c "$two" "$multi" >/dev/null
check "最後の先端の取り消しは、次の Stop でも見直す" "more" "$([ "$(grep -c . "$FAKE/calls")" -gt "$n1" ] && echo more || echo same)"

# 19. push の直後は、run がまだ無い・一部の workflow の run しか無い先端を終わりと見ない (後から作られた run の赤を次の Stop で見る)
# ref が既に later を指していると update-ref は reflog を書かないので、窓の外の時刻で一度 tip へ動かしてから戻す
now=$(date +%s); push_at "$repo" "$tip" $((now-100)); push_at "$repo" "$later" "$now"; recent=$(transcript recent19 "git push" "$repo" $((now-5)) $((now+5)))
reset_fake
run s19a "$recent" "$repo" >/dev/null
runs "commit-$later.json" "Lint|completed|failure|191|$later|2027-01-01T00:00:01Z"
check "run がまだ無かった先端の、後から作られた赤で止める" "run 191" "$(run s19a "$recent" "$repo" | field reason)"
reset_fake; runs "commit-$later.json" "Lint|completed|success|192|$later|2027-01-01T00:00:01Z"
run s19b "$recent" "$repo" >/dev/null
runs "commit-$later.json" "Lint|completed|success|192|$later|2027-01-01T00:00:01Z" "Tests|completed|failure|193|$later|2027-01-01T00:00:02Z"
check "一部の workflow の run しか無かった先端の、後から作られた赤で止める" "run 193" "$(run s19b "$recent" "$repo" | field reason)"

# 20. push でないコマンドの結果が指す出力のファイルに出た sha は、自分の push と読まない (他人の land のログを tail した等)
reset_fake; runs "commit-$mA.json" "Lint|completed|failure|201|$mA|2027-01-01T00:00:01Z"
printf 'land: pushed %s to origin/master\n' "$mA" >"$WORK/other.output"
f20=$(transcript t20 "git push" "$multi" $((T-5)) $((T+25)) "Everything up-to-date")
jq -cn --arg cwd "$multi" --arg ts "$(iso $((T+1)))" \
  '{type:"assistant",cwd:$cwd,timestamp:$ts,message:{role:"assistant",content:[{type:"tool_use",id:"t2",name:"Bash",input:{command:"tail -n 5 other.log"}}]}}' >>"$f20"
jq -cn --arg cwd "$multi" --arg ts "$(iso $((T+2)))" --arg r "<persisted-output>
Output too large (40.1KB). Full output saved to: $WORK/other.output" \
  '{type:"user",cwd:$cwd,timestamp:$ts,message:{role:"user",content:[{type:"tool_result",tool_use_id:"t2",content:$r,is_error:false}]}}' >>"$f20"
check "push でないコマンドの出力のファイルの sha では止めない" "" "$(run s20 "$f20" "$multi")"

if [ "$fails" -ne 0 ]; then echo "FAIL: ci-pushed-tip-check ($fails 件)"; exit 1; fi
echo "OK: ci-pushed-tip-check"
