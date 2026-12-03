# 1153 (bug): glogx の doctor の一時領域タブが、読めなかった項目と数えなかった $TMPDIR を ✅ ok に畳む

起票日: 2026-12-03

## 概要

doctor の一時領域のタブ (`internal/doctorview/doctor_tmp.go`) は、数えられなかった分を合計から黙って外したまま
「✅ ok」を出しうる。1151 の深い監査 (doctorview と issues のエラー処理の読み手) で見つかった。

## 詳細

(a) 読めなかった項目: `tmpclean.countArea` (`src/tmpclean/count.go`) は読めない dir を `Unreadable` に数えて `SkipDir` する。
その dir の中の件数は `Total` に入らない (`Unreadable` は `de.Info()` に失敗したファイルも数えるが、そちらは `Total` に入っている)。glogx の src で `Unreadable` を読む箇所は 0 件 (2026-12-03 に `grep -rn Unreadable src/glogx`)。
保護された dir の下に大量のファイルがあっても、合計が閾値 (`tmpWarnTotal`) の手前なら見出しもタブ行も「✅ ok」になり、
`Y` の片付けのプロンプト (`tmpPrompt`) にも出ない。

(b) 数えなかった $TMPDIR: `tmpclean` の `resolveRoots` は、`TMPDIR` が空・`EvalSymlinks` の失敗・`/private/var/folders/*/*/T` の形でない、
・`realDir` の失敗 (dir でない・経路に symlink) のどれでも `Counts.Tmpdir` を nil にする (形の検査は `strictRoots` のときだけで、glogx が使う `prodDeps` は true)。glogx は `c.Tmpdir == nil` のとき $TMPDIR の行を出さず、合計 (`tmpBootTotal`) からも外す。
理由はどこにも出ない。`TMPDIR` を別の場所へ向けた環境では、起動時に消える本物の `T/` が数えられないまま ok になる。

根そのものが読めないときは `countArea` が err を返して「❓ 判定不能」になるので、黙って ok になるのは根の下の dir だけ。
本物の `$TMPDIR` で `Unreadable > 0` は普通に起きる: このマシンで `tmpclean count` は tmpdir の unreadable 59 件 (total 5248)、
session は 0 件 (2026-12-03 に `go run ./cmd/tmpclean count`)。macOS が保護する置き場の分で、読めない dir 自体は total に入る。
中に隠れた件数 (閾値を動かすほどか) は読めないので測れない。そのため読めなかった項目だけでは印を変えない (下の対応方針)。

1148 で直した「repo の tmp/ を数えられない理由」(`repoErr`) とは別の欄 (Session・Tmpdir 側)。

## 対応方針 (ユーザー決定 2026-12-03: 「理由の行 + $TMPDIR 抜けは ❓」)

- 読めなかった項目: 件数の行を足す (「読めなかった項目 N 件 (中身は合計に入っていません)」)。印は変えない
- $TMPDIR を数えなかった: 理由の行を足す (「$TMPDIR は数えていません: <理由>」)。合計が注意の閾値未満なら印を ❓ にする
  (数えた分だけで ✅ と言えないため)。閾値以上なら 🚨 / ⛔ のまま (数えた分だけで既に多い)
- Y でコピーするプロンプト (`tmpPrompt`) にも同じ文を入れる
- 理由は `tmpclean.Counts` に持たせる (`resolveRoots` が捨てていた理由を残す。JSON は omitempty)
- タブ行の印は 2 桁のまま (`no-mixed-width-columns-in-terminal-ui.md`)

## 状態 × 読み手

| 状態 | 見出しの印 | タブの印 | 行 | プロンプト |
|---|---|---|---|---|
| 全部数えた・読めない 0 | 閾値どおり | 閾値どおり | 今まで | 今まで |
| 読めない項目あり | 閾値どおり | 閾値どおり | 件数の行を足す | 件数を足す |
| $TMPDIR を数えず・合計 < 注意 | ❓ | ❓ | 理由の行 | 理由を足す |
| $TMPDIR を数えず・合計 ≥ 注意 | 🚨 / ⛔ | 🚨 / ⛔ | 理由の行 | 理由を足す |
| 数えられない (err) | ❓ 判定不能 | ❓ | 今まで | — |

## 関連ファイル

- `src/glogx/internal/doctorview/doctor_tmp.go` (`tmpSection` / `tmpTabSummary` / `tmpBootTotal` / `tmpPrompt`)
- `src/tmpclean/count.go` (`countArea` / `AreaCount.Unreadable`)、`src/tmpclean/roots.go` (`resolveRoots`)

## 進捗

- [x] `tmpclean` に数えなかった理由を持たせる (`Counts.TmpdirSkipped`。`resolveRoots` の理由は `tmpdirRoot` に寄せ、止める呼び出しと数えるだけの呼び出しで同じ文を使う。`bin/tmpclean count` も理由を出す)
- [x] `doctor_tmp.go` の行・印・プロンプト (`tmpMark` は合計でなく `Counts` を受ける。印の語は数えられないときと同じ「❓ 判定不能」)
- [x] 回帰テスト (`TestTmpSkippedTmpdirIsShown` / `TestTmpUnreadableIsShownButMarkKept` / `TestCountReportsWhyTmpdirSkipped`) と変異検証。次の 8 本の変異がどれも想定のテストで red (`mutate-verify`、2026-12-03):
  ❓ の分岐を消す / 理由の行を消す / プロンプトの理由を消す / 理由の無害化を外す / ❓ の分岐を閾値より前に置く /
  作業場所の読めなかった行を消す / プロンプトの読めなかった件数を消す / `count` で理由を渡さない
- [x] 敵対的レビュー (1152 と同じ run)。1153 で壊せたのは 1 件: repo の tmp/ の読めなかった件数が画面にだけ出てプロンプトに無かった → 直した (変異で red を確認)。
  壊せなかったもの: ❓ / 🚨 の分岐、理由の無害化、`resolveRoots` の止める経路の文言と rc、`tmpclean count` の出力に依存する skill / bin / tests は無い
