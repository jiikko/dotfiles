# 1153 (bug): glogx の doctor の一時領域タブが、読めなかった項目と数えなかった $TMPDIR を ✅ ok に畳む

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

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
本物の `$TMPDIR` で `Unreadable > 0` になり、閾値を動かすほどの件数が隠れることがあるかは未実測。

1148 で直した「repo の tmp/ を数えられない理由」(`repoErr`) とは別の欄 (Session・Tmpdir 側)。

## 対応方針 (見た目はユーザーが決める)

候補:

1. 行に「読めない N 件は数えていない」を黄色で添え、`Unreadable > 0` なら合計の印を「✅ ok」でなく「❓」にする。$TMPDIR を数えなかったら行を残して「数えていない (理由)」と出す
2. 印は変えず、行の注記だけ足す (合計は下限だと読める形にする)

どちらでも、`tmpclean.Counts` に $TMPDIR を外した理由を持たせる変更が要る (今は nil だけで理由を持たない)。

## 関連ファイル

- `src/glogx/internal/doctorview/doctor_tmp.go` (`tmpSection` / `tmpTabSummary` / `tmpBootTotal` / `tmpPrompt`)
- `src/tmpclean/count.go` (`countArea` / `AreaCount.Unreadable`)、`src/tmpclean/roots.go` (`resolveRoots`)

## 進捗

- [ ] 見た目の候補をユーザーに選んでもらう
- [ ] Unreadable と $TMPDIR を外した場合のテストを書いて red を見る
