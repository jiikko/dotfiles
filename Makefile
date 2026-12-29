SHELL := /bin/sh

include $(dir $(lastword $(MAKEFILE_LIST)))make/serial-run.mk

# 🚨 継承した git の repo の場所を recipe から外す。hook から起動された make test は GIT_DIR などを
# 持ったまま走り、テストの `git -C <一時 dir>` はそれに負けて継承した repo の config やブランチを書き換える。
# 一覧は `git rev-parse --local-env-vars` と同じ集合 (src/subproc/gitenv.go の gitLocationEnv も同じ)。漏れは
# tests/selftest/test_make_unexports_git_location_env.sh が本物の git と突き合わせて落とす。
# GIT_CONFIG_KEY_<n> / VALUE_<n> は GIT_CONFIG_COUNT を外せば読まれない。$(shell ...) には効かない (make 3.81。読むだけなので受ける)。
unexport GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES \
  GIT_NAMESPACE GIT_PREFIX GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT GIT_IMPLICIT_WORK_TREE GIT_GRAFT_FILE \
  GIT_NO_REPLACE_OBJECTS GIT_REPLACE_REF_BASE GIT_SHALLOW_FILE

# lint 対象の shell script は scripts/discover_shell_scripts.sh が機械的に発見する
# (拡張子 or shebang)。手動維持するのは下の ZSH_SYNTAX_FILES (zsh 例外) だけ。
#
# zsh 固有構文のため shellcheck が解析できない (SC1071) スクリプト。zsh -n で構文チェックする
# (test-zsh-syntax)。zsh 専用構文か否かは意味的性質で shebang/拡張子から機械判定できないため、
# この例外リストだけは手動維持する (同じ .zsh でも zshlib/_av1ify.zsh は sh 互換で shellcheck 側)。
# 新規スクリプトは既定で shellcheck 側に入る: zsh 専用構文なら test-shellcheck が SC1071 で
# 落ちるので、そのときここへ移す。
ZSH_SYNTAX_FILES := \
  bin/av1ify \
  bin/binav1c \
  bin/concat \
  bin/codex-events \
  bin/codex-review \
  bin/diskdoctor \
  bin/dupscan \
  bin/glogx \
  bin/issue-claim \
  bin/lib/go_autobuild.zsh \
  bin/lockman \
  bin/mac-healthcheck \
  bin/mac-lan-manager \
  bin/mac-uninstall \
  bin/mp4-effective-size \
  bin/pro-con \
  bin/ratelimit \
  bin/repair-mp4-timebase \
  bin/runtimeout \
  bin/serial-run \
  bin/session-timeline \
  bin/slack-bbs \
  bin/svcdoctor \
  bin/termwidth \
  bin/tf \
  bin/tmpclean \
  bin/schedkeys \
  bin/treefiler \
  bin/validate-mp4 \
  bin/video_health \
  bin/ja-writing \
  bin/zundamon-kaisetsu \
  scripts/check_syntax.zsh \
  zshlib/_av1ify_lock.zsh \
  zshlib/_codex.zsh \
  zshlib/_concat.zsh \
  zshlib/_concat_helpers.zsh \
  zshlib/_ensure_cli_with_brew.zsh \
  zshlib/_ffprobe_helpers.zsh \
  zshlib/_fs_helpers.zsh \
  zshlib/_reload_then_call.zsh \
  zshlib/_repair.zsh \
  zshlib/_src_env.zsh \
  zshlib/_tmux_session.zsh \
  zshlib/_treefiler_cd.zsh \
  zshlib/_tmux_window_name.zsh

# shellcheck で静的解析する shell スクリプト (sh/bash 互換) = 発見された全 shell script から
# zsh 例外を除いた補集合。手書き列挙しない (発見された script は登録なしで自動的に lint 対象)。
SHELLCHECK_FILES := $(filter-out $(ZSH_SYNTAX_FILES),$(shell scripts/discover_shell_scripts.sh))

# 手書き列挙しない (実測で 25 本中 12 本が検査の外に出ていた)。
# 除外は scripts/discover_yaml_files.sh に理由つきで書く。対象 0 件は失敗する。
YAML_FILES := $(shell scripts/discover_yaml_files.sh)
JSON_FILES := mac/karabiner.json _claude/settings.json _claude/keybindings.json
# ruby -c で構文チェックする ruby ファイル (Brewfile は brew の ruby DSL)。
# _gemrc は YAML だが yamllint default (document-start 必須等) に通らない形式のため
# YAML_FILES に入れず test-ruby-syntax 側で ruby -ryaml パースする。
RUBY_SYNTAX_FILES := Brewfile _pryrc

.PHONY: ci-commands-heavy ci-commands-rest pull test test-full test-scoped-guarded test-listed test-listed-parallel test-listed-serial test-guarded test-all test-changed test-unit clean-tmp test-runtime test-runtime-rest test-discovered test-discovered-parallel test-discovered-serial test-discovered-heavy test-discovered-rest test-discovered-rest-parallel test-self test-nvim test-tmux test-pro-con-slow test-setup test-zshrc test-bats test-syntax test-shellcheck test-zsh-syntax test-yaml test-json test-karabiner test-actionlint test-gitconfig test-ruby-syntax test-lint test-lint-tests test-ci-group-deps test-ci-test-shards test-pipefail-grep-q test-handrolled-timeout test-test-sleeps test-var-multibyte test-exit-trap-finished test-comment-provenance test-instruction-budget test-cd-rc test-cdpath-capture test-trigger-log-writers test-skip-exit-code test-assert-reaches-exit test-workflow-action-pins test-go-project-lanes test-go-test-outside-refs test-bench-paths test-test-scope-decl test-go-packages-index test-devtool-boundary test-skill-sparse-checkout test-unused-excluding-tests test-module test-dupscan-gate test-dupscan-gate-run test-go-lint test-go test-src test-fresh

# ./tmp のスクラッチを掃除する (既定は 30 日より古いトップレベルのエントリ。中に新しい更新があるフォルダは残す。
# skill の dir (bin/skill-tmpdir の印 .skill-tmpdir がある tmp/<skill名>/) は中の session ごとの dir を単位にする)。
#
# ./tmp は「Claude がセッション中に作る成果物 (レポート・中間生成物)」の置き場
# (~/.claude/CLAUDE.md「一時ファイルの配置」)。gitignore なので放っておくと溜まる一方で、
# 2026-09-02 時点で 309 エントリ / 831MB あった (最古は 7 月)。
#
# 🚨 **消す前に、その中身の結論が issue かコードへ移っているか確かめる**
# (`_claude/rules/move-report-conclusions-to-issues.md`)。レポート本体は消えてよいが、
# 却下理由と全数勘定が tmp にしか無い状態で消すと、次の audit が同じ指摘を再生成する。
#
# 🚨 **issue やドキュメントが指している tmp のパスは消すと参照が切れる**。DAYS を絞るだけでは
# 防げないので、まず `make clean-tmp DRY_RUN=1` で一覧を見る。参照の有無は
# `grep -rn 'tmp/' issues/ _claude/` で確かめる (指している側が間違っていることも多い)。
#
# 使い方:
#   make clean-tmp              # 30 日より古いものを消す
#   make clean-tmp DRY_RUN=1    # 消さずに一覧と合計サイズだけ出す
#   make clean-tmp DAYS=7       # 7 日より古いものを消す
# 判定 (中に新しい更新があるフォルダ・登録済みの worktree・読めないものは残す) は scripts/clean_tmp.sh の冒頭。
clean-tmp: DAYS ?= 30
clean-tmp:
	@DAYS=$(DAYS) DRY_RUN=$(DRY_RUN) scripts/clean_tmp.sh

# settings.json の揮発キー (model/effort 等) を settings.local.json へ退避し、
# 残りのキーをソートしてから pull する。設定変更の直後やセッション開始時には
# 自動で書き戻さない。ほかのセッションが設定を変更していないときに実行する。
# pull せずに正規化だけ行うには _claude/hooks/normalize-settings.sh --apply。
# `git pull --rebase` にしない: 同じ checkout の別の fetch と重なると止まる (理由は scripts/pull_main_checkout.sh の冒頭)。
# そのスクリプトも呼ばない: lockman は子を別のプロセスグループで起こすので、ssh が端末でパスフレーズを聞くと止まったままになる。
pull:
	@_claude/hooks/normalize-settings.sh --apply
	@git fetch
	@git rebase

# test-src (= go lint + test) を含める。test-go (テストのみ) にすると、
# CI (_go-project.yml) と test-changed の src 腕は lint + test を回すため、部分実行の
# 方が全体実行より厳しいねじれになる。golangci-lint は各 src Makefile が scripts/golangci_lint.sh 経由で
# 版を固定して呼ぶ (初回に版ごとの決まった場所へビルドする) ので、追加のツールインストールは不要
# 🚨 **集約にする**。prerequisite に並べる形 (`test: a b c`) だと、lint が 1 つ
#   落ちた日は **テストが 1 本も走らないまま赤を見る**。コミット前ゲートとして常用する入口なので、
#   全部走らせてから失敗をまとめて返す (所要時間より「その日の全ての赤が 1 回で見える」を採る)。
#   lint だけ先に見たいときは `make test-lint`。
# 入口の test・test-full は serial-run の順番待ちに入る (make/serial-run.mk)。
# test は作業ツリーの差に関係するものだけを回す (本体は scripts/test_scoped.sh)。test-full は差に関わらず全部 (本体は test-all)。
# 待ちの後・本体の前後で作業ツリーの指紋 (scripts/tree_fingerprint.sh) を比べ、走っている間に変わったら赤にする
# (どの時点の木も検査していない結果を緑として読ませない)。指紋を取れず比べられないときも赤にする (確かめていないものを緑にしない)。
# 指紋を待ちの前に取らない: 待っている間の編集は検査に混ざらない
# 何を選ぶかは scripts/test_scope.py (--help)、回し方は scripts/test_scoped.sh の冒頭 (--help)。
# 差が push 先との merge-base から作業ツリーまでで、共通の部品 (この Makefile など) を変えていれば全部に切り替わる。
# 選ぶのは待ちの後 (test-scoped-guarded の中): 待っている間の編集も選び方に入る。
# 緑で終わったら、scripts/verified_trees.sh が test-scope:<起点の木> の label で木を記録する (bin/land が分岐点の木と照合する)。
# tests/selftest は回さない (全部のときも)。仕組みを変えた差では「make test-self も回すこと」と出す
test:
	@+$(serial_run) $(MAKE) --no-print-directory test-scoped-guarded

# 差に関わらず全部を回す (CI が job に分けて回している範囲と同じ。tests/selftest は make test-self)。
test-full:
	@+$(serial_run) $(MAKE) --no-print-directory test-guarded

test-scoped-guarded:
	@+$(call with_tree_guard,./scripts/verified_trees.sh run-scoped -- env MAKE="$(MAKE) --no-print-directory" ./scripts/test_scoped.sh)

# 緑で終わったら、見ていた木を scripts/verified_trees.sh が記録する (bin/land が push する木と照合する)
define with_tree_guard
before=$$(./scripts/tree_fingerprint.sh print) || before=""; \
rc=0; $(1) || rc=$$?; \
./scripts/tree_fingerprint.sh check "$$before" || rc=1; \
exit $$rc
endef
test-guarded:
	@+$(call with_tree_guard,./scripts/verified_trees.sh run test -- $(MAKE) --no-print-directory test-all)

test-all:
	@+$(call run_all_targets,test-lint test-runtime test-src)

# 変更したパスだけ検証する (CI の paths filter のローカル対応物)。何を選ぶかの規則は scripts/test_scope.py (--help) だけが持ち、
# scripts/test_changed.sh (--help) は選ばれたものを実行する。共有 working tree では dirty に並行
# セッションの変更が混ざるため、PATHS は自動推定せず必ず明示で渡す。
# DRY_RUN は 1 のときだけ有効 (非空 truthy にすると DRY_RUN=0 が「無効の
# つもりでテスト未実行のまま green」になるため filter で厳密一致させる)。
# 例: make test-changed PATHS="_claude/settings.json src/glogx/tui.go"
test-changed:
	@./scripts/test_changed.sh $(if $(filter 1,$(DRY_RUN)),--dry-run) $(PATHS)

# 渡したファイルに対応するテストだけを回す (変えたテスト自身・直に名指すテスト・dir を書いた test-scope: reads のテスト・src/<m>/ の下は module の lint と test の全部・test-lint と test-syntax)。
# make -n / -t / -q では選んだものを出すだけで、何も回さず記録もしない (recipe は $(MAKE) を含むので -n でも走る。止めるのは scripts/test_unit.sh)。
# 手元の入口はこれ: Claude の Bash から打つ make test / test-full / test-self は serial-run の hook が止める (.serial-run-local-ban。CI と人の端末は止めない)。
# 回さなかったもの (dir ごと丸ごと・数え上げるテスト・利用側の module など) は「ci」の行に出し、push の後に CI が見る。
# 緑なら、渡したファイルごとに中身の記録を書く (bin/land が、文書以外の変えたファイルが全部ここで緑だったかを照合する)。
# 使い方・結果の読み方・rc は scripts/test_unit.sh --help。PATHS が空なら、差から組んだコマンドを出して落ちる。DRY_RUN は 1 のときだけ有効。
# 何も回さない呼び方 (PATHS が空・DRY_RUN=1) は順番待ちに入れない
# 例: make test-unit PATHS="_claude/hooks/retro-open.sh src/glogx/ime.go"
test-unit:
	@$(if $(filter 1,$(DRY_RUN)),,$(if $(strip $(PATHS)),$(serial_run))) env MAKE="$(MAKE) --no-print-directory" ./scripts/test_unit.sh $(if $(filter 1,$(DRY_RUN)),--dry-run) $(PATHS)

# tests/ 配下の任意ディレクトリを単体実行する汎用入口 (test-changed が選んだテストの並びもここへ渡す)。
# test-nvim 等の名前付きターゲットと同じ run_tests を使うため挙動は等価
test-dir:
	@[ -n "$(DIR)" ] || { echo "✗ DIR を指定してください (例: make test-dir DIR=tests/claude)" >&2; exit 1; }
	@$(call run_tests,$(DIR))

# run_all_targets は列挙したターゲットを**全部走らせてから**集約して失敗を返す。
#
# 🚨 prerequisite に並べる形 (`test-runtime: a b c`) だと、先に落ちた 1 本で make が中断し、
#   後続が **1 度も実行されないまま CI ログから消える**。2026-08-25 に 2 回起き、
#   push 済みの tests/codex_fanout.bats の修正が数時間 CI 未検証のまま放置された
#   (赤の原因が別にある間、bats は永久に走らない)。
#   「CI が緑になったら確認する」は、この形では成立しない。
#
# 🚨 失敗したターゲット名を最後にまとめて出す。1 本目の失敗で埋もれると、後続の失敗が
#   スクロールの上に隠れて「1 件だけ直せばよい」と誤読される。
define run_all_targets
targets="$(1)"; \
[ -n "$$targets" ] || { echo "✗ run_all_targets に対象が 0 件 (呼び出しが壊れている)" >&2; exit 1; }; \
failed=""; \
for t in $$targets; do \
	$(MAKE) $$t || failed="$$failed $$t"; \
done; \
if [ -n "$$failed" ]; then \
	{ echo ""; echo "✗ 失敗したターゲット:$$failed"; } >&2; \
	exit 1; \
fi
endef

# runner が起動する各テストへ空で渡す、runner 自身の集計先。テストの中で runner をわざと落とす make
# (tests/selftest/test_test_fail_ledger.sh) が受け継ぐと、偽の失敗が外側の全腕合計と本物の記録に混ざる。
# MAKEFLAGS なども空にする: 外側の make がコマンド行で受けた値 (CI の TEST_SHARD=1/2 など) は MAKEFLAGS に乗り、
# テストの中の make に届いて、偽の suite を組で割る (tests/selftest/test_no_failfast_entrypoints.sh が落ちた)。
# コマンド行の値は環境変数としても子へ渡るので TEST_SHARD も空にする (本物の Makefile を読まない make や make -e が拾う)。
TEST_CHILD_ENV := TEST_FAIL_LEDGER= TEST_FAILS_SUMMARY= TEST_SKIPS_SUMMARY= TEST_RAN_OUT= MAKEFLAGS= MFLAGS= MAKELEVEL= TEST_SHARD= PATH="$$TEST_PATH"

# TEST_CHILD_ENV の PATH を用意する。bin にしか無い道具を素の名前で呼ぶと、手元でも CI と同じく rc=127 で落ちる
# (CI の PATH には dotfiles の bin/ が無い。仕組みと検出しない形は scripts/test_bare_bin_guard.sh の冒頭)。
# 並列版は sh -c の中で展開するので export する。作れないときは止める (空の PATH で走らせると全部が 127 になる)。
define bare_bin_guard
TEST_PATH=$$(./scripts/test_bare_bin_guard.sh "$(CURDIR)" "$(1)") && [ -n "$$TEST_PATH" ] || { echo "✗ テストへ渡す PATH を作れない (scripts/test_bare_bin_guard.sh)" >&2; exit 1; }; export TEST_PATH
endef

# 落ちたテストの一覧 $(2) (1 行 1 名前) を、種類 $(1) で落ちたテストの記録 (scripts/test_fail_ledger.sh) へ足す。
# runner ごとに 1 回だけ呼ぶ: 全腕合計で書くと単独の target の失敗が漏れ、腕と合計の両方で書くと 2 重になる。
# 結果を報告しなかったテスト (並列 runner の故障) は渡さない。走っていないテストを落ちたと数えるため。
# 中断 (Ctrl-C・TERM・HUP) した run も渡さない。runner の trap は exit しないので中断の後も一覧まで進み、
# 中断で落ちたテストを落ちたと数える。呼ぶ側は record_interrupt_trap で印 (interrupted) を立てておく。
# 記録の失敗はテストの結果を変えない (理由は出す)。
define record_failed_tests
if [ -n "$${interrupted:-}" ]; then echo "[記録] 中断した run なので、落ちたテストを記録しない" >&2; \
else ./scripts/test_fail_ledger.sh record $(1) "$(2)" || echo "✗ 落ちたテストの記録を書けなかった (テストの結果は変えない)" >&2; fi
endef
# $(1) は中断のときに一緒に走らせる後始末 (空でもよい)。EXIT の後始末は呼ぶ側が別に張る。
# 結果を出したテスト $(2) と rc $(1) を、TEST_RAN_OUT (追記先のファイル。scripts/test_scoped.sh が渡す) があれば 1 行「rc 名前」で足す。
# 選んだテストが本当に走ったかを、呼んだ側が一覧と突き合わせる。runner の中で打ち切られたテストは行が出ない
define note_test_ran
[ -z "$${TEST_RAN_OUT:-}" ] || echo "$(1) $(2)" >> "$$TEST_RAN_OUT"
endef
define record_interrupt_trap
interrupted=; trap 'interrupted=1; $(1)' INT TERM HUP
endef

# run_tests / run_tests_parallel が出した失敗・skip の一覧を、腕をまたいで合算するための受け口。
# TEST_FAILS_SUMMARY / TEST_SKIPS_SUMMARY (追記先のファイルパス) が環境に在るときだけ追記する。
# 単体で `make test-tmux` 等を叩いたときは未設定なので何もしない。
# runner が控えたテストごとの所要 $(1) (1 行「秒 名前」) から、長い順に 10 件を出す。CI の job が上限
# (tests.yml の timeout-minutes) に近づいたとき、どのテストが時間を食っているかをログだけで読むため。
# 並列腕の所要は同時に走る他のテストの負荷を含むので、単独で走らせたときより長く出る。
define print_slowest_tests
if [ -s "$(1)" ]; then echo ""; echo "[時間] 長いテスト上位 10 件 (秒。並列腕は同時に走る他のテストの負荷を含む):"; sort -rn "$(1)" | head -10 | sed 's/^/  /'; fi
endef

define append_test_summary
if [ -n "$${TEST_FAILS_SUMMARY:-}" ]; then cat "$(1)" >> "$$TEST_FAILS_SUMMARY"; fi; \
if [ -n "$${TEST_SKIPS_SUMMARY:-}" ]; then cat "$(2)" >> "$$TEST_SKIPS_SUMMARY"; fi
endef

# run_all_targets の上に「両腕の失敗テスト名 / skip 件数の合算」を重ねる (test-discovered 系専用)。
# 腕ごとに出る `✗ 失敗したテスト:` は後続の腕のログで上へ流れ、run_all_targets の末尾には
# ターゲット名しか出ないので、最後にテスト名を再掲する (1 本目の失敗で埋もれて「1 件だけ直せば
# よい」と誤読される、を腕の単位で防ぐ)。skip も腕ごとの数を人が足さずに済むよう合計を出す。
# 集約の中身 (全部走らせる / ターゲット名をまとめる) は run_all_targets のまま (subshell で包み、
# その exit は rc として受け取る)。skip は失敗ではないので rc に影響させない。
define run_test_arms
sum_f=$$(mktemp); sum_s=$$(mktemp); rc=0; \
( export TEST_FAILS_SUMMARY="$$sum_f" TEST_SKIPS_SUMMARY="$$sum_s"; $(call run_all_targets,$(1)) ) || rc=$$?; \
if [ -s "$$sum_s" ]; then { echo ""; echo "[skip] 全腕合計: 丸ごと skip したテスト $$(wc -l < "$$sum_s" | tr -d ' ') 件 (失敗ではない。増えていたら理由を確かめる):"; sed 's/^/  /' "$$sum_s"; }; fi; \
if [ -s "$$sum_f" ]; then { echo ""; echo "✗ 全腕合計: 失敗したテスト $$(wc -l < "$$sum_f" | tr -d ' ') 件:"; sed 's/^/  /' "$$sum_f"; } >&2; fi; \
rm -f "$$sum_f" "$$sum_s"; \
exit $$rc
endef

test-runtime:
	@+$(call run_all_targets,test-syntax test-discovered test-bats)

# tests/ 配下のテストを自動発見して実行する共通ルール。発見規約: test_*.sh (ファイル名に
# *helper* を含むものは除く。ヘルパーは lib/ か非 test_ 名で置く)。この規約を満たすファイルを
# 置くだけで実行対象になる = Makefile への登録が不要で、死蔵テスト (書いたのに CI で走らない)
# が構造的に発生しない。ファイル名の空白・改行は非対応 (旧・手動列挙時代と同じ前提)。
# 発見 0 件は fail にする (テストを持つディレクトリしか対象にしないため、0 件 = ディレクトリの
# 改名/不在や find の失敗がパイプに隠れて「未実行なのに成功」する状態。それを弾く)。
# 🚨 **fail-fast しない** (並列版 run_tests_parallel と揃える)。1 本目で止めると、
#   ソート順で後ろのテストが **1 度も走らないまま CI ログから消える**。
#   壁をターゲット境界からファイル境界へ動かしただけになる — test-bats だけを救っても、`.sh` 側の隠れは残る。
#   失敗は一時ファイルへ集め、最後にまとめて出す (`while` はパイプの subshell なので変数が返らない)。
#
# 🚨 **各テストは使い捨ての TMPDIR で走らせる**。テストとその子プロセスが
# **`${TMPDIR:-/tmp}` を組み立てて** `mktemp` する形 (例: `scripts/tmux_schedule_keys.sh` の
# `SK_TMP_PREFIX="${TMPDIR:-/tmp}/schedkeys"`) は、隔離しないと実機の `/var/folders/.../T` へ
# 撒き続ける。🚨 **素の `mktemp -d` / `mktemp -t pfx` は TMPDIR 環境変数を見ない** ので
# ここでは隔離できない (macOS は `_CS_DARWIN_USER_TEMP_DIR` を使う。実測 2026-09-08)。
# そちらの後始末は各テストの trap の責任。macOS のそこは**起動時にしか
# 一掃されない** (`/etc/periodic/` が無い。実測 2026-09-06: uptime 64 日 / 7 日超のエントリ
# 2,766 個 / `test_schedule_keys.sh` 由来だけで 14,147 個)。
# **runner が作って runner が消す**形にしてあるので、テスト側の後始末漏れもここで回収される
# (掃除機構の新設ではない — 発生源のディレクトリをそのまま捨てているだけ)。
# テスト側で `export TMPDIR` しているものは従来どおりそちらが勝つ (二重に隔離されるだけで無害)。
#
# 🚨 **スイート全体で 1 つの親 dir を作り、EXIT/INT/TERM/HUP の trap で丸ごと消す**。
# テストごとの `rm -rf` だけだと **Ctrl-C / CI のキャンセル / xargs がシグナルで殺されたとき**に
# 各テストのツリーが丸ごと残る。
# 🚨 **各テストの stdin は /dev/null にする**。while の stdin はテストの一覧のパイプなので、そのまま起動すると
# stdin を読むテストが**残りの一覧を食べ、後ろのテストが黙って走らない** (実測 2026-10-07: make test-dir DIR=tests で
# test_claude_links_sync.sh の後の 129 本が走らず、名前の途中で切れた `_sequence.sh` の失敗だけが出た)。
# 並列版は xargs が子の stdin を /dev/null にするので同じことは起きない。
# 🚨 `mktemp -d` の失敗は**止める**。空の `td` で走らせると `${TMPDIR:-/tmp}` が未設定扱いになり、
# 隔離が消えたまま緑が続く (fail-open)。
define run_tests
tests=$$(find $(1) -type f -name 'test_*.sh' ! -name '*helper*' -print | sort); \
[ -n "$$tests" ] || { echo "✗ $(1) 配下にテストが見つかりません (find 失敗 or 0 件)。本当に test_*.sh が無いディレクトリなら、テストを足すか scripts/test_scope.py の規則の振り先を直す" >&2; exit 1; }; \
fails=$$(mktemp); skips=$$(mktemp); \
suite_td=$$(mktemp -d) && [ -n "$$suite_td" ] || { echo "✗ 使い捨て TMPDIR を作れない (mktemp -d 失敗)。隔離なしで走らせない" >&2; exit 1; }; \
trap 'rm -rf "$$suite_td"' EXIT; $(call record_interrupt_trap,rm -rf "$$suite_td"); \
$(call bare_bin_guard,$$suite_td/bare-bin-stubs); \
durs="$$suite_td/durations"; i=0; \
printf '%s\n' "$$tests" | while IFS= read -r t; do echo "[run] $$t"; \
	i=$$((i+1)); td="$$suite_td/$$i"; mkdir -p "$$td"; st=$$(date +%s); \
	rc=0; $(TEST_CHILD_ENV) TMPDIR="$$td" "$$t" </dev/null || rc=$$?; \
	if [ "$$rc" -eq 77 ]; then echo "$$t" >> "$$skips"; elif [ "$$rc" -ne 0 ]; then echo "$$t" >> "$$fails"; fi; $(call note_test_ran,$$rc,$$t); \
	echo "$$(( $$(date +%s) - st )) $$t" >> "$$durs"; rm -rf "$$td"; done; \
$(call print_slowest_tests,$$durs); \
$(call record_failed_tests,sh,$$fails); $(call append_test_summary,$$fails,$$skips); \
if [ -s "$$skips" ]; then { echo ""; echo "[skip] 丸ごと skip したテスト $$(wc -l < "$$skips" | tr -d ' ') 件 (失敗ではない。増えていたら理由を確かめる):"; sed 's/^/  /' "$$skips"; }; fi; \
if [ -s "$$fails" ]; then { echo ""; echo "✗ 失敗したテスト:"; sed 's/^/  /' "$$fails"; } >&2; rm -f "$$fails" "$$skips"; exit 1; fi; \
rm -f "$$fails" "$$skips"
endef

# run_tests の並列版。各テストは独自 tempdir で独立しているものだけに使うこと
# (共有資源に触る領域は SERIAL_TEST_DIRS に列挙して直列の run_tests に回す)。
# 🚨 **exit 77 = そのファイルは丸ごと skip した** (automake の慣例)。0 と区別しないと、依存が
# 無くて何も検査しなかったテストが合格と同じ `[ok]` になる。実害: 2026-08-29 に
# test_deny_bare_tmux_kill.sh が timeout(1) 不在で丸ごと skip し、**60 件の assert が消えたのに
# `[ok]`** と集計されていた。skip 自体は失敗ではないので緑のままにするが、
# **件数と一覧を出して「増えた」に気づける**ようにする (直列版と同じ形で最後に出す)。
# テストごとにファイルへ隔離し、失敗時にまとめて吐く (並列で行が混ざるのを防ぐ)。
# 🚨 その受け皿 (out) を suite_td の外に作らない。テストが自分を起こした sh を kill すると、末尾の後始末まで進まず、共用の一時領域に残る。
# 🚨 テストを起こす sh は、受け皿を読むのも一覧に追記するのも、先に開いた番号 (3〜7) で行い、path で開き直さない。Ctrl-C で xargs が先に死ぬと、
#   runner はどちらも消して先に終わる。その後に落ちたテストの出力が読めなくなり、消した一覧を共用の一時領域に作り直す。
#   TEST_RAN_OUT だけは path で足す (渡す側が dir ごと消すので、作り直さない)。
# fail-fast はしない (xargs は失敗後も残りを流す)。失敗・skip・実行済みの一覧は追記専用の一時
# ファイルに集める (短い 1 行の O_APPEND は並列でも混ざらない)。判定はその一覧で行い、xargs の
# 終了コードは「一覧が空なのに非 0」= runner 自体の故障を拾うためだけに見る (sh 不在等を緑にしない)。
# 🚨 **入力の本数と「結果を報告した本数」を突き合わせる**。xargs は utility がシグナルで死ぬか
# exit 255 で終わると **残りの入力を捨てて** 打ち切る (man xargs)。このとき捨てられたテストは
# 失敗一覧にも skip 一覧にも出ないので、他に 1 本でも普通に落ちていれば「失敗 1 件」に見えて
# **未実行が緑の中に埋もれる**。実測 2026-09-05: 12 本中 1 本が sh ごと kill されると報告は 11 本に
# なり、出力は通常失敗 1 件だけだった。件数を出すのは「走った証拠」を毎回残すため
# (_claude/rules/verify-execution-not-just-exit-code.md)。
# parallel-each は不採用: CI runner に Go が無くビルドできない・retries/resume の
# 既定がテスト用途と合わない (状態ファイルを repo に作る) ため、素の xargs -P を使う。
# (parallel-each 自体は 2026-09-08 にこの repo から出て good-chrome-extensions へ移った。
# 不採用の理由は道具の所在に依らないので、判断はそのまま残す。)
NPROC := $(shell getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)
# TEST_SHARD=k/n を渡すと、並列の runner は発見したテストを n 組に振り、k 組目だけを走らせる (CI で 1 つの腕を
# 複数の job に分けるため。組は .github/workflows/tests.yml の matrix が 1/n〜n/n を全部持つことを
# scripts/check_ci_test_shards.sh が検査する)。振り分けは名前の順 (LC_ALL=C) で交互にする: どの job も同じ
# 一覧から同じ組を引き、足したテストはどれかの組に必ず入る。何も渡さなければ全部を走らせる。
TEST_SHARD :=
define test_shard_filter
case "$(TEST_SHARD)" in \
	'') ;; \
	[123456789]/[123456789]) sk=$$(printf '%s' "$(TEST_SHARD)" | cut -d/ -f1); sn=$$(printf '%s' "$(TEST_SHARD)" | cut -d/ -f2); \
		tests=$$(printf '%s\n' "$$tests" | LC_ALL=C sort | awk -v k="$$sk" -v n="$$sn" '(NR - 1) % n == k - 1'); \
		[ -n "$$tests" ] || { echo "✗ TEST_SHARD=$(TEST_SHARD) の組が 0 件 (組の番号が組の数を超えているか、テストが組の数より少ない)" >&2; exit 1; } ;; \
	*) echo "✗ TEST_SHARD は k/n (1 桁の数) で渡す: '$(TEST_SHARD)'" >&2; exit 1 ;; \
esac
endef
define run_tests_parallel
tests=$$(find $(1) -type f -name 'test_*.sh' ! -name '*helper*' -print | sort); \
[ -n "$$tests" ] || { echo "✗ $(1) 配下にテストが見つかりません (find 失敗 or 0 件)。本当に test_*.sh が無いディレクトリなら、テストを足すか scripts/test_scope.py の規則の振り先を直す" >&2; exit 1; }; \
$(call test_shard_filter); \
fails=$$(mktemp); skips=$$(mktemp); ran=$$(mktemp); exp=$$(mktemp); miss=$$(mktemp); xrc=0; rc=0; \
suite_td=$$(mktemp -d) && [ -n "$$suite_td" ] || { echo "✗ 使い捨て TMPDIR を作れない (mktemp -d 失敗)。隔離なしで走らせない" >&2; exit 1; }; \
trap 'rm -rf "$$suite_td"' EXIT; $(call record_interrupt_trap,rm -rf "$$suite_td"); \
$(call bare_bin_guard,$$suite_td/bare-bin-stubs); \
durs="$$suite_td/durations"; \
printf '%s\n' "$$tests" | SUITE_TD="$$suite_td" xargs -P $(NPROC) -n 1 sh -c \
	'out=$$(mktemp "$$SUITE_TD/out.XXXXXX") && exec 3<"$$out" && td=$$(mktemp -d "$$SUITE_TD/XXXXXX") || exit 1; st=$$(date +%s); \
	$(TEST_CHILD_ENV) TMPDIR="$$td" "$$0" >"$$out" 2>&1 3<&- 4>&- 5>&- 6>&- 7>&-; rc=$$?; \
	d=$$(( $$(date +%s) - st )); rm -rf "$$td"; echo "$$0" >&4; echo "$$d $$0" >&7; $(call note_test_ran,$$rc,$$0); \
	if [ "$$rc" -eq 0 ]; then echo "[ok] $$0 ($${d}s)"; \
	elif [ "$$rc" -eq 77 ]; then echo "[skip] $$0 ($${d}s)"; cat <&3; echo "$$0" >&6; \
	else echo "[FAIL] $$0 ($${d}s)"; cat <&3; echo "$$0" >&5; rm -f "$$out"; exit 1; fi; rm -f "$$out"' \
	4>>"$$ran" 5>>"$$fails" 6>>"$$skips" 7>>"$$durs" || xrc=$$?; \
printf '%s\n' "$$tests" | LC_ALL=C sort > "$$exp"; LC_ALL=C sort "$$ran" > "$$ran.s"; \
LC_ALL=C comm -23 "$$exp" "$$ran.s" > "$$miss"; \
echo ""; echo "[並列] 対象 $$(wc -l < "$$exp" | tr -d ' ') 件 / 結果を報告 $$(wc -l < "$$ran.s" | tr -d ' ') 件 (並列度 $(NPROC)$(if $(TEST_SHARD),、組 $(TEST_SHARD)))"; \
$(call print_slowest_tests,$$durs); \
if [ -s "$$skips" ]; then { echo ""; echo "[skip] 丸ごと skip したテスト $$(wc -l < "$$skips" | tr -d ' ') 件 (失敗ではない。増えていたら理由を確かめる):"; sed 's/^/  /' "$$skips"; }; fi; \
if [ -s "$$miss" ]; then { echo ""; echo "✗ 結果を報告しなかったテスト $$(wc -l < "$$miss" | tr -d ' ') 件 (走ったかどうか自体が不明。xargs は utility がシグナルで死ぬか exit 255 だと残りの入力を捨てる):"; sed 's/^/  /' "$$miss"; } >&2; rc=1; fi; \
if [ -s "$$fails" ]; then { echo ""; echo "✗ 失敗したテスト:"; sed 's/^/  /' "$$fails"; } >&2; rc=1; fi; \
$(call record_failed_tests,sh,$$fails); sed 's/$$/ (結果を報告しなかった)/' "$$miss" >> "$$fails"; $(call append_test_summary,$$fails,$$skips); \
rm -f "$$fails" "$$skips" "$$ran" "$$ran.s" "$$exp" "$$miss"; \
[ "$$rc" -eq 0 ] || exit 1; \
[ "$$xrc" -eq 0 ] || { echo "✗ 並列 runner (xargs) が rc=$$xrc で終わったが、失敗したテストの記録が無い (runner 自体の故障)" >&2; exit 1; }
endef

# 新品チェックアウト (= 追跡されているものだけがある状態) で回す opt-in レーン。
# 「手元には在るが git に載っていないもの」への依存を push 前に出す。判定は「ignore か」では
# なく「git に載っているか」: 空ディレクトリ (issues/next/) も untracked も同じ形で壊れる。
# 🚨 test からは呼ばない (所要時間を倍にしない。push 前に自分で叩く)。HEAD で回るので
#    未コミットの変更は検査しない — これは「新品チェックアウト」の定義そのもの。
# 後始末と残骸掃除の正本は scripts/with_fresh_worktree.sh。
test-fresh:
	@./scripts/with_fresh_worktree.sh $(MAKE) test-discovered test-self test-bats

# test-runtime の実行本体。tests/ 全体を走査するため、新ディレクトリ tests/foo/ を作っても
# 自動で拾われる (ディレクトリ単位の死蔵も発生しない。新ディレクトリは並列腕に入る)。
#
# 並列腕 (tests/ から SERIAL_TEST_DIRS と SELF_TEST_DIRS を除いた全部) と直列腕 (SERIAL_TEST_DIRS) の 2 本に分け、
# run_test_arms (= run_all_targets + 両腕の失敗テスト名 / skip 件数の合算) で**両方走らせてから**
# 失敗をまとめる (片方が落ちてももう片方は必ず走る)。
# 直列に据え置くのは共有資源 (tmux サーバ / nvim の状態) に触り、並列時の競合を検証していない領域。
# 実測 2026-09-05 (14 コア): 直列 1 本で 367s → 並列腕 122s + 直列腕 89s。
# 🚨 SERIAL_TEST_DIRS のパスを移動/改名したら直列腕の 0 件検知が fail するのでここを更新する
#   (CI_HEAVY_TEST_DIRS と同じ契約)。並列腕へ移すときは、そのテストが独自 tempdir だけで閉じていて
#   共有資源に触らないことを確かめてから。
SERIAL_TEST_DIRS := tests/tmux tests/nvim tests/zshrc/tmux-session
SERIAL_PRUNE := \( $(foreach d,$(SERIAL_TEST_DIRS),-path $(d) -o) -false \) -prune -o

# 自己テスト (lint の検査スクリプト・テストの runner・CI の構成・golangci の設定など、検査の仕組みそのものを検査するテスト) の置き場。
# make test (test-discovered / test-discovered-rest) からは外し、make test-self と CI の self の job (tests.yml) で回す
# (make test の所要を、利用者向けの道具と設定のテストに使うため)。tests/ を走査する除外方式なので、ここに置いたテストは
# 登録なしで test-self の対象になり、make test からは外れる。🚨 利用者向けの道具のテストと、src の規約を pin するテストはここに置かない
# (make test で守らなくなる)。パスを動かしたら test-self の 0 件検知が落ちるのでここを直す
SELF_TEST_DIRS := tests/selftest
SELF_PRUNE := \( $(foreach d,$(SELF_TEST_DIRS),-path $(d) -o) -false \) -prune -o

test-self:
	@$(call run_tests_parallel,$(SELF_TEST_DIRS))

test-discovered:
	@+$(call run_test_arms,test-discovered-parallel test-discovered-serial)

# 一覧のテストだけを回す (scripts/test_scoped.sh が使う)。TEST_LIST は、回すテストを 1 行 1 本 (repo の root からの相対パス) で書いたファイル。
# 命令行でだけ渡せる: 環境変数の値は下の := が捨てる。全部を回す target (test-discovered* など) はこの変数を読まないので、
# 漏れて残った値で全部の run が狭まることは無い。腕の分け方は test-discovered と同じで、tests/selftest は一覧にあっても回さない。
# 一覧にあるのに発見の規約 (test_*.sh・helper を含まない) に合わないパスは黙って落ちるので、呼ぶ側が TEST_RAN_OUT と突き合わせる
TEST_LIST :=
empty :=
space := $(empty) $(empty)
listed_serial_re = ^($(subst $(space),|,$(strip $(SERIAL_TEST_DIRS))))/
listed_self_re = ^($(subst $(space),|,$(strip $(SELF_TEST_DIRS))))/
listed_none = case "$$l" in *[!\ ]*) ;; *) echo "[一覧] $(1)で回すテストは無い"; exit 0 ;; esac
test-listed:
	@[ -n "$(TEST_LIST)" ] && [ -s "$(TEST_LIST)" ] || { echo "✗ 回すテストを 1 行 1 本で書いたファイルを命令行で渡す (make test-listed TEST_LIST=<ファイル>。空のファイルと環境変数は受けない)" >&2; exit 1; }
	@+$(call run_test_arms,test-listed-parallel test-listed-serial)

test-listed-parallel:
	@l=$$(grep -vE '$(listed_serial_re)' "$(TEST_LIST)" | grep -vE '$(listed_self_re)' | tr '\n' ' '); $(call listed_none,並列腕); \
	$(call run_tests_parallel,$$l)

test-listed-serial:
	@l=$$(grep -E '$(listed_serial_re)' "$(TEST_LIST)" | tr '\n' ' '); $(call listed_none,直列腕); \
	$(call run_tests,$$l)

test-discovered-parallel:
	@$(call run_tests_parallel,tests $(SERIAL_PRUNE) $(SELF_PRUNE))

test-discovered-serial:
	@$(call run_tests,$(SERIAL_TEST_DIRS))

# CI (tests.yml) の並列分割用。実行時間の大きい ffmpeg 系 (av1ify/concat) を heavy として
# 分離し、rest は「tests/ 全体から heavy を除外」の除外方式にする。新ディレクトリは自動で
# rest 側に入るため、グループ列挙の更新漏れによる死蔵は発生しない。heavy のパスを
# 移動/改名した場合は run_tests の 0 件検知が heavy 側を fail させるのでここを更新する。
CI_HEAVY_TEST_DIRS := tests/zshrc/av1ify tests/zshrc/concat
CI_HEAVY_PRUNE := \( $(foreach d,$(CI_HEAVY_TEST_DIRS),-path $(d) -o) -false \) -prune -o

# CI (tests.yml) が各グループで用意するランタイム依存 (コマンド名)。brew の formula 名が
# 違うもの (bats → bats-core / rg → ripgrep) の写像は
# .github/actions/ensure-toolchain の case 文にある。
# グループ定義 (上の
# CI_HEAVY_TEST_DIRS) と同じ場所に置く: workflow 側にハードコードすると、heavy に bats/tmux
# 依存のテストを足したとき「Makefile だけ直して CI が command not found で落ちる」まで
# 気づけない (どのディレクトリが heavy かの出典はここ、依存の出典は workflow、の二重管理)。
# heavy は zsh テストのみなので tmux/bats を省いて ~60s 節約している。
# ffmpeg (ffprobe も同じ formula) は av1ify の e2e (tests/zshrc/av1ify/test_av1ify_vfr_e2e.sh) 用。
# 無いと e2e は exit 77 で skip し、CI では一度も走らない。
CI_COMMANDS_HEAVY := zsh make ffmpeg python3
CI_COMMANDS_REST  := tmux zsh make bats rg
# rest にはあるが heavy には無い = heavy で使うと CI が落ちるコマンド (乖離検査の対象)
CI_COMMANDS_ONLY_REST := $(filter-out $(CI_COMMANDS_HEAVY),$(CI_COMMANDS_REST))

# 値の確認用 (人間と test-ci-group-deps の照合対象)。
# 🚨 workflow はこのターゲットを呼べない: 依存を解決する時点で make があるとは限らないため。
# workflow は Makefile の生の行を sed で読む = 実際の契約は「1 行の `:=` で書くこと」で、
# make の意味論 (+= / 行継続 / $(OTHER)) は通らない。
# その食い違いは test-ci-group-deps が make の値と sed の結果を突き合わせて検出する。
ci-commands-heavy:
	@echo '$(CI_COMMANDS_HEAVY)'
ci-commands-rest:
	@echo '$(CI_COMMANDS_REST)'

# heavy グループのテストが「heavy に入れていないコマンド」へ依存していないか検査する。
# 依存の決定は人間が行う (= 二重管理そのものは残る) ので、乖離だけを機械的に落とす。
test-ci-group-deps:
	@CI_HEAVY_TEST_DIRS='$(CI_HEAVY_TEST_DIRS)' CI_COMMANDS_ONLY_REST='$(CI_COMMANDS_ONLY_REST)' \
		CI_COMMANDS_HEAVY='$(CI_COMMANDS_HEAVY)' CI_COMMANDS_REST='$(CI_COMMANDS_REST)' \
		scripts/check_ci_group_deps.sh

# CI の TEST_SHARD の組 (rest の並列腕を複数の job に分ける) が tests.yml で欠けずに揃っているか検査する。
test-ci-test-shards:
	@scripts/check_ci_test_shards.sh

# `… | grep -q` が pipefail 下で判定を反転させる形を落とす。
# 正本は scripts/check_pipefail_grep_q.sh (なぜ危険か・直し方・例外マーカーはそこに書いてある)。
test-pipefail-grep-q:
	@scripts/check_pipefail_grep_q.sh

# 時間の上限付き実行を runtimeout (bin/runtimeout) 以外で書いた箇所を落とす。
# 正本は scripts/check_handrolled_timeout.sh (なぜ危険か・検出しない形・例外マーカーはそこに書いてある)。
test-handrolled-timeout:
	@scripts/check_handrolled_timeout.sh

# テストに理由の印の無い sleep を足させない。正本は scripts/check_test_sleeps.sh (規則・印の書き方・検出しない形)
test-test-sleeps:
	@scripts/check_test_sleeps.sh

# コードコメントに変更の経緯・レビューの出所の語を増やさない。規範は CLAUDE.md の「何をどこに書くか」、
# 語彙・ラチェットの一覧・検出しない形は scripts/check_comment_provenance.sh の冒頭
test-comment-provenance:
	@scripts/check_comment_provenance.sh

# 毎セッション全文読まれる指示ファイル (_claude/CLAUDE.md・paths: の無い rule) の合計を Claude Code の上限 150k 字の内に保つ。
# 数え方・repo の指示ファイルの字数 (他の repo の分)・検出しないものは scripts/check_instruction_budget.sh の冒頭
test-instruction-budget:
	@scripts/check_instruction_budget.sh

# bash 3.2 で `$var` の直後に全角を置いて変数名を読み違える形を落とす。正本は scripts/check_var_before_multibyte.sh
test-var-multibyte:
	@scripts/check_var_before_multibyte.sh

# いつも bash 3.2 で動くスクリプトが、途中で落ちても rc=0 で終わる形を落とす。正本は scripts/check_exit_trap_finished.sh
test-exit-trap-finished:
	@scripts/check_exit_trap_finished.sh

# tests/ で `cd` の rc を見ていない行を落とす。cd が失敗しても CWD (= repo root)
# のまま先へ進み、fixture が repo に書かれる形を止める。意図的な例外は行内の `cd-rc: allow`。
test-cd-rc:
	@scripts/check_cd_rc_in_tests.sh

# `$(cd …)` でパスを取る前に CDPATH を外していない行を落とす。export された CDPATH の下では相対パスの cd が
# 解決先を stdout に出し、取ったパスが 2 行になる。意図的な例外は行内の `cdpath: allow`。
test-cdpath-capture:
	@scripts/check_cdpath_before_cd_capture.sh

# devtool/ (別の repo へ切り出す前提の道具) の中から devtool/ の外を参照する書き方を落とす。止める形と検出しない形は script の冒頭
test-devtool-boundary:
	@scripts/check_devtool_boundary.sh

# skill の文書の sparse-checkout set の一覧が、一覧の module が go.mod の replace で使う dir を全部含むかを見る (漏れると取り出した側の初回のビルドが落ちる)
test-skill-sparse-checkout:
	@scripts/check_skill_sparse_checkout.sh

# 共有観測ログ (tt-restore-trigger.log) の書き手が guards.sh の tt_trigger_log 以外に増えるのを落とす。
# 同じ GitHub Action が workflow 間で違う版に固定されるのを落とす。
# 版が割れていても workflow は動くので actionlint は緑のまま = 気づけない。
test-workflow-action-pins:
	@scripts/check_workflow_action_pins.sh

# 丸ごと skip なのに exit 0 で抜ける形を落とす (runner が [ok] と数え、assert が 1 本も
# 走っていないことが緑に埋もれる。tests/CLAUDE.md)。
# 正本は scripts/check_skip_exit_code.sh (なぜ危険か・例外マーカーはそこに書いてある)。
test-skip-exit-code:
	@scripts/check_skip_exit_code.sh

# 「✗ を出しても exit code に出ない」テストの棚卸し。正本は
# scripts/check_assert_reaches_exit.sh (脅威モデルと「検出しないと決めたもの」はそこ)。
# 🚨 test からは呼ばない (各テストを 3 回走らせるので所要時間が数倍になる。test-fresh と同じ扱いで
#    棚卸しのときに自分で叩く)。判定は 3 値で、判定不能を合格に丸めない。
# 🚨 **当面は赤いのが正常**。是正は 1 ファイルずつ進めるので、赤 = 自分が壊した ではない。
#    残っている母集合は issues/done/327-* とその follow-up に記録してある。
test-assert-reaches-exit:
	@scripts/check_assert_reaches_exit.sh

# 正本は scripts/check_trigger_log_writers.sh (なぜ危険か・例外マーカーはそこに書いてある)。
test-trigger-log-writers:
	@scripts/check_trigger_log_writers.sh

# 新しい Go プロジェクトが「CI レーン無し」で入るのを落とす。
# Makefile 側は wildcard で発見するが、CI の paths filter とプロジェクトの lint/test target は
# 手で用意するので、そこだけ穴が残っている。正本は scripts/check_go_project_lanes.sh。
test-go-project-lanes:
	@scripts/check_go_project_lanes.sh

# src/<module>/ の Go のテストが module の外を `..` で読むのに、その module の workflow の paths が覆っていない形を落とす。
# 読む形・検出しない形・例外の印は scripts/check_go_test_outside_refs.sh の冒頭。
test-go-test-outside-refs:
	@scripts/check_go_test_outside_refs.sh

# Bench の paths から、bench が読むファイルが漏れた形を落とす。見るもの・検出しない形は scripts/check_bench_paths.sh の --help。
test-bench-paths:
	@scripts/check_bench_paths.sh

# repo を走査するテスト (git ls-files・root への grep -r / find など) に、`# test-scope:` の宣言が無い形を落とす。
# 宣言が無いと、make test の選び方 (scripts/test_scope.py) がそのテストをどの変更でも選ばない。読む形・検出しない形は script の --help。
test-test-scope-decl:
	@scripts/check_test_scope_decl.sh

test-go-packages-index:
	@scripts/go_packages_index.sh --check

# heavy は 21 本 × ~16s (CI 実測) の直列で 5.6 分に育ったため並列実行する
# (av1ify/concat は tempdir 独立で並列安全。2026-07-20 に 338s → 数十秒へ)
test-discovered-heavy:
	@$(call run_tests_parallel,$(CI_HEAVY_TEST_DIRS))

# rest も test-discovered と同じ 2 腕 (並列 / 直列) で回す。heavy の除外は並列腕側で行う
# (SERIAL_TEST_DIRS と CI_HEAVY_TEST_DIRS は重ならないので直列腕は test-discovered と共用)。
test-discovered-rest:
	@+$(call run_test_arms,test-discovered-rest-parallel test-discovered-serial)

test-discovered-rest-parallel:
	@$(call run_tests_parallel,tests $(CI_HEAVY_PRUNE) $(SERIAL_PRUNE) $(SELF_PRUNE))

# CI の rest ジョブ入口 (test-runtime から test-discovered を rest に差し替えたもの)
test-runtime-rest:
	@+$(call run_all_targets,test-syntax test-discovered-rest test-bats)

# 以下の test-<領域> は人間の選択実行用の便宜フィルタ (test-dir の別名)。test-runtime の
# 実行経路は test-discovered に一本化されているため、新領域をここに足し忘れても死蔵は生まない。
test-nvim:
	@$(MAKE) test-dir DIR=tests/nvim

test-tmux:
	@$(MAKE) test-dir DIR=tests/tmux

# pro-con の e2e のうち 1 分以上かかるもの (画面の kill -9 から dispatcher が抜けるまで約 60 秒)。make test の自動収集
# (test_*.sh) から外してあり、CI では .github/workflows/src_pro-con.yml の e2e job が走らせる。一覧は tests/pro-con/README.md
test-pro-con-slow:
	@bash tests/pro-con/e2e_screen_killed.sh

test-setup:
	@$(MAKE) test-dir DIR=tests/setup

test-zshrc:
	@$(MAKE) test-dir DIR=tests/zshrc

# .bats も同じ規約で自動発見する (発見 0 件なら何もせず成功)。bats 未インストール環境では skip。
# 🚨 bats の stdin は /dev/null にする (while の stdin はテストの一覧。読むと後ろの .bats が黙って走らない。run_tests の注記と同じ)
test-bats:
	@if command -v bats >/dev/null 2>&1; then \
		fails=$$(mktemp); stubs=$$(mktemp -d) || exit 1; trap 'rm -rf "$$stubs"' EXIT; $(call record_interrupt_trap,rm -rf "$$stubs"); \
		$(call bare_bin_guard,$$stubs); \
		find tests -type f -name '*.bats' ! -name '*helper*' | sort | \
			while IFS= read -r t; do echo "[run] $$t"; rc=0; $(TEST_CHILD_ENV) bats "$$t" </dev/null || rc=$$?; \
				[ "$$rc" -eq 0 ] || echo "$$t" >> "$$fails"; $(call note_test_ran,$$rc,$$t); done; \
		$(call record_failed_tests,bats,$$fails); \
		if [ -s "$$fails" ]; then { echo ""; echo "✗ 失敗した bats:"; sed 's/^/  /' "$$fails"; } >&2; rm -f "$$fails"; exit 1; fi; \
		rm -f "$$fails"; \
	else \
		echo "bats not found, skipping bats tests"; \
	fi

test-syntax:
	@./scripts/check_syntax.zsh

# 1 行目の素実行は発見処理の失敗検知: $(shell) は discover script の exit code を捨てるため、
# recipe 側で一度実行して find の失敗 (ディレクトリ不在等) を顕在化する。
# CI (lint.yml) は shellcheck v0.11.0 をリリースバイナリで固定導入する = 手元の brew 0.11 と同版。
# 🚨 手元を上げたら lint.yml の SHELLCHECK_VERSION も同じ版へ上げること。版が離れると「手元 green /
# CI 赤」が復活する (実例 2026-07-25: apt の 0.9 系だけが `[ -n "$$x" ] && y || true` を SC2015 で落とした)。
test-shellcheck:
	@scripts/discover_shell_scripts.sh >/dev/null
	@shellcheck $(SHELLCHECK_FILES)

# zsh 固有構文で shellcheck できないスクリプトを zsh -n で構文チェックする。
# zsh 未インストール環境では skip (lint.yml は zsh を入れているので CI では走る)。
test-zsh-syntax:
	@if command -v zsh >/dev/null 2>&1; then \
		for file in $(ZSH_SYNTAX_FILES); do zsh -n "$$file" || exit 1; done; \
		echo "[zsh-syntax] $(words $(ZSH_SYNTAX_FILES)) ファイル OK"; \
	else \
		echo "[zsh-syntax] zsh not found; skipping"; \
	fi

test-yaml:
	@if command -v yamllint >/dev/null 2>&1; then \
		yamllint $(YAML_FILES); \
	else \
		echo "yamllint not found; falling back to ruby -ryaml syntax check"; \
		for file in $(YAML_FILES); do \
			ruby -ryaml -e "YAML.safe_load(File.read(ARGV.first))" "$$file" || exit 1; \
		done; \
	fi

test-json:
	@for file in $(JSON_FILES); do jq empty "$$file" || exit 1; done

# karabiner.json の意味レベルの lint。karabiner_cli の探し方・無いときの扱いは scripts/lint_karabiner.sh
test-karabiner:
	@scripts/lint_karabiner.sh

# workflow yml を actionlint で意味レベル lint する (test-yaml の yamllint は YAML 構文のみ。
# actionlint は ${{ }} 式の typo・不正キー・run: ブロックの shellcheck を検出する)。
# actionlint 未インストール環境では skip (lint.yml が公式バイナリを入れるので CI では走る)。
test-actionlint:
	@if command -v actionlint >/dev/null 2>&1; then \
		actionlint || exit 1; \
		echo "[actionlint] .github/workflows OK"; \
	else \
		echo "[actionlint] actionlint not found; skipping"; \
	fi

# _gitconfig の構文チェック。壊れた gitconfig は全 git コマンドを道連れにするため
# 専用ターゲットで守る (git config -f は parse エラーで非 0 を返す)。
test-gitconfig:
	@git config -f _gitconfig -l > /dev/null
	@echo "[gitconfig] _gitconfig OK"

# ruby 系設定ファイルの構文チェック (RUBY_SYNTAX_FILES) + _gemrc の YAML パース。
# ruby 未インストール環境では skip (lint.yml は ruby を入れているので CI では走る)。
test-ruby-syntax:
	@if command -v ruby >/dev/null 2>&1; then \
		for file in $(RUBY_SYNTAX_FILES); do ruby -c "$$file" > /dev/null || exit 1; done; \
		ruby -ryaml -e "YAML.safe_load(File.read('_gemrc'))" || exit 1; \
		echo "[ruby-syntax] $(words $(RUBY_SYNTAX_FILES)) ファイル + _gemrc OK"; \
	else \
		echo "[ruby-syntax] ruby not found; skipping"; \
	fi

# tests/ 配下のテストスクリプト lint。本体スクリプトの発見 (discover_shell_scripts.sh)
# が tests/ を対象外にしているのを補完する (shebang 機械分類なので例外リスト不要)。
# 方言判定・severity の理由はスクリプト冒頭コメントが正本
test-lint-tests:
	@./scripts/lint_test_scripts.sh

# 🚨 prerequisite に並べない。12 本の直列だと 1 本目の失敗で残りが
#   1 度も走らず、lint.yml は `make test-lint` の 1 ステップなので CI ログにも出ない。
#   **末尾の新設検査ほど隠れやすい** (実測: test-json を落とすと後続 7 本が未実行)。
#
# ここだけ run_all_targets ではなく並列版を使う (通しで 21.4 秒 → 8.3 秒。14 コア機、各 1 run)。
# 内訳は test-shellcheck 5.6s / test-lint-tests 5.4s / 残り 14 本が各 0.4〜2.1s で、
# 並べ替えでは詰まらない (最長の極が律速)。集約の契約 (全部走らせてから失敗をまとめる) と
# 出力順は並列版も保つ。
# 🚨 **他の run_all_targets 呼び出しへ広げないこと**。test-discovered / test-discovered-rest は
#   「並列腕 + 直列腕」を束ねており、直列腕は tmux サーバに触るので同時実行の安全性が未検証
#   (59f9e48c の分割の前提)。ここが並列でよいのは、互いに独立した静的検査だけだから。
test-lint:
	@+./scripts/verified_trees.sh run test-lint -- scripts/run_make_targets_parallel.sh test-shellcheck test-zsh-syntax test-lint-tests test-yaml test-json test-karabiner test-actionlint test-gitconfig test-ruby-syntax test-ci-group-deps test-ci-test-shards test-pipefail-grep-q test-handrolled-timeout test-test-sleeps test-var-multibyte test-exit-trap-finished test-comment-provenance test-instruction-budget test-cd-rc test-cdpath-capture test-trigger-log-writers test-skip-exit-code test-workflow-action-pins test-go-project-lanes test-go-test-outside-refs test-bench-paths test-test-scope-decl test-go-packages-index test-devtool-boundary test-skill-sparse-checkout

# Go プロジェクトの静的解析とテスト。実体は各ディレクトリの Makefile の lint / test
# ターゲットに閉じており、ここはそれへ委譲するだけ (ローカルのコミット前検証用。root の
# `make test-full` に test-go を含める = Go テストの漏れ防止)。CI ではプロジェクトごとの専用
# workflow (.github/workflows/src_*.yml、paths filter 付き) が同じ lint / test を回す。
# 各 src_*.yml は再利用 workflow _go-project.yml を呼ぶだけの薄い caller。
# どちらも Go 未インストール環境では skip する。Go プロジェクトを追加したら
# ①各プロジェクトに Makefile (lint/test) ②src_<project>.yml (caller) を作る、の 2 点セット。
#
# 🚨 対象は **`src/*/go.mod` の存在で発見する**。手で列挙すると、新しく src/foo を切ったときに
#   lint / test から**無音で外れる** (make は緑のまま通り「lint も test も通っている」と読める)。
#   この repo は他の全域で「登録なしで対象になる」を徹底しており (shellcheck は
#   scripts/discover_shell_scripts.sh の発見、テストは test-dir の自動発見)、Go だけ手動なのは
#   非対称だった。
# 🚨 発見 0 件は**失敗させる** (下の recipe のガード)。発見式のゲートが 0 件で緑になるのは
#   `_claude/rules/adversarial-review-own-safeguards.md` が禁じる false green そのもの。
GO_PROJECT_DIRS := $(patsubst %/,%,$(dir $(wildcard src/*/go.mod)))

# 一斉起動の前に std の -race 版を 1 プロセスで cache に入れる。go の build cache は
# プロセス間で「ビルド中」を共有しないので、冷えた cache では 22 プロセスが std をそれぞれコンパイルしていた
# (重複 942 回のうち 829 回が std)。std 以外の依存まで温めると温まった cache で毎回 20 秒かかるので std だけにする。
# 🚨 module の中で走らせる。root には go.mod が無く、GOTOOLCHAIN=auto で手元の go が go.mod の go 行より古いと
#   root と module で別のツールチェーンが選ばれ、温めた std が使われない。
# 失敗しても一斉起動は止めない (最適化であって判定ではない。同じ原因ならテスト側が落ちて理由を出す)。
# 🚨 `+` を付けない別のレシピ行に置く (test-go)。run_go_projects の行は `+` 付きで make -n でもシェルが走るので、
#   そこに入れると -n で本当にビルドする。-n の判定を MAKEFLAGS から組むのは make 3.81 の書式の揺れ
#   (上書きだけのとき `V=…` から始まる・長いオプションがあると ` --x -n -- …` になる) で外れるのでやらない。
#   go が無い・プロジェクトが 0 件のときは何もしない (その判定と失敗は run_go_projects が出す)。
define go_test_warm_std
if [ -z "$(firstword $(GO_PROJECT_DIRS))" ] || ! command -v go >/dev/null 2>&1; then exit 0; fi; \
warm_start=$$(date +%s); \
if (cd "$(firstword $(GO_PROJECT_DIRS))" && go build -race std); then \
	echo "[go-test] std の -race 版を温めた ($$(( $$(date +%s) - warm_start )) 秒)"; \
else \
	echo "[go-test] std の -race 版の事前ビルドに失敗 (rc=$$?)。そのまま一斉起動する" >&2; \
fi;
endef

# 🚨 **最初のプロジェクトの失敗で残りを隠さない**。全プロジェクトを回してから
#   失敗したディレクトリをまとめて返す (run_all_targets と同じ規律。CI は src_*.yml で
#   プロジェクト別に分かれているため無傷だったが、ローカルの方が弱い状態だった)。
# 🚨 go 未導入は skip して緑にする。0 件は上のガードで失敗させるので、
#   「発見が壊れた」と「go が無い」は別の結果として出る。
# test も lint も並列に回す (go の build cache は並行アクセスに対して自前でロックする)。
# 🚨 lint の並列は、合成した設定 (src/.golangci.yml + 各 .golangci.local.yml) の `run.allow-parallel-runners: true` が前提。
#   golangci-lint は既定で os.TempDir() のグローバル file lock を取り、別インスタンスが走っていると
#   "parallel golangci-lint is running" で落ちる。**1 プロジェクトでも設定が抜けると、そのプロジェクト
#   だけが他の起動タイミング次第で落ちる** (flaky に見える)。共通の塊 (src/.golangci.yml) が持ち、差分で上書きしない
#   (tests/selftest/test_golangci_parallel_runners.sh が漏れを検出する)。
# 出力はプロジェクトごとに一時ファイルへ隔離し、全部終わってから発見順に吐く (run_tests_parallel と
# 同じ理由: 並列で行が混ざると、どの失敗がどのプロジェクトか読めない)。rc ファイルが無い =
# サブシェルが結果を書く前に死んだ、なので失敗に数える (沈黙を緑にしない)。
define run_go_projects
if [ -z "$(strip $(GO_PROJECT_DIRS))" ]; then \
	echo "[go-$(1)] src/*/go.mod が 1 つも見つからない (発見の仕方が壊れている)" >&2; exit 1; \
fi; \
if ! command -v go >/dev/null 2>&1; then \
	echo "[go-$(1)] go not found; skipping"; exit 0; \
fi; \
outdir=$$(mktemp -d); i=0; \
for dir in $(GO_PROJECT_DIRS); do \
	i=$$((i + 1)); \
	( $(MAKE) -C $$dir $(1) >"$$outdir/$$i.out" 2>&1; echo $$? >"$$outdir/$$i.rc" ) & \
done; \
wait; \
failed=""; i=0; \
for dir in $(GO_PROJECT_DIRS); do \
	i=$$((i + 1)); \
	rc=$$(cat "$$outdir/$$i.rc" 2>/dev/null || echo 99); \
	echo "[go-$(1)] $$dir (rc=$$rc)"; cat "$$outdir/$$i.out"; \
	[ "$$rc" -eq 0 ] || failed="$$failed $$dir"; \
	$(if $(filter test,$(1)),[ "$$rc" -eq 0 ] || ./scripts/test_fail_ledger.sh go-names "$$dir" "$$outdir/$$i.out" >> "$$outdir/failed_tests";) \
done; \
$(if $(filter test,$(1)),$(call record_failed_tests,go,$$outdir/failed_tests);) \
rm -rf "$$outdir"; \
if [ -n "$$failed" ]; then \
	{ echo ""; echo "✗ [go-$(1)] 失敗したプロジェクト:$$failed"; } >&2; \
	exit 1; \
fi
endef

# production から到達できないシンボル (テストだけが呼んでいる関数) を検出する。
# golangci-lint の unused はテストも解析対象に含めるので、このクラスを構造的に見逃す。
#
# 🚨 **test-lint には入れない**。lint.yml は全 push で走るので、Go 解析を置くと非接触の push でも
# 毎回 staticcheck が動く (2026-07-17 に Go を lint.yml から分離したのと同じ理由)。
# CI では paths filter つきの .github/workflows/unused.yml が回す。
test-unused-excluding-tests:
	@./scripts/verified_trees.sh run test-unused-excluding-tests -- scripts/check_unused_excluding_tests.sh

# 1 つの Go の module の lint と test。make test が重いときの代わりの組 (make test-lint test-unused-excluding-tests test-dupscan-gate と、変えた module ごとの
# これ) の一部で、緑なら bin/land が照合する木を記録する。`make -C src/<m> lint test` を直に打つと記録しない
test-module:
	@[ -n "$(M)" ] && [ -f "$(M)/go.mod" ] || { echo "✗ M に Go の module の dir を渡す (例: make test-module M=src/glogx)" >&2; exit 1; }
	@+./scripts/verified_trees.sh run module:$(patsubst ./%,%,$(patsubst %/,%,$(M))) -- $(MAKE) --no-print-directory -C $(M) lint test

test-go-lint:
	@+$(call run_go_projects,lint)

test-go:
	@$(go_test_warm_std)
	@+$(call run_go_projects,test)

# src/ 配下の全プロジェクトを lint + test 一括で回す集約ターゲット (人間の選択実行用)。
# root の `make test-full` もこれを含む (test-lint + test-runtime + test-src)。src/ だけを触った後は、これ 1 発で
# CI (src_*.yml の lint / test 両 job) と揃う。各 src の lint は scripts/go_module_graph.sh (go mod tidy -diff / go list -m all) も回す。
# 🚨 ここも集約。prerequisite に並べると lint の失敗で test が走らない
test-src:
	@+$(call run_all_targets,test-go-lint test-unused-excluding-tests test-dupscan-gate test-go)

# src/ の Go に新しく入った写し (既にある関数と本体が同じ形の関数) を落とす。module ごとの make に置かない:
# module をまたいだ写し (非公開の helper を別 module へ写したもの) が数えられなくなる。寄せ方・意図した写しの許可は skill dupscan の 3・4 節。
# base は手元なら upstream との merge-base (detached の worktree は origin/HEAD)。CI は dupscan-gate.yml が -base を渡す
# 手元の実行は結果を 1 行の JSON で追記する (gate が止めた回数を数えるため)。CI は CI が立つので記録しない。
# 数え方: jq -s '[.[] | select(.failed)] | length' ~/.cache/dupscan-gate.jsonl (同じ変更の再実行も 1 回と数えるので「止まった実行の数」)。
DUPSCAN_GATE_RECORD ?= $(if $(CI),,$(HOME)/.cache/dupscan-gate.jsonl)
# 下限 12 節: 既定の 20 節では、946 で寄せた写し 12 組のうち書かれた時点で止められたのは 3 組 (12 節なら 9 組)。直近 130 commit で
# 雑音だけで止まった commit は 0。dupscan 自身の既定は Swift (DualNoteApp・obaket) で較正したので変えず、ここだけで下げる。
# DUPSCAN_GATE_FLAGS に入れない (CI が -base を渡すために上書きする)
DUPSCAN_GATE_MIN_NODES := -min-nodes 12 -min-closure-nodes 12

test-dupscan-gate:
	@+./scripts/verified_trees.sh run test-dupscan-gate -- $(MAKE) --no-print-directory test-dupscan-gate-run

# test-dupscan-gate の本体。bin/land の代わりの組に入るので、緑の記録は上の包みで書く
test-dupscan-gate-run:
	@$(if $(DUPSCAN_GATE_RECORD),mkdir -p $(dir $(DUPSCAN_GATE_RECORD)) &&) bin/dupscan gate $(if $(DUPSCAN_GATE_RECORD),-record $(DUPSCAN_GATE_RECORD)) $(DUPSCAN_GATE_MIN_NODES) $(DUPSCAN_GATE_FLAGS) src

