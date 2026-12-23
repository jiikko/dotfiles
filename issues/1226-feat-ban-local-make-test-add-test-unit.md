# 1226 (feat): 手元の make test を hook で止め、変えたファイルに対応するテストだけを回す make test-unit を足す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-23〜）

起票日: 2026-12-23

## 概要

1 ファイルの更新でも `make test` が関係の薄いテストまで回す。CI 以外では `make test` を禁止し、対応するテストだけを回す `make test-unit PATHS=<ファイル>` を使う (ユーザー決定 2026-12-23)。
Go のバージョンや共通の部品のような横断的な変更のときだけ `make test` を通す。
