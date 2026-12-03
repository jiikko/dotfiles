# tmux セッション永続化（Resurrect + Continuum）

このリポジトリは `tmux-resurrect` と `tmux-continuum` を使って、tmux のセッション保存・復元を自動化する。さらに、周期保存だけでは取りこぼす「最後の保存以降の構成変化」を **イベント駆動の debounce 保存** で秒オーダーに縮め、全保存経路を **単一 lock の wrapper** で直列化している（後述「仕組み」）。

## なぜ必要か

tmux はデフォルトではサーバーが終了するとセッション情報が消える。これにより以下の問題が起きる：

- **マシン再起動** → ウィンドウ構成がすべて消える
- **tmux kill-server** → 作業環境がリセットされる
- **SSH切断 + サーバー停止** → 復帰できない

## ユースケース

### 1. マシン再起動後の作業復帰

```
[再起動前]
Session: dev
├── Window 0: frontend (~/project/frontend) - npm run dev 実行中
├── Window 1: backend  (~/project/backend)  - rails server 実行中
├── Window 2: editor   (~/project)          - nvim 編集中
└── Window 3: logs     (~/project)          - tail -f 実行中

[再起動後に tmux 起動]
→ 上記のウィンドウ構成・ディレクトリが自動復元
→ プロセスは再起動が必要だが、構成を手で作り直す必要なし
```

### 2. 複数プロジェクトの切り替え

プロジェクトごとにセッションを分けている場合、すべてのセッションが復元される：

```
Session: projectA  ← 復元される
Session: projectB  ← 復元される
Session: dotfiles  ← 復元される
```

### 3. 「昨日どこまでやったか」の復帰

- 開いていたディレクトリ、ペイン配置がそのまま戻る
- vim/nvim は Session.vim があればセッションごと復元可能（別途設定）

### 4. 誤って tmux を落とした場合のリカバリ

```bash
# うっかり
$ tmux kill-server

# 復旧
$ tmux
# → 自動復元、または C-t Ctrl-r で手動復元 (確認 popup 付き)
```

## 方針（ベンダー運用）

このリポジトリでは、必要なプラグインを `vendor/tmux-plugins/` にベンダーし、`_tmux.conf` から直接 `run-shell` で読み込む。

- 同梱しているもの: `tmux-resurrect` / `tmux-continuum` / `tpm`
  - `tpm`（Tmux Plugin Manager）も同梱しているが、**標準構成ではプラグインマネージャとしては使わない**（プラグインは run-shell で直接ロードする）
- 追加の `git clone` や `prefix + I` は不要
- 更新は `git pull` だけ（反映は tmux 再起動 or リロード）
- オフライン環境でも動作する（初回取得時は別途）
- バージョン管理: `vendor/tmux-plugins/VERSIONS.txt` に取得元 URL と **コミット SHA を pin** してある。加えて continuum には **ローカルパッチ**（upstream の `set -x` を無効化してノイズ出力を抑止）を当てている。アップデート時は VERSIONS.txt を更新し、パッチの再適用要否を確認すること

## 前提条件

- tmux 3.6 以降を想定（現行は 3.7b。`pane-scrollbars` など 3.6+ の機能はバージョンガード付きで使う。なお scrollbar は幅を縮めるため off 運用）
- 最低ラインは tmux 3.4 以上（`pane-border-indicators` など 3.x の新しめの機能を前提）
- bash（プラグインが bash 前提）
- git（`git pull` 用）

```bash
tmux -V
```

## セットアップ

### 初回（新規端末）

`setup.sh` が `~/.tmux.conf` → `~/dotfiles/_tmux.conf` を張るので、基本は以下だけ：

```bash
cd ~/dotfiles
./setup.sh
tmux
```

### 更新（すでに導入済み）

```bash
cd ~/dotfiles
git pull
```

反映は tmux 側で行う：

- 設定再読み込み: `prefix + R`（このリポジトリでは `C-t R`）
- もしくは tmux 再起動

## 使い方

### 手動保存 / 復元（tmux-resurrect）

| キーバインド | 動作 |
| ------------ | ---- |
| `C-t Ctrl-s` | セッションを保存（このリポジトリでは保存 wrapper 経由） |
| `C-t Ctrl-r` | セッションを復元（誤爆防止の gum confirm popup 経由） |

保存先は `~/.tmux/resurrect/`。

`C-t Ctrl-s` は、resurrect 標準の「vendored save.sh を直接叩く」bind をロード後に **保存 wrapper（`scripts/tmux_resurrect_save.sh`）へ貼り替え**ている。これにより手動保存も自動保存（continuum 周期 / debounce）と同じ単一 lock を通り、保存経路の競合を防ぐ（後述「仕組み」）。

### 自動保存 / 自動復元（tmux-continuum）

- **周期保存**: 15分ごと（continuum デフォルト。このリポジトリでは `@continuum-save-interval` を明示設定していないためデフォルトのまま）にバックグラウンドで保存
- **イベント駆動 debounce 保存**: window / pane の構成変化を契機に追加で保存（このリポジトリ独自。下記「仕組み」参照）
- **自動復元**: tmux **サーバー起動時**に最後の状態を復元（`@continuum-restore` が `on`）

注意: 自動復元は「サーバー起動時のみ」なので、すでに tmux サーバーが動いている状態で `source-file` しても自動復元は走らない。

## 保存される内容

Resurrect が保存・復元できるもの（代表例）：

- セッション / ウィンドウ / ペイン構成と順序
- レイアウト（ズーム状態含む）
- 各ペインのカレントディレクトリ
- ペイン内で実行中の一部プログラム（vim, less, man など）
- ペイン内容（スクロールバック）：このリポジトリでは `@resurrect-capture-pane-contents 'on'` で有効

「すべてのプロセスが完全に復元される」わけではない点は注意。

## 設定

### このリポジトリで実際に設定している主な値（`_tmux.conf`）

```tmux
# 自動復元（サーバー起動時）
set -g @continuum-restore 'on'

# ペイン内容（スクロールバック）も保存・復元
set -g @resurrect-capture-pane-contents 'on'

# continuum の autosave は status 更新を使うため status はオンに保つ
set -g status on
set -g status-interval 1   # status-left の毎秒点滅の駆動（continuum 用には >0 であればよい）
# 右側は prefix 押下中のキーガイド用に使っている（上流 continuum が要求する「status-right の確保」は
# vendor パッチで interpolation を撤去済みのため不要。_tmux.conf の該当ブロック参照）
set -g status-right-length 39
set -g status-right "#{?client_prefix,#{p39:@keyguide},#{p39:@nothing}}"
```

`@continuum-save-interval` は明示設定していない（= デフォルト 15 分）。`@resurrect-strategy-vim/nvim` も標準構成では設定していない（vim/nvim のセッション復元は別途 vim-obsession 等が必要）。

### その他のよく使うノブ（参考）

必要になったら以下を追加する：

```tmux
# 自動保存の間隔（分）。0 で無効化
set -g @continuum-save-interval '30'

# vim/neovim をセッションとして復元（別途 vim-obsession 等が必要）
set -g @resurrect-strategy-vim  'session'
set -g @resurrect-strategy-nvim 'session'
```

## 仕組み（このリポジトリ固有）

`_tmux.conf` 末尾で、ベンダー済みプラグインを `run-shell` で読み込み、その後に保存経路を直列化する設定を上書きする。`DOTFILES_DIR` を設定すれば `~/dotfiles` 以外の配置にも対応できる（`${DOTFILES_DIR:-$HOME/dotfiles}` は tmux では展開できないため、`run-shell` の単一引用符内で `/bin/sh` に解決させている）。

### 1. プラグインのロード（依存順を厳守）

```tmux
# tmux-continuum は tmux-resurrect に依存するため順序を守る
run-shell 'f="${DOTFILES_DIR:-$HOME/dotfiles}/vendor/tmux-plugins/tmux-resurrect/resurrect.tmux"; [ -f "$f" ] && bash "$f"'
run-shell 'f="${DOTFILES_DIR:-$HOME/dotfiles}/vendor/tmux-plugins/tmux-continuum/continuum.tmux"; [ -f "$f" ] && bash "$f"'
```

### 2. イベント駆動 debounce 保存

continuum の周期保存（15分）だけだと、最後の保存以降に増やした window / pane が再起動で失われる（snapshot staleness）。window / pane の構成変化フックから debounce 保存を呼び、損失窓を秒オーダーに縮める。

```tmux
set-hook -g window-linked      "run-shell -b '...scripts/tmux_resurrect_debounced_save.sh'"
set-hook -g window-unlinked    "run-shell -b '...scripts/tmux_resurrect_debounced_save.sh'"
set-hook -g after-split-window "run-shell -b '...scripts/tmux_resurrect_debounced_save.sh'"
set-hook -g after-kill-pane    "run-shell -b '...scripts/tmux_resurrect_debounced_save.sh'"
set-hook -g pane-exited        "run-shell -b '...scripts/tmux_resurrect_debounced_save.sh'"
```

debounce token (最後に token を立てた起動だけが保存する)・「復元中は保存しない」ガードは `scripts/tmux_resurrect_debounced_save.sh` 側に集約している。保存の直列化 (lock) は debounce 側に持たず、次節の wrapper が持つ。

### 3. 全保存経路の直列化（単一 lock wrapper）

continuum 周期保存 / debounce 保存 / 手動 `C-s` が同時に upstream の `save.sh` を起動すると、共有の `save/` ディレクトリ・`pane_contents.tar.gz`・同一秒の layout ファイルを壊し合い、空／部分アーカイブが `last` になりうる。これを防ぐため、全経路を単一 lock の wrapper に集約する。

```tmux
# ロード後に保存スクリプトのパスを wrapper へ上書き（resurrect.tmux が load 時に
# vendored save.sh を設定するので、必ず load 後に上書きする）
run-shell 'tmux set-option -g @resurrect-save-script-path "...scripts/tmux_resurrect_save.sh"'

# 手動保存 C-s も wrapper 経由に貼り替え（resurrect は C-s に vendored save.sh を
# 直接パスで bind し @resurrect-save-script-path を経由しないため）
bind-key C-s run-shell '...scripts/tmux_resurrect_save.sh'
```

### 4. 復元進行フラグ（部分復元 attach の防止）

復元の進行状態を示すグローバルオプションを resurrect のフックで管理する。

- `@tt-restore-in-progress` … 復元中フラグ（開始 epoch を格納）。debounce 保存はこの間ガードされ、復元途中の部分状態を `last` に焼き付けない
- `@tt-restore-complete` … 復元完了フラグ。シェル関数 `tt()` はこのフラグが立つまで待ってから attach するため、復元途中での attach（部分復元）やサーバー巻き込み kill を避けられる
- `@tt-restore-duration` … 復元所要秒。`~/.cache/tt-restore-duration.log` に追記され、attach 時にステータスラインへ「復元: Ns」と flash 表示する

```tmux
set -g @resurrect-hook-pre-restore-all  '... @tt-restore-in-progress=<開始epoch> を立てる ...'
set -g @resurrect-hook-post-restore-all '... 所要秒を記録し @tt-restore-complete=1 を最後に立てる ...'
```

### 5. 「静かに壊れている」を検出する層

保存・復元は **失敗しても rc=0 で静かに終わる**。2026-07-30 の一次事実として、周期スナップショット
保存が「設定されていただけで一度も動いていなかった」のに 17 日以上誰も気づかず、手動復元が
29 セッション中 22 で途中死したのにも気づかなかった。以下はその再発を検出するための層で、
どれも**人が起動しない**（自動で回り、異常時だけ声を出す）。

| スクリプト | いつ走る | 何を見る | 出力先 |
|---|---|---|---|
| `scripts/tmux_snapshot_health.sh` | watchdog が `TT_HEALTH_CHECK_INTERVAL`（指定しないときは 300 秒）ごとに `--quiet` で呼ぶ | スナップショット機構そのものの健全性（保存が実際に走っているか、成果物が使えるか）。保存の途中で archive の判定を見送っただけの回は exit 3 を返し、watchdog は ok にも ng にも数えない | 観測ログ |
| `scripts/tmux_verify_restore.sh` | `tmux_restore_runner.sh` が復元の完走後に呼ぶ | 保存ファイルに載っているセッションが**全部**復元されたかの突合。「完走した」と「全部復元された」は別で、rc=0 でも部分復元はありうる | 観測ログ + toast |
| `scripts/tmux_reap_orphan_servers.sh` | `tt()`（`zshlib/_tmux_session.zsh`）が起動時に呼ぶ | socket ファイルが消えたのにプロセスだけ生きている孤児サーバ。放置すると continuum の Gate2（`^tmux` プロセス数で「他サーバ在り」を判定する）が誤判定し、**auto-restore を丸ごと skip する** | 回収（kill） |

🚨 reap は**生存 socket を持つプロセス（実サーバ・接続中 client）には絶対に触れない**のが
スクリプト側の不変条件。ここを緩めると本番サーバを殺す。

深い検査（tar を展開して中身を見る類）は health の担当で、保存のたびには走らせない。
保存 wrapper 側は軽い退行ガードだけを持つ（`scripts/tmux_resurrect_save.sh` のコメント参照）。

## ポータビリティ / 注意点

- **bash 必須**: `bash` がない環境では動かない
- **status line 必須（autosave）**: continuum は status line の更新を使う。`status off` や `status-interval 0` だと continuum 由来の自動保存が止まる（ただしこのリポジトリでは window/pane フックの debounce 保存があるため、構成変化時の保存はそちらでも走る）
- **テーマや別設定で status-right を上書き**すると、上流構成では continuum の autosave が止まる（continuum を最後に読み込むのが基本）。🚨 このリポジトリは vendor パッチで save interpolation を撤去済みなので autosave は status-right に依存しない。代わりに status-right は prefix 押下中のキーガイドに使っており、上書きするとそちらが消える
- **`Ctrl-s` が反応しない**場合: 端末のフロー制御に奪われていることがある（必要なら `stty -ixon`）

## トラブルシューティング

### ベンダー済みプラグインが見つからない

```bash
ls "${DOTFILES_DIR:-$HOME/dotfiles}/vendor/tmux-plugins/"
cat "${DOTFILES_DIR:-$HOME/dotfiles}/vendor/tmux-plugins/VERSIONS.txt"
```

### 自動保存されない

- `status` が `on` になっているか
- `status-interval` が 0 になっていないか
- `status-right` を別設定が上書きしていないか（テーマ導入時によくある。※このリポジトリでは autosave の原因にはならない。上の注意点を参照）
- 構成変化時の debounce 保存が走るかは `scripts/tmux_resurrect_debounced_save.sh` のガード（復元中 / lock）を確認

### 自動復元されない

- 自動復元は「tmux サーバー起動時のみ」なので、いったんサーバーを落として起動し直す必要があるケースがある
- 手動復元（`C-t Ctrl-r`）で戻るかを確認する

復元の発火には 2 つのゲートがあり、どちらで落ちても**完全に silent**（`_tmux.conf` の
`@continuum-restore-max-delay` 周辺が設定側の入口）:

- **Gate1（発火窓）**: continuum の `just_started_tmux_server`（vendor continuum.tmux）は「サーバー起動から
  max-delay 秒以内に conf が source された」時だけ restore を発火する。外部（Claude / IDE）の
  `tmux new-session -d` は source が既定 10 秒を超えることがあり（実測: start_time +16 秒）、窓を外すと
  復元不発。このリポジトリでは 60 秒に拡大済み
- **Gate2（他サーバー検知）**: 他の tmux サーバーが居ると `continuum_restore.sh` が restore を、
  `continuum.tmux` が周期 autosave の interpolation 導入を、それぞれ丸ごと skip する。
  **2026-07-30 に判定を vendored patch で置換済み**: 旧判定（vendor helpers.sh の `all_tmux_processes`）は
  `ps | grep '^tmux'` で socket の生存と無関係のため、(a) socket だけ消えた孤児（実例 2026-06-28: 孤児
  scratch 2 台で **17 日間復元不発**）だけでなく、(b) **socket が生きたまま放置された `-L` テストサーバ**
  （実例 2026-07-30: 残骸 9 台で復元不発 + 周期 autosave が一度も起動していなかったと判明）でも恒久 skip
  になる。(b) は reaper の不変条件（生存 socket は絶対に触らない）の正当な対象外で、ps カウント方式では
  構造的に防げない。現判定は「自分が default socket のサーバか」（helpers.sh の
  `on_default_socket_server`。判定式は `scripts/lib/tmux_resurrect_guards.sh` の `tt_on_default_server` と
  同一に保つ）。default 以外のサーバは autosave / auto-restore とも動かない = 上流より安全側
- 後追いの観測: `~/.cache/tt-restore-trigger.log`（conf の [観測] run-shell が conf source ごとに記録）の
  `tmux_procs=N` は旧 Gate2 の入力だった診断値（テスト残骸の検知に今も有用）。復元の開始 / 完了 / 途中死は
  同ログの `restore-start` / `restore-end` / `restore-aborted` 行で追える（2026-07-30 追加。途中死の実例:
  手動復元を popup -E 内で同期実行していたため popup close で restore.sh が殺され 22/29 セッションで
  silent に停止 → runner 分離で根治、`scripts/tmux_restore_runner.sh`）

**KNOWN LIMITATION（緩和済み）**: 発火窓を 60 秒に広げた副作用で、起動 60 秒以内の手動
reload（`C-t R`）が auto-restore を再発火しうる（`just_started` は boot と reload を区別できない）。実害は
起動直後の reload 限定で、既存 pane はプロセス復元 skip によりほぼ冪等。修正案「complete フラグで gate」は
continuum の plugin 再ロード（status-right への interpolation 再設定）まで止めて周期 autosave が silent 死
するため採用不可（バグより悪い）。緩和: `bind R` を `scripts/tmux_reload_confirm.sh` の uptime ゲート経由に
し、発火窓内のリロードだけ gum confirm を挟む（窓外は従来どおり即リロード）。limitation 自体（continuum が
boot と reload を区別できない）は upstream 側に残る

### サーバが突然死んだ（"[server exited]"）— 観測ログの読み方

死因の一次情報は `~/.cache/tt-restore-trigger.log`（タブ区切り、1 行 1 イベント）。主な行種:

| 行 | 書き手 | 意味 |
|---|---|---|
| `conf-source tmux_procs=N` | \_tmux.conf の [観測] run-shell | conf が source された（サーバ起動 or reload）。N は ^tmux プロセス数（テスト残骸の診断値） |
| `session-closed pid=... remaining=N epoch=...` | `tmux_log_session_closed.sh`（同期 hook） | セッションが閉じた。remaining=0 が直近にあれば exit-empty の連鎖 |
| `kill-cmd cmd=... pid=... save=... issuer=...` | `tmux_log_kill_command.sh`（kill-* の alias shim） | 誰が kill したか（発行元プロセスの ppid chain）と直前セーフティ保存の結果。`save=ok` のみ「実際に保存された」を意味し、`rejected-rc<N>`（ガードで拒否）/ `timeout` / `skipped-hold-only` / `no-save-script` は保存されていない |
| `server-death pid=... verdict=... pslog=...` | `tmux_server_watchdog.sh` | サーバ死亡の確定記録。verdict は kill-server-command / kill-session-exit-empty / exit-empty / external-signal-or-crash |
| `server-busy pid=... cpu=...% sample=... ps=... clients=...` | `tmux_server_watchdog.sh` | サーバが CPU を使い切っている窓が続いた（client のコマンドが返らない固まりの疑い）。`sample=` がその最中のスタック、`ps=` が並んでいたプロセス、`clients=` が client ごとの書き込み量・捨てた量・大きさの表（3 秒あけて 2 回。背景で撮り、list-clients が返らなかった回は `status=timeout`、撮らなかったときは `# skipped`、最後まで撮れたら `# done`。読み方は issue 1126）。誤検知もありうる（長い処理で本当に忙しいだけ）。撮った後 600 秒は撮らず、直近 10 組だけ残すので、忙しい時間が長く続くと前の組の `sample=` / `ps=` / `clients=` は消えている。`sample=` のファイルが無いときは sample が失敗している（成否を待たずに行を書く）。窓はループの刻みに合わせて約 6 秒で、検出まで 12〜18 秒かかる |
| `server-busy-missed pid=... cpu=...% blocked=...s` | `tmux_server_watchdog.sh` | watchdog のループが窓の 2 倍以上塞がれていた間（watchdog 自身が止められていた・Mac 全体が詰まっていたなど。health は 5 秒で打ち切るので普通は届かない）、サーバが忙しかった。塞いでいたものが解けた後なので撮らず、cooldown も立てない（まだ忙しければ次の窓で撮る）。固まりがあったことの記録 |
| `snapshot-health timeout secs=N count=C` | `tmux_server_watchdog.sh` | watchdog が回すスナップショットの health の確認が N 秒で終わらず打ち切った（health は tmux に問い合わせるので、サーバが固まっていると返らない）。C は続いた回数。1〜2 回は異常 (ng) にも正常 (ok) にも数えず、3 回続くと `snapshot-health ng` として知らせる |
| `snapshot-health-unbounded reason=...` | `tmux_server_watchdog.sh` | `src/runtimeout/runtimeout` が無い（`no-runtimeout`）か、置いてあるが動かない（`runtimeout-broken`）ので、health の確認を上限なしで待っている（サーバが固まると watchdog ごと止まる）。watchdog はビルドしないので `bin/runtimeout 0 true` で作り、watchdog を張り直す。health を止めている（`TT_HEALTH_CHECK_INTERVAL=0`）ときは出ない |
| `watchdog-bad-env var=... fallback=...` | `tmux_server_watchdog.sh` | 数の環境変数（`TT_BUSY_*` など）が数字だけでないか範囲の外だったので、`fallback` の値で動いている（値そのものは書かない） |
| `scratch-popup-start client=... session=... size=WxH term=... tty=... key=... shell=...` / `scratch-popup-end client=... (rc=N か signal=HUP / TERM) shell=...` / `scratch-popup-close-key client=... key=...` | `tmux_scratch_popup.sh` → `tmux_scratch_popup_log.sh` | scratch の popup の開閉（issue 1098）。start の `client=` `session=` は popup を開いた外側のクライアントとそのセッション、`tty=` は popup の中の pty（`list-clients` の scratch のクライアントの `client_tty` と同じ字面）、`key=` は開いたキー（`t` か `C-t`）。end の `rc=` は中の attach が終わった（detach など）、`signal=` は外側のクライアントが先に消えた（Terminal の窓を閉じた）。end で外側が見つからなければ `client-gone`。close-key は popup の中で `C-t t` を押した（`client=` は中のクライアント）。start と end は同じ `shell=` で組にする。書き手は背景で動き、書いた時刻で打刻するので、開いてすぐ閉じると start が end より後に並ぶことがある。end が無い start は、まだ開いている popup |
| `restore-start` / `restore-end` / `restore-aborted` | pre/post-restore-all hook・`tmux_restore_runner.sh` | 復元の開始 / 完了 / 途中死（reason 付き）。自動・手動の両経路が書く |
| `restore-manual-begin` / `restore-skipped reason=...` | `tmux_restore_runner.sh` | 手動復元の起動と、単一実行ガードによる skip |
| `periodic-save-begin` / `periodic-save rc=...` | `tmux_periodic_save.sh` | 周期スナップショットの駆動開始と各回の結果 |
| `periodic-save-aborted` / `watchdog-aborted`（`reason=lock-failed`） | `tmux_periodic_save.sh` / `tmux_server_watchdog.sh` | 状態ディレクトリに lock を作れず装置を張れなかった。**この行が出た後、その装置は不在**（先任が生きているだけの正常な退避は無音なので、この行とは別物） |
| `regression-blocked prev_sessions=...` | 保存 wrapper の退行ガード | 貧弱な保存による last 上書きを拒否した |
| `save-skipped reason=...` | 保存 wrapper (`tmux_resurrect_save.sh`) | 保存しなかった理由。`real-save-not-executable`（upstream の save.sh を実行できない）/ `lock-timeout`（先任の保存の lock を待ち切れなかった。`owner=` は見えた持ち主）。呼び出し元には rc=1 を返す。第 2 サーバ（default 以外の socket）からの保存は lock を待たず、この行も書かずに退く |
| `debounced-save skipped reason=...` | `tmux_resurrect_debounced_save.sh` | 構成変化の保存を捨てた理由。`token-write` / `token-mv`（debounce の token を書けない）/ `save-script-unset-or-not-executable`（保存の wrapper が未設定か実行できない）。復元中・hold だけ・第 2 サーバでの見送りは正常なので書かない |

`pid=` と `epoch=` は watchdog の死因分類が読む唯一のキー（サーバ世代の同定と時間窓判定）。
これが無い行は分類に使われず、判定は安全側（外因扱い）に倒れる。

クライアント側の終了文言でも切り分けられる（3.7b 実測）: `[server exited]` = コマンド kill または
SIGTERM（両者は文言では区別不能 → kill-cmd 行の有無で判別）、`[exited]` = exit-empty、
`[server exited unexpectedly]` = クラッシュ。

**損失窓の実際**: kill 経路は shim が kill 直前に保存を走らせるため、`save=ok` が記録された場合に
限り損失窓ゼロ。保存が bounded-wait（既定 20s）を超えた場合やガードに拒否された場合
（復元中・hold のみ・退行）は保存されず、周期保存（既定 15 分）+ 構成変化時の debounce 保存の
鮮度に落ちる。シグナル直撃・クラッシュ経路も同様にこの 2 つがカバーする。

**外因死の捜査の限界**: pslog は死亡「検知後」（最大 `TT_WATCHDOG_INTERVAL` 遅れ）の撮影なので、
シグナルを撃って即 exit した短命な送信元は写らない。macOS はシグナル送信元を記録しないため、
そこは原理的な限界（長寿命の祖先プロセスは写る）。確実に追う必要が出たら `sudo eslogger signal`。

### 保存ファイルが空 / 壊れている

- 複数の保存経路が直列化されているか（`@resurrect-save-script-path` が `scripts/tmux_resurrect_save.sh` を指しているか）を確認
- `tmux show -gv @resurrect-save-script-path`

### window 名が pane_title に追従しない（コマンドを打っても名前が変わらない）

window 名の追従は `automatic-rename-format '#{pane_title}'`（\_tmux.conf）が担うが、
`automatic-rename` は per-window option で、tmux 仕様により `rename-window` /
`new-window -n` / rename エスケープシーケンスのどれかを受けた window は個別に off になる。
off の window は pane_title が更新されても名前が固まり、**resurrect が per-window の
automatic-rename を save/restore するため off がサーバ再起動を跨いで永続化する**。

診断と修復（意図的に `new-window -n` で命名している window があるなら awk 側で除外する）:

```sh
# off の window を列挙
tmux list-windows -a -F '#{session_name}:#{window_index} auto=#{automatic-rename}' | grep 'auto=0'
# per-window option を unset して global の automatic-rename on に戻す
tmux list-windows -a -F '#{session_name}:#{window_index} #{automatic-rename}' \
  | awk '$2==0 {print $1}' \
  | while read -r w; do tmux set-option -w -u -t "$w" automatic-rename; done
```

修復後に保存を一度走らせ（C-s）、保存ファイルへ off が焼き直されていないことを確認する。
実例 (2026-07-27): OSC 2 移行 (6f33690, 2026-06-10) 以前の旧実装が `\033k` で直接リネーム
していた時代の off が resurrect 経由で 400 世代以上に残存し、restore のたびに固着が再発
していた。live の unset + 全世代ファイルの `off` → `:` 除染で解消。再発した場合は legacy
ではなく生きた rename 経路（手動 `,` や pane 内ツールの `tmux rename-window`）が存在する
証拠なので、`set-hook -g after-rename-window` で発生源を観測する。

## 参考リンク

- [tmux-resurrect](https://github.com/tmux-plugins/tmux-resurrect)
- [tmux-continuum](https://github.com/tmux-plugins/tmux-continuum)
- [TPM - Tmux Plugin Manager](https://github.com/tmux-plugins/tpm)（vendor には同梱しているが、標準構成ではプラグインマネージャとしては未使用）
