# 1165 (test): master の木で make test の 4 本 (ja-textlint・ja-writing の hook・pro-con の e2e・tmux の agent panel) が赤い

起票日: 2026-12-05

## 概要

2026-12-05 に origin/master (79f5ee23e の 2 つ後) を detached の worktree に出し、次の 5 本を `bash <テスト>` で回すと全部 rc=1 だった (issue 1164 の land の前の比較。1164 の変更とは無関係)。

- `tests/bin/test_ja_textlint.sh`・`tests/claude/test_ja_textlint_on_edit.sh`: `ja-textlint: textlint が入っていない (JA_TEXTLINT_NO_INSTALL なので入れない)` / ja-writing の知らせが空
- `tests/claude/test_ja_writing_hook.sh`: 「3 回ビルドしても、ビルドしない形で ja-writing を起こせない」
- `tests/pro-con/test_e2e_screen_relay.sh`: `--json` の出力の前に `pro-con: building... (go=go1.26.0 / go.mod=1.25.0 / sdk=MacOSX27.2.sdk)` が混ざり jq が読めない
- `tests/tmux/test_agent_panel.sh`: follow の取り残し lock の回収・toggle off の孤児の掃討・save-hide が失敗

`src/restartable` の `TestControlDisconnectAfterCommitContinuesRestart` の赤は issue 1158 の既知の flaky。

## 対応方針

未着手。原因 (このマシンの環境か、master の退行か) を 1 本ずつ切り分ける。

同じ日の CI の Tests (6bdffca73、run 47517131969) は success なので、このマシンの環境 (textlint が入っていない・go の toolchain の差など) に由来する見込み (未確認)。

## 決着

2026-12-17 に origin/master (0b9e65a09) を detached の worktree に出し、概要の 5 本を `bash <テスト>` で回すと全部 rc=0 だった。ログに skip の行は無く、どれも実際に走った。

- `tests/bin/test_ja_textlint.sh`: `OK: ja-textlint`
- `tests/claude/test_ja_textlint_on_edit.sh`: ok=39 fail=0
- `tests/claude/test_ja_writing_hook.sh`: ok=3 fail=0
- `tests/pro-con/test_e2e_screen_relay.sh`: 3 項目とも ✓
- `tests/tmux/test_agent_panel.sh`: `all ok`

ja-textlint と ja-writing の hook の 3 本は、issue 1168 (textlint を 16.1.4 に上げ、hook の行の数え方を合わせた) の後で通るようになった見込み。このマシンには今 textlint が入っている (`~/.nodenv/shims/textlint`)。pro-con の e2e と tmux の agent panel の赤がどの変更で消えたかは切り分けていない (未確認)。どちらかが再び赤くなったら、この issue を open に戻して切り分けから始める。`src/restartable` の flaky は issue 1158 の担当で、ここでは回していない。

→ 1193 で原因が分かった: ja-writing の 3 本の赤 (「3 回ビルドしても…」) と pro-con の「building...」の混入は、LANG と LC_COLLATE が空の環境で go_autobuild の指紋の並びが経路ごとに変わり、ビルドした直後でも「古い」と判定されていたため。12-17 の緑は LANG のある環境だったと見られる (未確認)。1193 で指紋の並びをバイト順に固定した。
