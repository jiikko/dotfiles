# serialrun

重いコマンド (`make test` / `go test` / `xcodebuild` / `mutate-verify` 等) を**順番待ち (FIFO)** にし、テストの実行は 1 本ずつ、ビルド (コンパイルだけ) は別の checkout のビルドと並べて走らせる CLI (下の「ビルドは並行、テストの実行は 1 本ずつ」)。
列の範囲は既定で **git の repo ごと** (同じ repo の worktree どうしは同じ列。別の repo とは同時に走る)。`SERIAL_RUN_SCOPE=machine` でマシン全体の 1 本の列にできる。
並行して動く Claude Code の session がそれぞれの worktree で重いコマンドを打っても、マシンが重くならないようにする。入口は `bin/serial-run`。
設計の正本は issue 869。

```sh
serial-run [-l <lock名>] [--max-wait <秒>] [--if-heavy] [--kind build|test] -- <コマンド> [引数…]   # 順番を待ってから実行し、子の rc を返す
serial-run status [-l <lock名>]                                     # 走っている札と待ち行列を出す (状態・種類・番号・pid・持ち主)
serial-run hook                                                     # Claude Code の PreToolUse(Bash) hook の本体
serial-run -h                                                       # usage (rc=0)
```

- `--if-heavy`: コマンドが hook と同じ判定 (`isHeavy`) で直列化の対象でなければ、置き場に触らずにそのまま exec する。PATH shim (`bin/swift`・`bin/xcodebuild`) が呼び出しを渡す口
- rc: 子の rc (シグナルで死んだら 128+n) / `125` 道具の失敗 (誤用・置き場・待ちの上限・入口のビルドの失敗) / `126` 起動できない / `127` 見つからない
- 待ちの上限は既定 1 時間 (`--max-wait 0` で上限なし)。超えたら子を起こさずに 125
- 待っている間は stderr に順番を出す (順番が変わったときと 30 秒ごと)。先頭 (自分を止めている札のうち最も前のもの) の持ち主の説明は、順番・先頭の札・その状態 (走っている / 孤児 / 開けない)・長く持っているかが変わった行にだけ付ける。先頭が長く持っていたら `🚨 長く持っている` と pid・状態・取れる手を出す
- 状態の置き場: `~/.local/state/serial-run/<lock名>/` (`XDG_STATE_HOME` / テストは `SERIAL_RUN_STATE_DIR`)。`history.log` に 1 本 1 行 (番号・札を出した時刻・待ち・所要・rc・cwd・コマンド・結末・札を出した session の id。Claude の外から打った run は `-`)。`bin/session-timeline` が session の id で transcript と突き合わせる。
  結末は `ran` / `timeout` (待ちの上限) / `signal` / `error` / `unqueued` (待ち列を使えず順番を待たずに走らせた。rc は見ないので `-`) / `self` (下の「repo が列に入れない make の target」の宣言で列に入らなかった。rc は `-`)。走らなかった run は所要が `ran=-`、札を出す前に抜けたら番号が `-`
- `serial-run status` は置き場を作らない (使われていない lock 名なら「一度も使われていない」)。走っている札・孤児の子 (持ち主の serial-run だけが死んだ)・開けない札も 1 本に数える。
  見るだけで、死んだ札を消さず孤児の子も止めない (回収は待ち手)。札の一覧を読めなければ rc=125。
  🚨「長く持っている」は走り出してから 30 分で付ける (待っていた時間は数えない)。走らないまま札を出してから 30 分の先頭 (持ち主が止まった) にも付ける
- 列の決め方: `-l <lock名>` があればそれ。無ければ `SERIAL_RUN_SCOPE` (`repo` 既定 / `machine`) で決める。`repo` は cwd の git の common dir から
  `repo-<dir 名>-<hash 8 桁>` の lock 名を作る (`scope.go`)。git の repo の外と `machine` はマシン全体の `default`。それ以外の値は警告してマシン全体に並ぶ (包んだコマンドは走らせる)。
  repo は cwd だけで決める (継承した `GIT_DIR` などは使わない)。
  🚨 どれかの列の serial-run の中から打った serial-run は、列が違っても (別の repo へ cd した make test・`-l` で名指しした列) 2 本目の列を取らずに
  素通しになる (1 つのプロセスの木が持つ列は高々 1 本)。列を持ったまま別の列を待つと、逆向きの入れ子と組んで互いに待ち合うため。
  中の処理は外側の列の 1 本として走る。そのため `-l` で名指しした列の直列は、入れ子の外から打った分にだけ適用される
  `serial-run status` は cwd で決まる列を出す (先頭の `lock:` の行)。hook の判断の記録 (`hook.log`) は置き場の直下に 1 つ
  - 🚨 同じ列で 1 本になるのは、置き場の解決に使う環境 (`SERIAL_RUN_STATE_DIR` / 絶対パスの `XDG_STATE_HOME` / `HOME`) が同じ session どうしだけ。
    HOME を差し替えたテスト環境などから呼ばれたものは別の待ち列に並ぶ。相対の `XDG_STATE_HOME` は使わない (cwd ごとに別の待ち列になる)
- lock 名 (`-l`) は小文字・数字・`.` `_` `-` だけで、先頭の `.` は通さない (APFS は大小文字を区別しないので、`Default` と `default` が同じ置き場を別名で指す)

## Claude Code からの使われ方

`_claude/hooks/serial-run-wrap.sh` (PreToolUse(Bash)) が、重いコマンドの直前に `serial-run -- ` を差し込む
(`cd a && make test && git push` → `cd a && serial-run -- make test && git push`)。対象と字句の規則は `hook.go` の `isHeavy` / `wrapCommand`。

- 🚨 Claude Code の許可ルールは**書き換えた後のコマンド**で判定される (2.1.308 で実測)。コマンド全体を `zsh -c` で包むと他の部分への deny が
  適用されなくなるので、重い単純コマンドの前にだけ差し込む。許可ルールを書くなら `Bash(serial-run -- make test:*)` の形
- 引用符・コマンド置換の中、heredoc・`case`・算術・`$'…'` を含むコマンドは書き換えない (文字列の中身を変えない。読み切れない形は元のまま通す)
- 1 つのパイプラインで包むのは最初の重い段 1 つだけ。🚨 **パイプを含むコマンドでは、差し込みは 1 か所まで** (2 か所になるなら全体を見送る)。
  1 つのパイプラインに serial-run が 2 本入ると互いの札を待って止まるので、字句で段の境目を読み違えてもこの形にならないための歯止め。
  手で書いた `serial-run` を含むパイプライン、複合コマンドの境目が `|` と隣り合う形、`|` の後で改行する形も見送る
- PATH を書き換えるコマンド (前置きの `PATH=` / `export PATH=…` / `unset PATH` / `eval`) は見送る (差し込んだ serial-run が見つからなくなる)
- make の dry-run 等 (`-n` `-q` `-p` `-t` `--help`)・go / swift / mutate-verify の help・xcodebuild と swift の情報表示 (`--show-bin-path` 等) は待たせない。
  `swift run` (長く動くサーバーを起こしうる) と `swift package` は対象にしない
- hook の判断 (差し込んだ / 重いのに見送った理由) は置き場の `hook.log` に残り、`serial-run status` が最後の 5 行を出す
- 重いコマンドの頭に許可ルール (deny / ask) を書くなら、`serial-run -- ` を付けた形も書く (Claude Code は書き換えた後のコマンドで判定する)
- 置き場を作れない・採番できないときは、🚨 を出して順番を待たずに走らせる (包んだコマンドを走らせないより害が小さい)
- 字面で見えない重い処理 (スクリプトの中の `go test`) は包まれない。必要ならその道具の側で `serial-run` を呼ぶ (入れ子は素通しになる)
- 前に誰かいるときは、差し込むと同時に LLM へ「順番待ちに入る・前に N 本・先頭の持ち主・`serial-run status`」を `additionalContext` で知らせる
  (待っている間は Bash の出力が返らないので、固まったと読ませない)。誰もいなければ何も添えない
- 長い検証 (`isHeavy` の対象に `bin/skill-eval`・`tests/` の下の `.sh` を足したもの) を Bash 1 回の中の素の `&` で背景に回すコマンドは、書き換えずに deny し、
  `run_in_background` へ案内する (完了の通知が来ず、TaskStop でも止められない)。長い検証のコマンド自身に付けた `nohup` / `setsid`、直後の `disown`、zsh の `&|` / `&!` (detach) と、後ろに `wait` がある形は止めない。単位は zsh の規則で切る (`make test && echo ok &` は make test を前面で走らせるので止めない)。
  規則と検出しない形は `background.go` の `backgroundDenial`。書き換えと deny を同じ hook が出すので、別の hook との順番に依らない
- 止め方: Claude Code の環境に `SERIAL_RUN_HOOK_DISABLE=1` (背景に回す形の deny も止まる。下の edit-guard も止まる)

### 検証が走っている作業ツリーへの書き込みを止める (`serial-run edit-guard`)

`_claude/hooks/deny-edit-under-running-verification.sh` (PreToolUse(Write|Edit|MultiEdit|NotebookEdit)) が `serial-run edit-guard` を呼ぶ。本体は `edit_guard.go`。
`make test` の指紋の比べ (`scripts/tree_fingerprint.sh`) と `mutate-verify` の rc=9 は、編集の後に run が無効だったと分かるだけなので、その前で止める。

- 走っている札だけを見る: 順番が来て子を起こした札 (`run_start` がある) と孤児。待っている札は数えない (`make test` は待ちの後に指紋を取るので、待っている間の編集は検査に混ざる)
- 同じ木: 書く先を実パスに直し (symlink を解く。まだ無いファイルは在る祖先で解く)、その toplevel と札の cwd の toplevel が同じ dir か (`os.SameFile`) で見る。
  札の cwd が toplevel より下なら、その下だけ (`tmp/` の下で起こした使い捨ての実験の run も外の木を止めない)
- `tmp/` の下と git に ignore されたファイルは止めない (指紋が見ない。走っている間に報告やログを書くのは正当)
- 誰の run か: serial-run は起動時の `CLAUDE_CODE_SESSION_ID` を札の `session` に書く (札の v 4)。hook の入力の `session_id` と同じなら deny し、
  違う・空 (Claude の外で打った run・v 3 以前の札) なら止めずに `additionalContext` で知らせる。孤児は持ち主の serial-run が死んでいて `TaskStop` で止められないので、知らせるだけ
  - 子の `claude -p` は継いだ値を自分の session id で上書きする (2.1.335 で実測)。subagent・workflow は親と同じ id なので、親の run の木で止まる
- deny の文に、書く先・run の cwd とコマンド・取れる手 (終わりを待つ・自分の Bash で起こした run なら `TaskStop` で止める・別の worktree で書く) を出す。
  subagent などの別の agent が起こした run の pid を kill しないよう、文で断る (同じ session の id を持つので、兄弟の agent の run でも止まる)
- probe は読むだけでも札に `LOCK_EX` を取るので、別の hook (並列の Edit・他の session) の probe と重なると死んだ札が生きて見える。生きて見えた札は持ち主の pid で確かめ直す
- 書く先と札の cwd・toplevel は、パスの文字列ではなく祖先を上って (dev, ino) で比べる (`relUnder`)。綴りの出所 (git の getcwd・serial-run の `$PWD`・Claude が渡したパス) ごとに大小・Unicode の正規化が違ってよい
- fail-open: 札を読めない・git が答えない・入力が壊れているときは通す。通した理由は `hook.log` に `edit-guard:pass`、止めたときは `edit-guard:denied` で残る
- `bin/serial-run` は `edit-guard` だけ古いバイナリで走らせ、ビルドを裏に回す (Write / Edit のたびに go build を待たない)。古いバイナリが `edit-guard` を知らなければ rc 125 で抜け、hook は通す
- 検出しないもの: Bash の書き込み (`sed -i`・リダイレクト)・serial-run を通らない検証 (別の repo の道具が自前で走らせるもの)・同じ木の計測・
  札の session が空になった run (Claude Code が Bash へ `CLAUDE_CODE_SESSION_ID` を渡さなくなる・`env -i` を挟む。知らせるだけになり、hook.log にも残らない)

## PATH shim (`bin/swift`・`bin/xcodebuild`)

`swift build` / `swift test` と xcodebuild のビルド・テストは、PATH の先頭の `bin/swift`・`bin/xcodebuild` が `serial-run --if-heavy --` に通す (`--max-wait` は渡さないので、待ちの上限は 1 時間)。
字面の見えないスクリプトの中・人の端末も並ぶ。共通部分は `bin/lib/serial_run_shim.sh`。
並ばない条件・届かない経路・起動の遅れの実測は [docs/tools/serial-run.md](../../docs/tools/serial-run.md) の 1.5。
shim は exec した後に rc 125 を道具の失敗と包んだコマンドの失敗に分けられないので、`SERIAL_RUN_FAIL_OPEN=1` を付けて呼び、`bin/serial-run` はビルドできないときに `--` の後を順番を待たずに起こす。

## repo が列に入れない make の target (`.serial-run-self-serialized`)

make の target の中の重い部分を自分で列に並べている repo (obaket の `make lint`: 中の xcodebuild は PATH の shim が並べ、haiku の API の待ちや軽い gate は並べたくない) は、
その target を丸ごと列に入れないよう宣言できる。数秒で終わる lint のように、並べる必要のない軽い target も宣言してよい
(dotfiles の root の宣言がこの形。重い `make test` の後ろに 10 分以上並ばせない。軽い形のままかは `tests/selftest/test_light_lint_targets.sh` が見る)。hook が包んだ `serial-run -- make lint` も、宣言に当たれば札を出さずに子を exec する。

- 置き場: repo の git の toplevel (worktree ならその worktree の toplevel) の `.serial-run-self-serialized`。1 行 1 件 `<toplevel からの dir (root は .)> <make の target>` (空白かタブで区切る)。
  `#` から行末はコメント、空行は無視。2 語でない・dir が絶対パスか toplevel の外・target がオプションか `VAR=value` の行は stderr に警告して使わない (その行の target は列に並ぶ)
  ```
  # dir     target
  macOS     lint
  ```
- 当たる条件 (全部): `-l` で列を名指ししていない・argv[0] の basename が `make` / `gmake` (`env make` などの包みの後ろは見ない)・`-C` / `-f` / `--directory` / `--file` / `--makefile` で別の dir・Makefile を指していない・
  dry-run 等でない・環境変数 `MAKEFILES` / `MAKEFLAGS` が空 (argv の外から Makefile を足して、宣言した target に重い prerequisite を付けられるため)・
  cwd が宣言の dir と同じ dir ((dev, ino) で比べる)・target (オプション・その値・`VAR=value` を除いた語) が 1 個以上あって全部が、その dir の宣言にある。
  一部の target だけが宣言済みなら丸ごと列に並ぶ
- 宣言のファイルが symlink でも読む (拒否しない)。宣言を置ける人は通常のファイルでも同じ宣言を書けるので、symlink を拒否しても外せる範囲は変わらない。
  宣言した target の recipe が shim を通らずに重い処理 (絶対パスの xcodebuild など) を起こすと、それは列の外で走る。宣言する repo が守る
- 当たると stderr に `serial-run: <dir> の make <target> は repo が列に入れないと宣言しているので、順番待ちに入れない (.serial-run-self-serialized)` を出し、history.log に結末 `self` で 1 行残す
- 入れ子 (外側の serial-run の列の中から打った分) の扱いは変わらない (素通し・ビルドの札の中のテストは 125 で断る)。宣言は入れ子の判定の後に見る
- 🚨 宣言で外した run は札を出さないので、edit-guard に守られない (走っている間に同じ木を Write / Edit しても止まらない) し、`serial-run status` にも出ない。
  中に重い部分があるなら自分で並べる (shim・`serial-run --if-heavy`・中で `serial-run --`) のは宣言した repo の責任で、serial-run は確かめない
- hook の「順番待ちに入る」の知らせ (`additionalContext`) は、hook の入力の cwd か、コマンドの先頭の `cd <dir> &&` で dir を読み切れて宣言に当たるときだけ出さない。
  差し込みが 2 か所以上・cd が他にもある・サブシェル・dir に展開 (`$`・`~`) を含む形では、宣言で外れる run にも知らせが出ることがある (`CDPATH` も見ない)

## repo が Claude の Bash から打たせない make の target (`.serial-run-local-ban`)

全部か、差に関係するものを広く回す入口 (dotfiles の `make test`・`test-full`・`test-self`) を、1 ファイルの変更のたびに Claude が打つのを止めたい repo は、
その target を宣言できる。hook は当たったコマンドを書き換えずに deny し、repo の判定の道具が出した代わりのコマンドを理由に入れる。
止めるのは Claude Code の Bash ツールだけで、CI・人の端末・スクリプトの中・hook を持ち込まない実行者 (pro-con のテストの係など) は止めない。

- 置き場と書式は `.serial-run-self-serialized` と同じ (toplevel の `.serial-run-local-ban`。1 行 1 件 `<toplevel からの dir> <target>`)。宣言の無い repo では何も変わらない
- 止める条件 (全部): コマンドを読み切れた・make の走る dir (hook の cwd → いちばん外の `cd <dir>` → `-C <dir>`) が宣言の dir と同じ・target のどれかが宣言にある・dry-run 等でない・
  理由が付いていない・判定の道具が rc=3 を返した
- **判定の道具**: toplevel で `python3 scripts/test_scope.py --local-gate <当たった target>...` を呼ぶ (上限 10 秒。hook の上限 20 秒より短くする)。rc=0 は「この差なら通す」、rc=3 は「止める」(stdout が案内になる)。
  どの差を通すかの表は repo の側だけが持つ (dotfiles は `scripts/test_scope.py` の共通の部品の表)。道具が無い・落ちた・時間切れ・ほかの rc は止めない
- **理由つきで通す**: 同じコマンドの make の前に `MAKE_TEST_REASON='<理由>'` を付ける (`MAKE_TEST_REASON='Go を上げた' make test`。`env` の引数でも、Claude Code の環境でもよい)。
  別の文の `export MAKE_TEST_REASON=…` は読まない
- 止めた・通した判断は `hook.log` に残る (`denied:local-ban`・`local-ban:pass`)
- 読み切れない形は止めない (heredoc・`bash -c '…'`・( ) の中や展開を含む cd の後・`-f`・`-C` が 2 つ以上など)。止める形・検出しない形の一覧は `localban.go` の `localBanDenial`
- `SERIAL_RUN_HOOK_DISABLE=1` で、この deny も止まる

## make の入口に組み込む

dotfiles の `make test` は自分で順番待ちに入る (`make/serial-run.mk` の `$(serial_run)` を recipe の先頭に置き、本体は `test-all`)。
人の端末・スクリプト・サブエージェント・codex から打った `make test` も並ぶ。hook が包んだ `make test` の中では、serial-run が入れ子と判定して素通しにし、二重には並ばない。
CI (`CI`)・`SERIAL_RUN_MAKE_DISABLE=1` (serial-run の入口のビルドが壊れて 125 で落ちる日の逃げ道)・`make -n` / `-q` / `-t`・本体 checkout に serial-run が無いときは包まない。
ほかの repo も `include $(HOME)/dotfiles/make/serial-run.mk` と recipe の前置きで同じことができる (ガイドは [docs/tools/serial-run.md](../../docs/tools/serial-run.md))。


- hook で包まれないもの: 人が端末で直接打つコマンド・git hook (pre-push 等)・スクリプトの中の重い処理・codex・pro-con の PG (user の hook を持ち込まない)。
  dotfiles の `make test` は上の make の入口で、`swift build` / `swift test` と xcodebuild は上の PATH shim で並ぶ。
  これらは列の外で走るので、列の中の 1 本と重なりうる。必要ならその道具の側で `serial-run` を呼ぶ (入れ子は素通しになる)
- 子が正常に終わった後に残った背景の孫は止めない (lock の外で走り、次の 1 本と同時に動く)。止めるときも、切り離された孫 (`( sleep & )`) は取りこぼす
- 同じユーザーの session どうしのための道具。他のユーザーと置き場を共有する使い方は対象外 (置き場の権限は 0700 / 0600)
- 待っている間の LLM: foreground の Bash の timeout は最大 10 分で、待ちの上限 (既定 1 時間) より先に切れる。打ち直すと列の最後尾に並び直すので、
  前が長いなら run_in_background で起こす (hook の案内も同じことを言う)。待ちの上限で抜けたら rc=125 で、コマンドは実行していない
- Claude Code のツールの中断 (人の Esc・TaskStop) は、ツールの起こしたプロセスグループへ TERM を送る。serial-run と子はそのグループにいるので、子にも直接届く。
  前景のコマンドが時間の上限に当たったときはシグナルが届かず、背景へ移って走り続ける (列も持ったまま)。2 session を並べたときの所要と負荷も含めて実測は issue 889

## シグナル

- TERM / HUP は子孫ごと止めて、同じシグナルで終わる。INT / QUIT は子へ伝え直さない (端末の Ctrl-C・グループ宛ては子にも直接届く)
- 端末の前景に居るときは INT / QUIT の後も子が終わるのを待つ。端末の外では 30 秒 (`intGrace`) 待って、終わらなければ子孫ごと止める
- 起動時に無視されていた INT / QUIT / HUP は無視のまま子へ渡す
- 待っている間に呼び出し元が消えても、待ち手は抜けない (nohup / `&` で意図して切り離した待ち手と見分けられない。抜けるのは待ちの上限とシグナルだけ。issue 880 の C3)

## 排他と順番 (崩すと 2 本同時に走る。変更時はテストの変異まで戻ること)

- 生死は `flock(2)` だけで決め、pid を見ない (札は持ち主が開いている間 flock を持ち、プロセスが死ねばカーネルが外す)
- 採番 (`seq`) から札の rename までを seq の flock の中で行う (離すと、札がまだ無い間に後から来た人が先頭だと読む)
- `seq` は固定長で同じ位置に上書きする (truncate・tmp + rename にしない)。壊れていたら残っている札の最大 + 1 から続ける
- 札は `.tmp-<id>` で作って flock してから rename する (src/pro-con/flockmark の Create と同じ理由)
- 待ちはイベント駆動: 自分を止めている札のうち最後の 1 枚とビルドの札に blocking の flock をかけて眠り、どれかが外れたら数え直す。保険として 2 分ごとに列挙し直す (blocking の待ちが起こされなかったとき)
- 実行権は flock (テストは `run.lock` を LOCK_EX、ビルドは checkout の lock を LOCK_EX で取ってから `run.lock` を LOCK_SH)。札の順番は公平さ、flock は排他を受け持つ
- `ps` (子の開始時刻・状態・親) は `LC_ALL=C TZ=UTC` と時間の上限 2 秒で呼ぶ (`proc.go`)。「その pid は居ない」と「ps が使えない (判定不能)」を分け、
  判定不能の札は消さずに 5 秒ごとに見直す
- 持ち主の serial-run だけが死んで子が残った札 (孤児) は、子が生きている間は生きている扱い。子の同一性は開始時刻で確かめる (開始時刻を書けなかった札は、
  その pid が札を出した後に起きたかで見る)。子が停止 (stat T) したままなら、後ろの待ち手が子孫ごと止めて札を消す (持ち主が子孫を止める途中で殺された形)。
  ただし自分の祖先は止めない
- テストの差し込み口 (`SERIAL_RUN_TEST_*`) は `-tags serialrun_testseam` でビルドしたときだけ読む (`seam_on.go`)。本番のバイナリは読まない
- 子は serial-run と同じプロセスグループに置く (別に置くと、グループごとの SIGKILL で serial-run だけが死に、子が lock の外で走り続ける)。
  lock の fd は子へ渡さない (O_CLOEXEC)。子には `SERIAL_RUN_HELD=<置き場>:<番号>:<nonce>` を渡し、中からの同じ lock の呼び出しは待たずに通す (置き場は symlink を解決して比べる)。
  環境変数が途中で落とされても、走っている札の持ち主 (または孤児の子) が自分の祖先なら素通しする (並んで走るビルドがあるので先頭に限らない)。
  祖先の札がビルドなら、素通しにするのは同じ checkout のビルドだけで、テストと別の checkout のビルドは 125 で断る (下の節)
- 置き場は消さない・作り直さない (走っている持ち主は古い run.lock の inode を持っているので、作り直すと排他が破れる)

## ビルドは並行、テストの実行は 1 本ずつ (`kind.go`)

列の 1 本には種類がある。ビルド (コンパイルだけ) は別の checkout のビルドと並行して走り、テストの実行は 1 本ずつ走って、走っている間はビルドも待つ
(読み手と書き手の lock。テストは負荷で不安定になるので排他のまま。ユーザー決定 2026-12-05、issue 1164)。

- 種類の決め方: `--kind build|test` があればそれ。無ければ `swift build` と、`build` / `build-for-testing` / action 無しの `xcodebuild` がビルド。
  それ以外 (`swift test`・`xcodebuild test` / `archive` / `clean` / `-exportArchive`・`make test*`・`go test`・`mutate-verify`・`serial-run -- npm test` など) はテスト。
  判定できないものはテストに倒す (並行に倒すと、テストが他の 1 本と重なる)
  - 成果物の置き場を指すビルド (`-derivedDataPath`・`-archivePath`・`--scratch-path`・`--build-path`・`SYMROOT=` などの build setting・中で置き場を変えうる `-xcconfig`) もテストとして並べる。worktree をまたいで同じ置き場を指すと、checkout が別でも同じ物を書くため (置き場ごとの lock は持たない)
  - `env -S` (値の文字列を分けて別のコマンドを起こす) と `env -C` (cwd を変える) の後ろもテストとして並べる (`--kind build` を付けても)
  - xcodebuild の action は、値を取るフラグ (`-scheme` など) の次の語を除いて読む (`-scheme test build` はビルド)。知らないフラグの値が偶然 `test` ならテストに倒れる
  - `swift test`・テストの action の `xcodebuild`・`go test` (`go -C dir test` も) は `--kind build` を付けてもテストとして並べる (テストの排他を呼び出し側の指定で外させない)
- 🚨 同じ checkout のビルドは 1 本ずつ。同じ checkout で xcodebuild と swift build が重なると package graph の解決が止まる (`_claude/rules/no-concurrent-spm-build-during-xcodebuild.md`)。
  checkout はビルドする対象から決める (`swift build --package-path`・`xcodebuild -project` / `-workspace` の親。無ければ cwd) の git の toplevel (git の外は対象の dir) の実体 `(dev, ino)`。
  パスの文字列では比べない (大小文字を区別しない APFS では同じ dir を 2 つの綴りで指せる)。git が時間切れ・失敗したとき (repo の中の rc 128 = safe.directory で拒まれた、も含む) と dir が無いときは、ビルドをテストとして並べる (stderr に出す)
- 同時に走るビルドは 2 本まで (`SERIAL_RUN_MAX_BUILDS` で変える。0 は上限なし)。swift build・xcodebuild は 1 本でもコアを使い切るので、本数を増やしても速くならずメモリだけ増える。
  上限は待ち手ごとに自分の環境の値で数える (列の設定ではない)。変えるなら全部の呼び出し元の環境で揃える
- 順番 (`blockers`): テストは前の札が全部止める。ビルドは前のテストの札・種類の無い札 (古いバージョン)・同じ checkout の札・開けない札が止め、前のビルドが上限の本数以上ならそれも止める。
  待っている前の札も数えるので、テストの後ろに来たビルドはテストを追い越さない
- 排他は flock が受け持つ: テストは run.lock を LOCK_EX、ビルドは checkout の lock (`<置き場>/checkout/<hash>.lock`) を LOCK_EX で取ってから run.lock を LOCK_SH。
  lock の順番は checkout → run.lock に固定する。checkout の lock を開けないビルドは run.lock を LOCK_EX で取って走る
- `swift test` と `xcodebuild test` はビルドと実行を 1 本で行うので、ビルドの段も排他になる。共有にしたい呼び出し側は、ビルドの段 (`swift build --build-tests` / `xcodebuild build-for-testing`) とテストの段
  (`swift test --skip-build` / `xcodebuild test-without-building`) を別々に serial-run に通す。shim は 2 段に写さない (ビルドの成果物を変える引数と実行だけの引数を写し分け損ねると、`--skip-build` が古い成果物を走らせる)
- 入れ子: 祖先の札がビルド (共有の lock の中) なら、素通しにするのは同じ checkout のビルドだけ。テスト・別の checkout のビルドは走らせずに 125 で断る
  (素通しにすると並んで走る別のビルドと重なり、列に並ぶと祖先の札を待って親子で止まる)。ビルドの中からテストを起こす呼び出し (Run Script の phase の `swift test`、`--kind build` を付けた make の target の中のテスト) は、外側を `--kind test` で並べる。
  build setting だけで走るテスト (`TEST_AFTER_BUILD=YES`) は見分けられない
- 古いバージョンの serial-run (札に種類が無い) と混ざっても排他は破れない: 種類の無い札はテストとして扱い、古いバージョンは run.lock を LOCK_EX で取る。
  例外は入れ子: 並んで走るビルドの中から古いバージョンを打つと、先頭でない札の中では祖先を見分けられずに待ちの上限まで止まり、先頭の札の中では素通しになる (古いバージョンの判定は先頭だけを見る)。
  `bin/serial-run` は呼ばれるたびにソースから作り直すので、古いバージョンが残るのは古い dotfiles の worktree の shim から打ったときだけ
