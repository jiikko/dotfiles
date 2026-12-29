# proctree

プロセスの子孫を集めて止め、ps と lsof の出力を読む共有 module (Go のライブラリ。CLI は持たない)。

```go
proctree.Target{Root: cmd.Process.Pid, Group: true}.Stop(5 * time.Second)
```

- 集めるのは、`Root` のプロセスグループの全員 (`Group` が true のとき) と、`Root` から ppid でたどれる子孫。
  `setsid` / `setpgid` でグループを抜けた子 (puppeteer が detached で起こす Chrome など) も、親が生きていれば木でたどれる
- 凍らせて (SIGSTOP) 集め直してから TERM → CONT → 猶予 → KILL。止め終えるまで返らない
- `Group` が false (根が呼び出し元のグループに居る) のときは、グループ宛てに撃たない (呼び出し元ごと止めるため)
- `Forward(sig)` は凍らせずにそのまま伝える (子に後始末の機会を渡す)

止められないもの: 止める前に親を離れて init の子になり、かつグループも抜けたもの (daemon 化した子・`tmux -L` のサーバ等)。

使う module は `scripts/go_module_consumers.sh proctree` で出す。

## ps と lsof の出力の読み取り

- `ParseEtime`: ps の `etime` (`[[dd-]hh:]mm:ss`) を時間にする (macOS の ps には秒で返す `etimes` が無い)
- `PSLocale`・`UnescapeLsofName`: ps と lsof の行を path や名前と比べるときに通す。locale の設定が無い環境では、どちらも日本語の字を書き換えて返すので、
  そのまま比べると動いているもの・開かれているものを見落とす。ps は `/usr/bin/env` で `PSLocale` を渡して起こし、lsof は返った名前を `UnescapeLsofName` で戻す
- `localetest` (同じ module の package): その読み取りを、locale の設定が違う 3 つの環境と本物の ps・lsof で試すテストの道具。テストからだけ import する

## `childrun` (同じ module の package)

子を 1 本起こして待つ道具 (runtimeout・serialrun) の共通部。写しを 2 つの module に持つと片方だけ直る (QUIT の死に直しで実際に起きた) ので、ここに 1 つだけ置く。

- `ParseSeconds`: 秒の引数 (小数可・0 以上)。0 より大きいのに 1ns 未満になる値は 1ns に切り上げる (0 は「上限なし」に使われるので)
- `StartErrorRC` / `WaitStatus`: 起動の失敗と子の終わり方をシェルと同じ rc に (127 見つからない / 126 実行できない / シグナルなら 128+n)
- `ExitAs`: 道具がシグナルを受けて子もシグナルで死んだら、道具も同じシグナルで死に直す (bash が「子が処理した」と読まないため)。QUIT では死に直さない
