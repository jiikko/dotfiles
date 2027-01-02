## 対象プラットフォーム

- **macOS のみ。Linux はサポート対象外** (2026-08-28 決定 / issue 133)。CI も macOS runner で回す
  (例外は issue の整合を見る `.github/workflows/issues.yml` だけ。ubuntu で回す。ユーザー決定 2026-12-23 / issue 1225)
- したがって **BSD 側の書き方で構わない**。「GNU でも動くように」という理由だけで分岐を足さない
- GNU 方言を要求する検査・ラッパーは置かない (正しい macOS の書き方を弾く側に回る)
- macOS に `timeout(1)` は無い。**時間の上限付き実行は `bin/runtimeout`** (子孫ごと止める。スクリプト・テストからは
  `bin/lib/runtimeout.sh` で解決する)。背景起動 + kill の手組みや `gtimeout` を新しく書かない (issue 640 で寄せた。
  `timeout` / `gtimeout` / `( sleep; kill ) &` は `make test-lint` が落とす。`kill -0` で回す待ちの手組みは字句で決まらないのでレビューで見る)
- **残るのは「バージョン」の差**。CI runner の `/bin/bash` は 3.2、開発機は Homebrew の 5 系。
  workflow 側で brew の bash を PATH 先頭に出して揃えている。新しい workflow を足すときは同じ手当てが要る
- bin のスクリプトの定型は手で書かない (issue 775): 秒数などの整数の引数の検査は `bin/lib/uint.sh` の `uint_ok`
  (`[!0-9]` は bash 3.2 の ja_JP で全角数字を通す)、自分の実体の置き場 (symlink 越し) は `readlink -f "$0"` (BSD の readlink も持つ)、
  cwd の repo を相手にする道具の起動直後に継承した GIT_DIR などを外すのは `bin/lib/git_location_env.sh` の `git_location_env_unset`
  (一覧を手で写さない。git の `--local-env-vars` から取る)、
  本体の checkout のパスは `bin/main-checkout` (common-dir の親を取らない。submodule では checkout ではない)

## ドキュメント

- **設計判断・仕様・調査記録は `docs/`**（索引は [`docs/README.md`](docs/README.md)）。触る前に読む制約
  (glogx の bubbletea v2 / テーマ色の定数 / tmux のセッション永続化) と、glogx の画面の契約がここにある。
  **新しく足したら索引に 1 行足す**（載っていない文書は存在を知っている人にしか届かない）

## `devtool/` (別の repo へ切り出す前提の道具)

- repo や CI から呼ばれる開発の道具は `devtool/` に置き、**devtool/ の外を参照しない** (依存は dotfiles → devtool の向きだけ。`make test-devtool-boundary` が止める)。dotfiles の道具は `bin/devtool-run` が環境変数で渡し、テストは `tests/devtool/` に置く。約束の正本は [`devtool/README.md`](devtool/README.md) (epic issue 1091)

## `src/` の Go を書くとき

- **新しい関数 (helper・値を組み立てる関数・テストの helper) を書く前に `dupscan index` で既にあるものを引き、commit の前に `make test-dupscan-gate` を回す** (skill dupscan の 1・3 節)。
  dotfiles の `src` には module をまたいだ写しが多い (issue 900 の較正)。同じ gate は `make test-full` と、`src/` の Go を変えた差の `make test` (`test-dupscan-gate`。base は upstream との merge-base、detached の worktree では origin/HEAD) と
  CI (`.github/workflows/dupscan-gate.yml`。base は master で最後に成功した run の commit なので、赤の後に push を重ねても、その間に入った写しを数え続ける) でも走り、module をまたいだ写しも落とす。
  make と CI の gate は節の下限を 12 に下げて回す (`Makefile` の `DUPSCAN_GATE_MIN_NODES`)。`-min-nodes` を渡さない `dupscan gate` は下限 20 で、書かれた時点の小さい写しを通す (issue 1034)
  `src/` の `.go` を Write / Edit すると hook (`_claude/hooks/suggest-dupscan-for-go-edit.sh`) が session に 1 回案内する
- **画面を占有する道具 (glogx・treefiler) で失敗を捨てて続けるときは、`oplog.WarnErr` / `Warn` で残す** (`src/oplog/README.md`)。error の文面が開いているファイルの中身を含みうるなら `Failure` を使う

## 何をどこに書くか

| 置き場所 | 書くもの | 書かないもの |
|---|---|---|
| コード | How (どう実現するか) | — |
| テストコード | What (何を満たすべきか。テスト名と assert で仕様を言う) | 実装の手順をなぞるだけの名前・コメント |
| コミットログ | Why (なぜこの変更をしたか) | — |
| コードコメント | Why not (なぜ素直な別の書き方をしないか・何を壊すから避けたか) | 何をしているかの説明 (コードを読めば分かる)、変更の経緯・レビュー指摘の番号 (コミットログへ) |

- コメントに「以前は X だった」と書きたくなったら、X が今も選ばれうる書き方なら「X にしない。X だと〜が壊れる」に直し、そうでなければ消してコミットログへ回す
- 外部の制約・実測値・却下した指摘の再提起条件は Why not に含める (`~/.claude/rules/pending-issue-rationale-in-code.md`)
- コメントの経緯・出所の語は `make test-lint` の `test-comment-provenance` (`scripts/check_comment_provenance.sh`) が止める (語彙と検出しない形は script 冒頭)。書いた直後には PostToolUse の hook (`_claude/hooks/comment-provenance-on-edit.sh`) が、そのファイルだけを数えて知らせる。
- 識別子を禁じるコメント (「`X` にしない」) を書いた直後には、PostToolUse の hook (`_claude/hooks/why-not-names-code-on-edit.sh`) が X をコードで使う他の箇所を知らせる。fix / ux の commit で、別の箇所が既に使う識別子を足したときは `inject-dupscan-candidates-on-commit.sh` が知らせる (`lib/copied_knowledge.py`)。どちらも止めない。検出しない形は各 lib の冒頭
  hook は Edit / Write にしか掛からない。Bash (`cat >>`・python) で書いたコメントは、commit の前に `scripts/check_comment_provenance.sh --list <path>` を自分で打つ (retro 1030)

## `_claude/` (Claude Code 設定の正本) を触るとき

- **`## やること / やらないこと` と `## 関連` は、ルール節に無いものだけを置く**。
  前者は `## ルール` 節の逐語言い換えになりやすく、後者は相互リンクの網になりやすい。
  2026-09-03 にはこの 2 節が全体の 27% (691 行) を占め、節を指す参照は 0 件だった (要約としての価値しか無い)。
  2026-12-02 は 103 行 (見出しを含む空でない行。全体は 2377 行) まで減ったが、`やること` 系は 5 ファイルに残っている。
  - ✓/✗ に残すのは「ルール節に書いていない独立した規範」だけ（実照合すると 6 本で 6 件あった。
    節ごと消して規範を捨てる形にはしない — 残る規範はルール節の該当項へ併合してから節を削る）
  - `## 関連` に挙げるのは**発動点が違う姉妹ルール**と一次情報の在り処だけ。テーマが近いだけの
    リンクは足さない
  - 節が残り 1〜2 行になるなら節自体を廃止する。**触ったファイルで順次適用**する（一括改変はしない）
- `_claude/rules/*.md` は `~/.claude/rules/` に link され、**毎セッション起動時に全文読まれる**。本文は規範だけにし、なぜ・起源・実例は同名の `_claude/rules-rationale/<name>.md` に置く (起動時には読まれない。ルールを疑う・改訂するときに読む)
- `_claude/rules-checklists/<name>.md` も起動時には読まれない。開かれるのは、rule や CLAUDE.md に書いた発動点 (「〜のときは checklist の〈節〉を Read する」) に来たときだけ。
  **checklist の節へ項を足すときは、その節を開かせる発動点が、足す項を使う時点より前に来るかを確かめ、来なければ発動点も同じ変更で足す**
  (retro 1274: バージョンを選んで承認を求める時点で使う項を、commit を作るときに開く節へ足した。反証レビューの指摘を受けて、発動点に「バージョンを選ぶ」を足した)
- 特定のファイル種別に触れたときだけ発火してよいルールは frontmatter `paths:` で条件ロードにする (例: `no-comment-line-starting-with-shellcheck.md`)。`paths` は一致するファイルの Read・Write・Edit で発火する (2.1.334 で headless の A-B を実測、2026-12-03。測り方は `_claude/skills/claude-md-compact/paths-probe.sh`)。2026-08-27 のバージョンでは Write で発火しなかったので、バージョンに頼る設計の前に測り直す。行動で発火するルール (commit / tmux / テスト作法) は、ファイルに触れずにその行動へ進む経路があるので無条件のまま置く
- rule / hook / skill / agent / command を足すと、per-file link なので `~/.claude/` に link が張られるまで Claude Code から見えない。**link の漏れは SessionStart hook (`_claude/hooks/claude-links-sync.sh`) が次のセッション起動時に自動で補う** (欠けているときだけ `scripts/claude_links.sh apply` を回し、揃っていれば無言)。**すぐ使いたいときは `scripts/claude_links.sh apply` を手で叩く**。hook は張るだけで消さない: ファイルを**消した / 改名した**ときの旧 link (dangling) と、実ファイルや他ツールの link との衝突は `./setup.sh` が担う (issue 160)。漏れは `make test` (tests/claude/test_claude_links_complete.sh) も検出する
- **規範を常時ロードの場所 (`_claude/CLAUDE.md` / `_claude/rules/`) から hook の条件付き注入へ移すときは、
  常時ロード側に「注入された規約に従う」義務を 1 行残す**。hook の出力は背景情報 (`<system-reminder>`) として届き、
  CLAUDE.md と同じ拘束力を持たない (issue 401 の `_claude/issue-rules.md` がこの形)
- **mods (関数 hook の plugin) は `_claude/mods/<name>/`**。読み込み・経路・テストの約束は [`docs/claude-mods.md`](docs/claude-mods.md)。link は張らない (settings の `env` の `CLAUDE_CODE_PLUGIN_DIRS` が `~/dotfiles/_claude/mods` を直接読む)
- **hook だけは例外で、link されていなくても動く**。hook の起動経路は `_claude/settings.json` の `command` **だけ**で、そこには dotfiles の実体パス (`~/dotfiles/_claude/hooks/...`) を書いている。起動時の `$0` も dotfiles 側だった (実測 2026-09-02 / issue 142)。**新しい hook を足して setup.sh を忘れても hook は動く** (テストは赤くなる)。
  ただし `~/.claude/hooks/` の link は消さない: 2.1.257 のバイナリには `.claude/hooks` の文字列が 0 件だったが、2.1.334 には「hook のスクリプトを `~/.claude/hooks` へ移す」よう案内する文 (hook が何を実行するかを確かめる処理) が入っている。どの経路で出るか・dotfiles の実体パスがその確認で通るかは未確認 (2026-12-02)
