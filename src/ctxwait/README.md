# ctxwait

取り消しで抜けられる待ちを 1 か所に持つ module。各 module が `replace github.com/jiikko/dotfiles/src/ctxwait => ../ctxwait` で取り込む (使う module は `scripts/go_module_consumers.sh ctxwait` で出す)。

- `ctxwait.Sleep(ctx, d)` — d だけ待つ。ctx が先に終われば `ctx.Err()` を返す (0 以下は待たない)
- `ctxwait.Flock(fd, how, poll, wait)` — 他のプロセスが持つ flock を、取れるまで `wait(poll)` で待って取り直す。
  `wait` が誤りを返したら (取り消し) それを返す。待ち方 (ctx・Ctrl-C の合図・テストの時計) は呼び出し元が `wait` で決める。
  呼び出しの列・共有ファイル・起動のロックを、他のプロセスと取り合うときに使う

素の (LOCK_NB でない) flock は ctx でも Ctrl-C でも抜けられないので、待つ flock はここを通す。
