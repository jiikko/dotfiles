# shellcheck shell=bash
# 検査のコマンド (lint・テスト・ビルド) を Bash の字面で見分ける正規表現の部品。PreToolUse(Bash) の hook が共有する:
#   - deny-piped-push-then-destroy.sh: 検査の出力をパイプに通したまま && で commit / push へ繋ぐ形を止める
#   - warn-truncated-verification-output.sh: 検査の出力を保存せずに head / tail / grep で削る形を知らせる
# 語を足すときはここだけを直す (hook ごとに写すと、片方だけに足した語で判定が割れる)。
#
# 🚨 serial-run の Go の hook (src/serialrun/hook.go の isHeavy) も重いコマンドの語を持つが、目的が違う (包んで列に並べるか) ので揃えていない。
#   shell から Go の一覧は読めない。
#
# 字面で見る粗い判定なので、検査の語で始まるが検査でないコマンド (`go version` / `make -n`) にも当たる。扱いは使う側の hook が決める。

# shellcheck disable=SC2034 # 下の変数は source した hook が読む
# 検査のコマンドの先頭の語
CHECK_CMD_WORDS='(make|go|golangci-lint|shellcheck|swift|xcodebuild|npm|pnpm|yarn|npx|pytest|cargo|bats|ruff|mypy|eslint|tsc|mutate-verify|mutate-verify-list)'

# shellcheck disable=SC2034
# 検査の前に置かれる前置き (runtimeout <秒> / env … / time / nice / VAR=値 / serial-run [-l <名>] [--])。0 個以上
CHECK_CMD_PREFIX='(([^[:space:]|;&]*/)?runtimeout[[:blank:]]+[0-9.]+[[:blank:]]+|([^[:space:]|;&]*/)?serial-run([[:blank:]]+-l[[:blank:]]+[^[:space:]|;&]+)?([[:blank:]]+--)?[[:blank:]]+|env([[:blank:]]+-u[[:blank:]]+[^[:space:]]+|[[:blank:]]+-[^[:space:]]+)*([[:blank:]]+[A-Za-z_][A-Za-z0-9_]*=("[^"]*"|[^[:space:]"])*)*[[:blank:]]+|time([[:blank:]]+-p)?[[:blank:]]+|nice([[:blank:]]+-n?[[:blank:]]*-?[0-9]+)?[[:blank:]]+|[A-Za-z_][A-Za-z0-9_]*=("[^"]*"|[^[:space:]"])*[[:blank:]]+)*'
