# 1153 (bug): glogx の doctor の一時領域タブが、読めなかった項目と数えなかった $TMPDIR を ✅ ok に畳む

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

doctor の「一時領域」タブは、数えられなかったもの (読めなかった項目・数えなかった $TMPDIR) を画面に出さず、
数えた分だけの合計で ✅ ok を出す。1151 の深い監査で見つかり、workflow の反証 (opus) で次の訂正が入った上で残った。

## 詳細

- 読めなかった項目: `src/tmpclean/count.go` の `countArea` は `AreaCount.Unreadable` を数えるが、`doctor_tmp.go` はこの値を読まない
  - 反証の訂正: 読めない dir 自体は `Total` に数えられ、抜けるのはその中身だけ。`Unreadable > 0` は普通の状態で、
    このマシンでは macOS が保護している `TemporaryItems` などで 59 件 (2026-12-03)。なので、これだけで印を変えるのは誤り
- 数えなかった $TMPDIR: `resolveRoots(needTmpdir=false)` は、TMPDIR が空・実パスにできない・形が違う・使えないときに
  理由を捨てて `Tmpdir=nil` を返す。`doctor_tmp.go` はその行と合計への寄与を落とし、`tmpMark` / `tmpTabSummary` は ✅ ok を出す
  - `bin/tmpclean count` (`cli.go` の `runCount`) は既に「tmpdir: (TMPDIR が無い・形が違うので数えない)」と `unreadable` を出している。
    doctor だけが黙っていた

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

## 進捗

- [x] `tmpclean` に数えなかった理由を持たせる (`Counts.TmpdirSkipped`。`resolveRoots` の理由は `tmpdirRoot` に寄せ、止める呼び出しと数えるだけの呼び出しで同じ文を使う。`bin/tmpclean count` も理由を出す)
- [x] `doctor_tmp.go` の行・印・プロンプト (`tmpMark` は合計でなく `Counts` を受ける。印の語は数えられないときと同じ「❓ 判定不能」)
- [x] 回帰テスト (`TestTmpSkippedTmpdirIsShown` / `TestTmpUnreadableIsShownButMarkKept` / `TestCountReportsWhyTmpdirSkipped`) と変異検証。次の 8 本の変異がどれも想定のテストで red (`mutate-verify`、2026-12-03):
  ❓ の分岐を消す / 理由の行を消す / プロンプトの理由を消す / 理由の無害化を外す / ❓ の分岐を閾値より前に置く /
  作業場所の読めなかった行を消す / プロンプトの読めなかった件数を消す / `count` で理由を渡さない
- [x] 敵対的レビュー (1152 と同じ run)。1153 で壊せたのは 1 件: repo の tmp/ の読めなかった件数が画面にだけ出てプロンプトに無かった → 直した (変異で red を確認)。
  壊せなかったもの: ❓ / 🚨 の分岐、理由の無害化、`resolveRoots` の止める経路の文言と rc、`tmpclean count` の出力に依存する skill / bin / tests は無い
