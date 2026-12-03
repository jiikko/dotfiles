# 1148 (research): glogx の全観点の監査 (2026-12-03。直接実行) — 全数勘定と、直さないと決めたもの

起票日: 2026-12-03

## 概要

`all-audit-on-diy` を `src/glogx` に回す。前回の全体監査 [844](done/844-research-glogx-whole-audit-2026-10-19.md) の対応 commit `6da3febc3` 以降の差分を重点にする (issues viewer は [1026](done/1026-research-glogx-issues-viewer-audit-2026-11-04.md) の後の差分だけ)。

## 走査した母集合

- `git ls-files src/glogx`: 314 ファイル (うち .go 285、非テストの .go 111・全 .go で 75,280 行)
- 差分: `git diff 6da3febc3..HEAD -- src/glogx` で 196 ファイル +11,332 / −5,906。大半は tui.go を browse_*.go へ分けた移設 (issue 971。c38cbae84・a67627221。実装レビューを通っている)。
  844 以降に src/glogx の非テストを触った commit は 66 本 (issues viewer を除く)。commit message に敵対的レビューか変異の記録が無いものを読み、記録があるものは差分の要所 (終了の経路・後始末・外部入力) だけを読んだ
- **監査を通っていない新しい挙動として全部読んだもの**: doctor の一時領域タブ (`internal/doctorview/doctor_tmp.go` 全体)、規約外の issue の警告 (`issues/conformance.go` 全体。3 回の修正 commit あり)、
  scratch の prefix の後の `t` (`external_commands.go` の `loadScratchClient` 〜 `runTmuxDetachClient`・`browse_keys.go` の `handleKey`・`main.go` の `detachScratchOnExit`)、
  「ビルド中」トーストの解放 (`browse_lifecycle.go` の `releaseAutobuildToast`)、全部 done の epic の表示 (50c816e9b の `issues/parse.go`)
- 機械の検査 (`cece7d9c7`): `make lint` 0 issues / `go test -race -count=1 ./...` rc=0 (ok 18 package) / `deadcode ./...` の本番の報告は 844 で受容済みの 3 件だけ /
  `go mod tidy -diff` 差分なし / `dupscan gate -base 6da3febc3 -min-nodes 12 src/glogx` 新しい重複なし (変わった単位 342)。
  素の `go vet ./...` は消えた worktree のパスを指す cgo のキャッシュで落ちる (887 と同じ形。887 の修正は `scripts/golangci_lint.sh` の経路だけで、glogx の外の話なので発見に数えない)

## 観点ごとの結果

| 観点 | 結果 | 攻めた所・報告しなかった理由 |
|---|---|---|
| error-handling | 1 (直した) | doctor の一時領域タブで repo の `tmp/` を数えられない (根を読めない) と、行ごと消えて repo の外と見分けがつかなかった → 行と `Y` のプロンプトに理由を出す。`UnpushedSHAs` が失敗すると nil を返し「all pushed ✓」になる形は 844 から残る**未確認リスク**: rev-list は ctx も timeout も持たず、同じ revs で git log が成功した後に rev-list だけが落ちる入力を作れなかった (再提起するなら、git log は通り rev-list が落ちる repo の状態を添える) |
| ux | 1 (直した) | 一時領域の件数を万の小数で四捨五入していたので、99,999 件が「10万件 ✅ ok」になり、直下の「(注意 10万 / 多い 30万)」と食い違った → 切り捨て |
| concurrency / resource-leaks | 0 | scratch の `t`: 終了は `handleQuitKey` を通るので、自己更新・push / pull・doctor の削除のガードを素通りしない (push 中は 1 回目で武装だけし detach を予約しない)。detach は後始末の defer の最後に打つ。`@glogx_client` の読みと消しの間の 2 端末の窓は doc に書いてある。「ビルド中」トーストは Update の出口で毎回解放を判定し、失敗・期限切れ・「後で」で外れる (K3 なし)。新しい外部プロセスは `subproc.CommandContext` + timeout |
| security | 0 | conformance の指示文はシェルのコマンドを埋め込まない (doc に理由)。H1 は `termsafe.PlainLine` を通る。scratch のクライアント名は `tmux detach-client -t` の引数で、シェルを通らない。doctor の画面記憶のタブは範囲外を畳み、Docker の無い環境の Docker タブは `tabVisible` で外れる |
| dead-code | 0 | 本番の報告は `FullScreenID.String`・`appZoom.start`・`issues.BytesReadForTest` (844 で受容済み) だけ。残りはテストの fixture / helper の package |
| duplication / test-helpers | 0 | dupscan gate で新しい重複なし。conformance の期限の正規表現が hook と別に書かれているのは、hook (shell) の判定に合わせる理由が doc にある |
| dependency | 0 | `go mod tidy -diff` 差分なし |
| ci | 0 | `src_glogx.yml` の paths は go.mod の replace 14 本を全部覆う (ctxwait・testwait・tmpclean を含む)。go test は `-v` 無しなので skip は log に出ず、数えられない (844 の 842 A7 で扱った範囲) |
| false-green | 0 | 844 以降の新しいテストは commit message に変異の記録がある。今回足したテストも変異 2 本で red を確認 |
| lint-from-done | 0 | 844 以降に done になった glogx に触れる bug / ux は 21 件。glogx 本体のものは 834〜840 (844 で lint・テストに落とした) だけで、残りは treefiler・mac-lan-manager・diskdoctor・dupscan・道具の話 |
| design / responsibility / polymorphism / leaky-abstraction / encapsulation / entry-parity / ui-components / performance / test-cleanup / broken-code / general | 0 | 構造の変化は 971 の分割 (責務ごとのファイル。状態は tui.go の型 1 つのまま) で、`structure_ratchet_test.go` が一覧を検査する。終了の入口 (q / Esc / Ctrl-G / Ctrl-C / nvim の Ctrl-G / scratch の `t`) は全部 `handleQuitKey` を通る (entry-parity の N2 なし)。conformance の判定は本文を開いたときに 1 回だけ (`Body.facts` にキャッシュ) |

全数: 直した 2 (error-handling 1・ux 1)、起票 0、未確認 1 (`UnpushedSHAs`。844 から継続)。

## 深く読んでいない範囲

- 敵対的レビューか変異の記録がある commit (H の横断・nvim の Ctrl-G・F のタイルの復元・L の案内・tickchain・anim.Slide など) は要所だけ
- 971 の移設の差分そのもの (実装レビュー 1528cd52c を通っている)

## 対応

- `fix(glogx): doctor の一時領域タブで、repo の tmp/ を数えられない理由を出し、件数を閾値の手前で切り捨てる` (変異 2 本で red。表示だけなので敵対的レビューは省いた)

## 進捗

- 2026-12-03: 監査・対応。残課題なし
