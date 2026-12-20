#!/usr/bin/env bash
# src/ の Go が git を起動するときに、subproc.GitArgs (か GitCommand。遅延 fetch を許す GitArgsLazyFetch / GitCommandLazyFetch も可) を通していることを pin する。
#
# なぜ: 開いた repo の `.git/config` の `core.fsmonitor=<cmd>` は status のたびにそのコマンドを走らせる。glogx・treefiler・pro-con が
# tarball・zip で配られた「repo」を開くだけで、キー操作なしに走った (git 2.55.0 で実測)。GitArgs が `-c core.fsmonitor=false` を付ける。
# 脅威モデル: うっかりの漏れ (新しく git を起動する所で GitArgs を通し忘れる) を止める。意図的な迂回は対象外。
# 判定は Go の構文木で行う (src/subproc/gitcallcheck。拾う形・検出しない形はそのパッケージの doc)。起動口 (exec.Command など) だけでなく、
# コマンド名を受け取る helper に "git" を渡す形も見る。後半の遅延 fetch の許可リストはこのスクリプトが見る。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT_DIR" || exit 1

bad=0
# GOWORK=off: 手元の go.work が subproc の module の解決を変えないように (CI と同じ解決にする)
if ! (cd src/subproc && GOWORK=off GOFLAGS=-mod=readonly go run ./cmd/gitcallcheck "$ROOT_DIR/src"); then
  bad=$((bad + 1))
fi

# 遅延 fetch を許す口 (subproc.GitArgsLazyFetch / GitCommandLazyFetch・pro-con の gitx.RunLazyFetch) は、開いた repo の
# core.sshCommand・remote.<名前>.uploadpack を走らせうる。使ってよいのはキーを押す操作か、自分の管理する repo に打つ操作だけなので、
# 使う場所を下の一覧に固定する (表示の経路をこれに替える誤用は字面では他と区別できない。2 周目のレビュー)。足すときは理由を書いて一覧へ。
# 照合はファイル単位 (: の後ろの関数名は人が読むための注記。一覧のファイルの中で別の関数が使い始めても検出しない)
lazy_allowed='src/glogx/external_commands.go:noPromptGitCmd (push / pull のキー操作)
src/pro-con/monitor/git.go:MergeTree (pro-con が見張る、自分で登録した repo)
src/pro-con/wtclean/git.go:mergeChangesTree (wtclean が片付ける、自分で登録した repo の閉じたカードの branch)
src/pro-con/gitx/gitx.go:run (RunLazyFetch の実体)'
lazy_re='(GitArgsLazyFetch|GitCommandLazyFetch|RunLazyFetch)\('
lazy_seen=0
while IFS= read -r hit; do
  f=${hit%%:*}
  code=${hit#*:*:}
  case "$code" in
    func\ *) continue ;; # 定義
  esac
  lazy_seen=$((lazy_seen + 1))
  if ! grep -q "^$f:" <<<"$lazy_allowed"; then
    printf '✗ 遅延 fetch を許す口を一覧に無い場所で使っている (理由を書いて lazy_allowed へ足すか、GitArgs を使う): %s\n' "$hit" >&2
    bad=$((bad + 1))
  fi
done < <(grep -rnE "$lazy_re" src --include='*.go' | grep -v '_test\.go:' | grep -v '^src/subproc/' || true)
if [ "$lazy_seen" -lt 3 ]; then
  printf '✗ 遅延 fetch を許す口の使用が %d 件しか見つからない (正規表現が壊れている)\n' "$lazy_seen" >&2
  exit 1
fi

if [ "$bad" -gt 0 ]; then
  exit 1
fi
printf '✓ 遅延 fetch を許す口 %d 件はすべて一覧の場所\n' "$lazy_seen"
