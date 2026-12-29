# 1190 (test): tmux agent panel の取り残し lock テストが共有 fixture を先に消す

起票日: 2026-12-19

## 概要
agent panel の取り残し lock を検査するテストで、ダミーの子を起動直後に終了させると、テストが使っている一時ディレクトリと tmux stub が途中で消える。以降の検査にも連鎖して、dotfiles の `make test` が失敗する。問題はテストの fixture にあり、実際の tmux のロック処理が障害を起こした証拠ではない。

## 詳細
- 対象: master `f2f8710f56a8c5dd579394fd266da07b6cca13ef`、[テスト本体](../../tests/tmux/test_agent_panel.sh) の一時ディレクトリの準備と取り残し lock のケース（18–20行、186行）。
- macOS 標準の Bash 3.2 と Homebrew Bash 5.3、`TERM=xterm-256color` で該当テストが失敗。監査スキルを変更していない master の展開物でも再現した。発生率は未計測。
- シェルトレース上、子をバックグラウンドで起動して直ちに `kill` すると、`sleep` へ移る前の子が継承した `EXIT` で `cleanup` を呼ぶ。その後も親のテストは続くが、stub が消え、`follow (取り残し lock)` が失敗し、以降も `error connecting to stub` となる。
- 別件の PTY ベルテストは端末設定を `TERM=xterm-256color` にして通った。このテストは同じ設定で失敗し、PTY ベルの失敗とは切り分けた。[restartable の時間切れ](../waiting/1158-test-restartable-control-disconnect-flaky-on-ci.md)も対象外。

## 対応方針
取り残し lock に書く PID は [共通 fixture](../../tests/tmux/lib/stub_env.sh) の `tt_free_pid` で、子を起動・終了せずに得る。運用スクリプト、ロック回収条件、テストが見る生きた owner と死んだ owner の違いは変えない。

## 進捗・完了条件
- [x] 変更前の master で再現し、子の終了から fixture が消えるまでをトレースした。
- [x] 「test(tmux): agent panel の取り残し lock fixture に共通の未使用 PID を使う」でテストのみを変更。
  macOS で `TERM=xterm-256color make test-dir DIR=tests/tmux/test_agent_panel.sh` を10回連続で通し、専用 TMPDIR に残留ファイルがないことも確認した。
- [x] 隔離コピーで取り残し lock の回収を省略した負対照は、追従／解放の2判定で失敗した（runner rc=2、stub は正常）。
- [x] 最終ツリーの `make test` を実行し、対象テストと分けて結果を記録する。
  - 手元の `make test` の代わりに、全部のテストを回す CI の結果で確かめた (2026-12-29)。master の `2c87cb981` の Tests (run 52336455654) は 4 ジョブ (heavy・self・rest・rest2) とも success
  - 対象テスト: 同じ run の rest のログに `test_agent_panel: all ok`

## 決着 (2026-12-29)

`tests/tmux/test_agent_panel.sh` の取り残し lock は、今も `tt_free_pid` で得た PID を使っている (`tests/tmux/lib/stub_env.sh`)。残りは無い。
