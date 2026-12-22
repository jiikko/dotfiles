# 1214 (bug): Karabiner Lint が CI で赤いまま。`make test-karabiner` は設定に誤りがあっても成功する

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

ユーザー指示 2026-12-22 (Karabiner Lint の赤を issue にして直す)。調べると不具合が 2 つあった。

1. CI の Karabiner Lint が 2026-12-14 から赤い (最後の成功は 12-06)。`karabiner_cli not found` で止まり、`karabiner.json` を検査していない
2. `make test-karabiner` は、`karabiner_cli` が誤りを見つけても rc=0 で終わる。CI が緑だった間も、誤りを止められなかった

## 原因

1. Karabiner-Elements 17.0.0 (2026-11-27) で `karabiner_cli` が `/Library/Application Support/org.pqrs/Karabiner-Elements/bin/` から
   `/Applications/Karabiner-Elements.app/Contents/Helpers/` へ移った (upstream の NEWS.md の Breaking Changes)。CI は最新の cask を入れるので 17.0.0 になる。
   古い場所を `Makefile` と `.github/workflows/karabiner.yml` が別々に書いている。手元は 16.3.0 で古い場所にあるので動くが、17 に上げると「not found; skipping」で緑のまま検査しなくなる
2. recipe が `karabiner_cli …; rm -f …` の形で、`rm` の rc で終わる。知らないキーを入れた `karabiner.json` で確かめた (cli は rc=1、make は rc=0)

## 対応方針

- 検査を `scripts/lint_karabiner.sh` に移し、新しい場所・古い場所の順に探す。cli の rc で終わる
- CI は「見つからなければ失敗」の指定で同じ script を呼び、置き場を workflow に書かない
- テスト: 誤りで赤・両方の置き場・見つからないときの 2 通り

## 進捗

- [ ] script・Makefile・workflow・テスト
- [ ] CI の Karabiner Lint が緑
