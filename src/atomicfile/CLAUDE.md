# atomicfile

途中の状態を残さないファイル書き込み (temp + rename) を 1 関数に閉じた module。使い方・設計の正本は README.md と `atomicfile.go` のパッケージ doc / 関数 doc。

## 入口

- `Write(path string, data []byte, perm os.FileMode) error` — 状態キャッシュ・設定・履歴・台帳・操作のログの書き込みに使う (使う module は `scripts/go_module_consumers.sh atomicfile`)
- `IsTemp(name string) bool` — ファイル名が Write の temp の形か。残骸を掃除する側が名前の規則を写さずに判定する (呼んでいた slack-bbs を `src/archive/` へ移したので、今は呼び出しが無い)
- `Target(path string) string` — temp のパスを、書こうとしていたファイルのパスに戻す (error の文から乱数を外す。oplog が使う)

## ビルド・テスト

- `make -C src/atomicfile lint` / `test`
- 振る舞いのテスト (temp の残骸・失敗経路) は消費者側 (glogx の `internal/gitdata/cache_test.go` 等) にある。このパッケージ自体に `*_test.go` は無い
