# safefs

ファイルを動かす・作る操作のうち「上書きしない」「経路を差し替えられない」を守る部品を 1 か所に置く module (macOS 専用)。
削除エンジンのゴミ箱への移動・ファイラーの新規作成と名前の変更・一時領域の掃除に使う (使う module は `scripts/go_module_consumers.sh safefs` で出す)。

- `TrashMove` — ゴミ箱へ移す (renameatx_np の RENAME_EXCL・同名は Finder と同じく拡張子の前に番号を足す (`foo 2.txt`)・別ボリュームは断る・fd で掴んで (dev, ino) を照合・中に何かがマウントされているフォルダは断る)
- `RefuseMountInside` — フォルダの中に何かがマウントされていれば、その場所と外し方を返して断る。フォルダを丸ごと消す・動かす処理が、その直前に呼ぶ (`TrashMove` は中で呼ぶ)
- `RemoveEmptyDir` — 空か、空のファイル 1 つ (`keep`) だけを含むフォルダを消す (fd で照合・最後の rmdir は空でなければ kernel が断る。戻せないが失うのは空のものだけ)。tmpclean の sweep が使う
- `Rename` / `Create` — 同じフォルダの中での名前の変更と作成 (上書きしない)。`ValidName` が `/` `..` などを断る
- どの操作も呼び出し側の `Guard` を syscall の直前に通す。テストは `safefs/sandbox` で一時ディレクトリの外を実行前に拒否する
  (doctor は自前の 4 段構え = `src/doctor/disk/main_test.go`)
