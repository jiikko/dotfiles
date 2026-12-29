# pro-con (Go) の静的解析とテスト。root Makefile の test-go-lint / test-go と CI
# (.github/workflows/src_pro-con.yml) から `make -C src/pro-con lint|test` として呼ばれる
# 自己完結ターゲット。golangci-lint はインストール不要で、scripts/golangci_lint.sh が版を固定して一度だけビルドし起動する。
# バージョンは src/.golangci.yml (version: "2") と整合させること。
GOLANGCI_LINT_VERSION := v2.15.0

.PHONY: lint test test-real-lockman

lint:
	../../scripts/go_module_graph.sh
	../../scripts/golangci_lint.sh $(GOLANGCI_LINT_VERSION) run ./...

test:
	go test -race ./...
	$(MAKE) test-real-lockman

# 本物の lockman を起こすテストは、前回の結果を使わずに回し直す。lockman は別の module なので、そちらだけを変えても上の go test は前回の緑を返す。
# 🚨 走ったことを出力で確かめる: テストを改名すると -run が何にも当たらず `ok ... [no tests to run]` rc=0 の緑になる
test-real-lockman:
	@out=$$(go test -race -count=1 -v -run '^TestRealLockman' ./dispatcher 2>&1); rc=$$?; printf '%s\n' "$$out"; \
	[ $$rc -eq 0 ] || exit $$rc; \
	case "$$out" in *'--- PASS: TestRealLockman'*) ;; \
	*) echo "test-real-lockman: TestRealLockman で始まるテストが走っていない (改名で -run が空振りした)" >&2; exit 1 ;; esac
