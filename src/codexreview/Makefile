# codexreview (Go) の静的解析とテスト。root Makefile の test-go-lint / test-go と CI
# (.github/workflows/src_codexreview.yml) から `make -C src/codexreview lint|test` として呼ばれる
# 自己完結ターゲット。golangci-lint はインストール不要で、scripts/golangci_lint.sh がバージョンを固定して一度だけビルドし起動する。
# バージョンは src/.golangci.yml (version: "2") と整合させること。
GOLANGCI_LINT_VERSION := v2.15.0

# Go 1.26.0〜1.26.4 の macOS では、-race を付けたプログラムが fork した子が、exec の前に落ちるか止まることがある (golang/go#79804。1.26.5 で直った)。
# ここのテストは子プロセスを千回ほど起こすので、そのまま回すと数回に 1 回は赤くなるか止まる。直ったバージョン (CI は 1.26 の最新) では付ける。
RACE_BROKEN_GO := go1.26 go1.26.0 go1.26.1 go1.26.2 go1.26.3 go1.26.4

.PHONY: lint test

lint:
	../../scripts/go_module_graph.sh
	../../scripts/golangci_lint.sh $(GOLANGCI_LINT_VERSION) run ./...

# -count=1 を外さない。review のテストは、別の module (src/runtimeout) の実行ファイルをビルドして起こす。runtimeout だけを変えても go test は気づかず、前回の緑を返す
test:
	@v="$$(go env GOVERSION)"; case " $(RACE_BROKEN_GO) " in \
	*" $$v "*) echo "codexreview: $$v は -race つきの fork で子が落ちるので、-race なしで回す (golang/go#79804)"; set -x; go test -count=1 ./... ;; \
	*) set -x; go test -race -count=1 ./... ;; \
	esac
