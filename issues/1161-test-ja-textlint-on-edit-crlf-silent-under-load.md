# 1161 (test): test_ja_textlint_on_edit.sh の CRLF の項目が CI の負荷で知らせを出さずに落ちた

起票日: 2026-12-04

## 概要

CI の Tests の run 47332407288 (commit faaac4d69、issues/ の移動だけの commit) で、`tests/claude/test_ja_textlint_on_edit.sh` の
「CRLF のファイルで複数行の Edit の指摘を知らせる」だけが `PostToolUse の知らせになっていない` (hook の stdout が空) で落ちた。
同じファイルのほかの項目は全部通った。前回の Tests の run (47311637808、commit 9bc9e61e7) は緑で、そこから faaac4d69 までの 9 commit は
src/serialrun・src/restartable・testwait の README・issues だけを変えた (`git diff --stat 9bc9e61e7 faaac4d69`。ja-textlint の hook とテストに触れていない。
push の run は先端でしか走らないので、間の commit に Tests の run は無い)。

同じファイルが負荷で知らせを出さずに落ちたのは 2 回目。issue 1107 の進捗に、run 45291097303 (rest の並列度 6) で
「`tests/claude/test_ja_textlint_on_edit.sh` (知らせが出る前に打ち切り)」がある。CRLF の項目に固有の失敗ではなく、
このファイルの項目は負荷で知らせが出ないことがある、と読む。

## 詳細

- テストは hook を本番の配線と同じ上限 (`HOOK_TIMEOUT`、settings.json の 15 秒) で起こし、rc≠0 か stderr があれば `HOOK-FAILED` を出す (`run`)。
  今回は `HOOK-FAILED` ではなく「知らせになっていない」なので、hook は rc=0・stderr 空・stdout 空で終わった
- hook (`_claude/hooks/ja-textlint-on-edit.sh`) は、行の範囲を出す jq を 3 秒、textlint を 10 秒の上限で `bin/runtimeout` で止め、止められたら何も出さずに終わる (ヘッダの「検出しない形」)。
  何も出さずに終わる経路は、上限で止められた場合のほかにもある: textlint が rc>1 で終わる (`[ "$rc" -le 1 ]` の外。時間切れの 124 も node の異常終了も)・
  範囲の jq が 3 秒で止まる (`|| exit 0`)・2 本目の jq の失敗 (`2>/dev/null`)・`mktemp` の失敗。どれも出力は同じ (空) で、テストの出力から区別できない。
  CRLF の行の位置の計算 (`nl`・`indices`) は純関数で、負荷で結果が変わる経路は無い
- このテストファイルの所要: 赤い run (rest2 の並列腕) で 149 秒、前回の緑の run で 105 秒、1107 の計測では 44 秒。緑のときでも所要が伸びている。
  1107 は rest を 2 つの腕に分けたが、分けた後でも負荷の余地がある
- ログの ✓ / ✗ の行は 0.2 秒の間に並んでいる (出力を最後にまとめて出す)。時刻から項目ごとの所要は読めない
- 仮説 (未確認): 並列腕の負荷で textlint か jq が上限に達し、hook が何も出さずに終わった。落ちたのが CRLF の項目だったのは、たまたまと見る
- CRLF の項目の失敗の記録は issues/ に無い (`CRLF のファイルで複数行` で grep して 0 件)

## 対応方針

- 原因を当て推量で直さない。次に落ちたときに、上の何も出さない経路のどれだったかを分けられる観測を先に足す。2 案:
  (a) テストの側で hook に環境変数を渡し、textlint の rc と範囲の jq の rc を、stderr ではない場所 (テストの一時 dir のファイル) に残させる。
      hook の「知らせだけで stderr を出さない」約束は崩さないが、本番の hook にテストのための口と書き込みの経路が増え、hook の冒頭の「検出しない形」にも節が要る
  (b) hook に触れず、テストの `run` で知らせが空のときだけ、同じ入力を `JA_TEXTLINT_NO_INSTALL=1 runtimeout 10 bin/ja-textlint -f json` で起こし直して rc と所要を出す。
      別の起動なので、落ちたときの負荷そのものは再現しない
- 観測を足した後は waiting で再発を待つ。上限での停止なら、テストの側の上限の扱い (止められたら判定不能にする等) を決める

## 関連ファイル

- `tests/claude/test_ja_textlint_on_edit.sh` (`run`・`expect_lines`・CRLF の項目)
- `_claude/hooks/ja-textlint-on-edit.sh` (上限の配分と、止められたら黙る作り)
- issue 1107 (CI の rest の腕が上限に近い。時間の上限を持つテストが負荷で落ちた例)

## 進捗

- [x] 上限での停止を区別できる観測を足す (2026-12-22、1220 と一緒に)。対応方針の 2 案とは別の形で、本番の hook が、検査を終えられなかったとき (範囲の jq・textlint・
      ja-writing lint の時間切れや異常終了) に段の名前・rc・所要を `~/.cache/claude-ja-lint.log` に 1 行残す (`_claude/hooks/lib/ja_lint.sh` の `ja_lint_warn`)。
      テストは記録の場所を `JA_LINT_LOG` で差し替え、知らせが空で落ちたときにその中身を出す。rc=124 なら上限での停止。記録が無いときは、依存やビルドが無い扱い (textlint の rc 3・ja-writing lint の rc 2) か、hook ごと殺されたかを疑う
- [ ] 再発を待つ
- 再発 (2026-12-22、手元の Mac の `make test`。src/pro-con と issues だけを変えた木): 「出現の多い 1 字の new_string でも上限の内に終わり、書いた行を知らせる」だけが
  同じ形 (rc=0・stderr 空・stdout 空) で落ちた。CI ではなく手元で、CRLF でない項目。並列の腕でのこのファイルの所要は 103 秒。
  その後に同じ木で単独で回すと 39 件すべて成功 (77 秒)。単独で回し始めたときの負荷の平均は 5 分で 27、15 分で 28 (落ちた瞬間の値は採っていない)。
  観測がまだ無いので、どの経路で空になったかは分からない
- 再発 (2026-12-22 の 2 回目、手元の Mac の `make test`。skill の md 1 行だけを変えた木): 「1000 行の new_string でも上限の内に終わり、知らせる」だけが、知らせが空で落ちた。
  並列の腕でのこのファイルの所要は 104 秒。同じ木で単独で 3 回回すと 3 回とも成功 (38〜42 秒。負荷の平均は 1 分で 20)。ほかのテストは全部成功
- 再発 (2026-12-22 の 3 回目、手元の Mac の `make test`。skill を 1 つ消した木): 「出現の多い 1 字の new_string でも上限の内に終わり、書いた行を知らせる」だけが、知らせが空で落ちた
  (同じ日の 1 回目と同じ項目)。並列の腕でのこのファイルの所要は 136 秒。同じ木で単独で 1 回回すと 39 件すべて成功。ほかのテストは全部成功
- 再発 (2026-12-22 の 4 回目、手元の Mac の `make test`。`bin/ci-log` とその文書・issues を変えた木): 「出現の多い 1 字の new_string でも上限の内に終わり、書いた行を知らせる」だけが、知らせが空で落ちた。
  並列の腕でのこのファイルの所要は 150 秒。同じ木で単独で回すと 39 件すべて成功 (51 秒。負荷の平均は 1 分で 8、15 分で 27)。ほかのテストは全部成功

## 反証レビュー (2026-12-04、sonnet 1 体)

採ったもの: 「直前の 3 つの commit の Tests は緑」は誤り (間の commit に run は無い。P1)・1107 の同型の失敗を書く (P1)・何も出さない経路は 2 つではない (P2)・
緑でも所要が伸びている (P2)・ログの時刻は項目の所要を表さない (P2)・hook に触れない観測の案 (P3)。
反証できなかった主張: hook の上限 (jq 3 秒・textlint 10 秒・hook 15 秒)・テストの `run` が rc=0・stderr 空・stdout 空のときにこの失敗文を出すこと・
ja-writing lint の段は空の原因にならないこと・CRLF に固有の非決定な原因が無いこと。
