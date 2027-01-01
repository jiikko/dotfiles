---
paths:
  - "**/*.zsh"
  - "_zshrc"
  - "zshlib/**"
  - "bin/**"
  - "tests/zshrc/**"
---

# zsh の `trap '' SIG` は、`posix_traps` を立てないと、サブシェル・コマンド置換・バックグラウンドジョブに継承されない

## ルール

- **シグナルを無視させるシェルでは、`trap '' HUP TERM INT` の前に `setopt posix_traps` を立てる**。立てないと、zsh は `( ... )` のサブシェル・
  `$(...)` のコマンド置換・`&` のバックグラウンドジョブの中で trap をリセットし、そこで起こしたコマンドだけがシグナルで死ぬ
  (届いたとしても守れるとは限らない。下記の Go / SIGTERM を参照)
  - 守りたい処理のためのサブシェルの先頭で立てる。`posix_traps` は EXIT の trap の意味も変える (関数を抜けるときに走らなくなる) ので、呼び出し側のシェルには立てない
  - **`emulate -L zsh` の関数と、そこから呼ぶ関数の中では option が元に戻る**ので、そこで `( )`・`$(...)`・`&` からコマンドを起こさない
  - 手前で待つ (Ctrl-C で止めたい) 処理と同じ関数を通るなら、関数の中では張らず、裏で走らせる側の先頭だけで張る。中で張り直すと、手前で止めても起こしたコマンドが残る
- `posix_traps` を立てられないときに ignore が届くのは、**trap を張ったシェル自身が exec する foreground のコマンドだけ**。`cd` したいなら、サブシェルを掘らずコマンド側の
  オプションで済ませ (`go build -C dir` / `make -C dir` / `git -C dir` / `tar -C dir`)、出力を変数で受けるなら中の先頭で張り直す (`x=$(trap '' HUP; cmd)`)
- **bash では同じコードが動く**ので、bash の常識で書くと踏む。POSIX は「ignore に設定されたシグナルは fork/exec を越えて継承される」と定めており、bash はそのとおりに振る舞うが、**zsh は subshell / async job で trap を落とす**

## 実測 (zsh 5.9, macOS。victim へ直接 SIGHUP を撃つ)

| 形 | ignore が届くか |
|---|---|
| `( trap '' HUP; victim )` — trap を張ったシェルの foreground | ✅ 届く |
| `( trap '' HUP; ( victim ) )` — **サブシェルを 1 枚挟む** | ❌ 届かない |
| `( trap '' HUP; victim & wait )` — **バックグラウンドジョブ** | ❌ 届かない |
| `( trap '' HUP; x=$(victim) )` — **コマンド置換** | ❌ 届かない (`x` は空になり、「答えが無い」に見える) |
| `( trap '' HUP; x=$(trap '' HUP; victim) )` — 中で張り直す (`( )` と `&` も同じ) | ✅ 届く |
| `( setopt posix_traps; trap '' HUP; … )` の下の `( victim )`・`$(victim)`・`victim & wait`・入れ子の `$(...)` | ✅ 届く (5.9.2 も同じ) |
| 同じ `posix_traps` の下の、`emulate -L zsh` の関数 (と、そこから呼んだ関数) の中の `$(victim)` | ❌ 届かない |
| `( victim )` — trap なし (対照) | ❌ 届かない |
| bash で `( trap '' HUP; ( victim ) )` | ✅ 届く (zsh との差) |

## なぜ (起源: dotfiles `bin/lib/go_autobuild.zsh`, 2026-08-01)

tmux popup から起動した glogx が、裏で走らせた `go build` を **exit 129 (=128+SIGHUP)** で失う
不具合が出た。popup を閉じるとプロセスグループへ HUP が飛ぶためで、`_go_autobuild_spawn` は
まさにそれを見越して `trap '' HUP TERM INT` を張っていた。にもかかわらず死んでいたのは、
ビルド本体が `(cd "$src_dir" && go build ...)` と**サブシェルの中**にあり、そこで ignore が
落ちていたから。`go build -C "$src_dir"` にしてサブシェルを外すだけで直った。

厄介なのは症状の残り方で、失敗すると `.autobuild.failed` が残り、TTL (10分) が切れるまで
再ビルドしない。ユーザーからは **「古い版で動いています と出るのにビルドされない」** という、
シグナルとは結びつかない形で見えた。原因に辿り着けたのは
`build failed (exit $rc)` が exit code をログに残していたからで、これが無ければ追えなかった。

## 気づきにくさ

- **静的解析で捕まらない**。shellcheck は zsh を解析しない (SC1071)。`zsh -n` は構文しか見ない
- **普段は動く**。シグナルが飛んでこない限り正しく動くので、テストも普通は緑になる
- **書いた本人の意図は正しい**。「trap を張ったのだから守られているはず」という前提が、
  bash と同じだと思っている限り疑われない

## シグナルの検証は「撃てたこと」を確認してから結論を出す

このルールを書いた調査で、**自分のプローブが 2 回続けて誤った「生存」を返した**。どちらも
肯定的な結果として出るので、確認を挟まないと素通りする:

| 罠 | 症状 | 確認方法 |
|---|---|---|
| 対象が既に終了していた | シグナルを撃つ前にビルドが完了。「生存」に見える | `kill` の戻り値を見る / `pgrep` で pid が取れたことを確認してから撃つ。対象を確実に長引かせる (`GOCACHE` を空にする等) |
| サブシェル最後のコマンドが exec 置換された | `( trap ''; cmd )` の `cmd` が最後だと zsh が exec で置き換え、trap が落ちる。本番と違う形なのに「死亡」に見える (2026-12-31 に zsh 5.9 と 5.9.2 で測り直すと、この形でも生き残った。死んだら別の原因も疑う) | 本番と同じ形にする (後続処理を置く) |
| ダミーがシェルスクリプト | `/bin/sh` は 3 signal とも継承 SIG_IGN を尊重するので、Go 特有の TERM 差が消える | 本物のバイナリで確かめる / ダミーには本物と同じ契約を実装する |

**テンプレ**: ①対象を十分長引かせる ②pid を取れたことを確認 ③`kill` が成功したことを確認
④結果を exit code (129/130/143) まで見る — 「生存/死亡」の二値で終わらせない。

## やること / やらないこと

- ✓ シグナル検証は「撃てたこと」を確認してから結論を出す (上記テンプレ)
- ✓ ディレクトリを変えたいだけなら `-C` 系のオプションを使う (fork を作らない)
- ✓ シグナルで死にうる子プロセスは exit code をログに残す (`exit 129` = 128+SIGHUP が唯一の手がかりになる)
- ✓ 「シグナルを浴びせて生き残るか」の回帰テストを書く (実行しないと分からない種類の欠陥なので、
  レビューでは防げない)
- ✗ `posix_traps` を立てずに、`trap ''` の下で `( ... )` / `$(...)` / `&` を挟む
- ✗ bash で動いたから zsh でも動く、と考える

## 継承できても、受け取る側が張り直すことがある (Go の SIGTERM)

trap が届いても守れるとは限らない。**プログラム側が自分でハンドラを張り直せば、継承した
SIG_IGN は上書きされる**。Go がまさにこれで、継承した SIG_IGN を尊重するのは SIGHUP と SIGINT
だけ、SIGTERM には自前のハンドラを張る:

| `trap '' HUP TERM INT` の下で実 `go build` に | 結果 |
|---|---|
| SIGHUP | ✅ 生存 |
| SIGINT | ✅ 生存 |
| SIGTERM | ❌ 死亡 (exit 143 = 128+15) |

つまり `trap '' HUP TERM INT` と書いても、Go の子に対して実効があるのは HUP と INT だけ。
シェルスクリプトの子 (`/bin/sh` 等) は 3 つとも生き残るので、**テストのダミーをシェルスクリプトに
すると、この差が観測できず「TERM も守れている」という偽の緑になる** (実際に dotfiles の
`tests/bin/test_go_autobuild.sh` がその状態だった)。

守れない相手に防御コードを足す前に、**その信号を送る主体が実在するか**を確かめること。
pty を閉じる経路 (tmux の popup / pane 破棄、端末を閉じる) がカーネルに送らせるのは SIGHUP で、
TERM ではない。

## 同族: 関数の中の `local path` は PATH を空にする

- **zsh の関数で、特別な名前を local の変数名に使わない** (`path` `fpath` `cdpath` `manpath` `module_path` `status` `pipestatus` 等)。
  zsh の `path` は PATH と結び付いた配列で、`local path` と書いた瞬間に関数の中の PATH が空になる。bash では同じコードが動く
- **bash と zsh の両方から source される lib は、両方から呼ぶテストで固定する** (bash だけで確かめると見えない)
- 起源: issue 670 の `bin/lib/go_tool.sh` (2026-10-09)。zsh から呼んだときだけ、ラッパーの `env zsh` が見つからず「ビルドできない」で落ちた。
  回帰の検査は `tests/bin/test_go_tool_resolve.sh`

## 例外

- `nohup` は exec の境界で HUP を SIG_IGN に立て直すので、どの層で ignore を失っても働く。ただし
  **stdout が tty のとき cwd に `nohup.out` を作る**ため、リポジトリ内で走らせる用途には向かない
  (この不具合でも一度は採用しかけて、副作用を理由に `-C` へ切り替えた)

## 関連

- `bin/lib/go_autobuild.zsh` — 実装と、同じ罠の行内再発防止コメント
- `tests/bin/test_go_autobuild.sh` — 「spawn したビルドは HUP で死なない」の回帰テスト
- [`zsh-hook-return-via-reply.md`](zsh-hook-return-via-reply.md) — 同じ「zsh 固有の挙動を知らないと踏む」系
- `~/.claude/rules/pending-issue-rationale-in-code.md` — 実装で強制できない制約はコード直近に残す
