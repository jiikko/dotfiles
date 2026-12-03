# atomicfile

途中の状態を残さないファイル書き込み (temp + rename) を 1 箇所に置く module。状態キャッシュ・設定・履歴・台帳・操作のログ・取得したファイルの書き込みに使う
(使う module は `scripts/go_module_consumers.sh atomicfile` で出す)。残骸の掃除は `IsTemp` で名前を判定する。制約は atomicfile.go の doc。

- 振る舞いのテストは消費者側にある (glogx の `internal/gitdata/cache_test.go` 等が temp の残骸と失敗経路を見る)
