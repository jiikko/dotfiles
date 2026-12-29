# userdirs

道具ごとの設定の置き場を 1 か所で決める module (issue 777)。

- `ConfigBase(home)` — 置き場の根 (`$XDG_CONFIG_HOME`、未設定なら `<home>/.config`)。相対パスの `XDG_CONFIG_HOME` は無視する (XDG の仕様どおり)
- `ConfigDir(app)` — `$XDG_CONFIG_HOME/<app>`、未設定なら `~/.config/<app>`
- `CacheDir(app)` — `$XDG_CACHE_HOME/<app>`、未設定なら `~/.cache/<app>` (相対パスの `XDG_CACHE_HOME` は無視する)
- `StateDir(app)` — `$XDG_STATE_HOME/<app>`、未設定なら `~/.local/state/<app>` (相対パスの `XDG_STATE_HOME` は無視する)
- `ConfigFile(app, name, legacy)` — 設定ファイルの置き場。前の置き場 (`legacy`) にだけあれば 1 回移してから返す。移せなければ前の置き場を返す
- `MoveIfMissing(old, new)` — 置き場を変えたときの 1 回きりの引っ越し (新しい方に無く古い方にあるときだけ rename。上書きしない)

使う module は `scripts/go_module_consumers.sh userdirs` で出す (置き場は `~/.config/<道具の名前>`)。
道具ごとのテスト用の差し替え (`TREEFILER_CONFIG_DIR` / `MAC_LAN_MANAGER_CONFIG_DIR`) は各道具が持ち、差し替えているときは引っ越さない。
