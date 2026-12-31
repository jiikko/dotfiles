# 開発中のアプリの build と再起動 (restartable-run)

`restartable-run` は restartable (アプリを build して起動し、端末の R で止めて build し直して起動し直すループ) を、決めたバージョンで入れてから起こす。
既定版はこの道具が持つ。特定の版が必要な呼び出しだけ、固定の Go module 版を `--version` で選べる。

```
restartable-run --bin-dir <dir> [--version <Go module 版>] [--] [restartable の引数…]
```

- `--version` を省略した場合は従来の `<dir>/restartable` と `<dir>/restartable.version` を使う。印が無い・版が違うときだけ既定版を `go install` する (印は書き終わってから置き換える)
- `--version` を明示した場合は、Go が解決する完全指定の版 (正式版・プレリリース版・pseudo-version) ごとに `<dir>/restartable-versions/<版>/` に実行ファイルと印を置く。保存先では大文字の直前に `!` を付ける (例 `v1.2.3-RC.1` → `v1.2.3-!R!C.1`)。指定するタグは変えない。ブランチ名、`latest`、版の前方一致は指定できない。インストール時は完成品の Go module と版が指定と一致することを確認する。既定版や別の版のキャッシュは変更しない。同じ版の初回インストールが重なった場合は重複してビルドすることはあるが、完成品だけを公開する
- 実行ファイルの場所にディレクトリなどの通常ファイル以外がある場合は、上書きもインストールもせず rc 1 で終了する。
- go が無いとき・`go install` が落ちたときは、restartable を起こさずに rc 1
- `<dir>` は呼び口が決める (普段は repo の `tmp/bin`)。外から `status` / `restart` する道具は同じ `--bin-dir` と `--version` の組で呼ぶか、上記の対応する実行ファイルを直接叩く
- 既定版を上げるときは道具の中の pseudo-version を更新する。呼び出し固有の版を上げるときは、その呼び出し側の `--version` だけを更新する。どちらも GitHub 上で解決・インストールを確認できた固定版を使う

## 呼び出し例

呼び口 (`bin/dev-fg-loop`) は、build・停止・起動のコマンドを restartable の引数として渡す。

```bash
#!/usr/bin/env bash
set -uo pipefail
unset CDPATH

root_dir="$(cd "$(dirname "$0")/.." && pwd)"
devtool_run="${DEVTOOL_DOTFILES_ROOT:-$HOME/dotfiles}/bin/devtool-run"
[[ -x "$devtool_run" ]] || { echo "dev-fg-loop: dotfiles の bin/devtool-run が無い: $devtool_run" >&2; exit 1; }
printf -v root_q '%q' "$root_dir"

cd "$root_dir"
# restartable は build / stop-cmd / 起動するコマンドに環境を引き継ぐ。親の make の再帰フラグだけを外す
unset MAKEFLAGS MFLAGS MAKEOVERRIDES MAKELEVEL
exec "$BASH" "$devtool_run" restartable-run --bin-dir "$root_dir/tmp/bin" -- \
  --build "make -C $root_q --no-print-directory build" \
  --stop-cmd "exec $root_q/bin/launch-app --quit" \
  -- "$root_dir/bin/launch-app"
```

```make
.PHONY: dev-fg-loop
dev-fg-loop:
	bin/dev-fg-loop
```

- build が失敗したら restartable は古いアプリを起動せずに待つ。直してから R で起動し直す
- 停止のコマンド (`--stop-cmd`) は、アプリの通常の終了 (保存などの後処理を通る) を求める形にする。強制終了だけにすると後処理を飛ばす
- `--build`・`--stop-cmd` はシェルの文字列として実行されるので、パスは `%q` で引用する。最後の `--` の後ろ (起動するコマンド) は引数の並びのまま渡る
- 渡せる引数 (`--ready-cmd`・`--pull-cmd`・`--id-env` など) は restartable の `--help`
