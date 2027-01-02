# src/archive/ — 使うのをやめた module の置き場

ここに置いた module は凍結していて、ビルドと検査の対象から外している。コードを読み返すためと、戻すときの元として残している。

## ここに置くと起きること

- root の Makefile・CI・lint は `src/*/go.mod` で module を見つけるので、1 段深いここは対象にならない (lint・テスト・`make test-module`・CI の lane が無い)
- `scripts/go_packages_index.sh` は `src/archive/` の下を索引に入れず、入れ子の module としても落とさない (`src/PACKAGES.md` に出ない)
- `dupscan` はここのコードも読む。ここの関数を別の module へ写すと、`dupscan gate` が新しい写しとして止める
  (`.dupscan.json` に `src/archive/**` のパスの除外を足しても止まる。除外の下の単位も、比べる相手には残る作り)
- 共有の module (tuikit など) を変えても、ここの module は追従させない。go.mod の `replace … => ../<dir>` は移す前のままなので、この場所ではビルドできない
- repo 全体のファイルを歩く検査 (`scripts/check_comment_provenance.sh`・`scripts/check_test_sleeps.sh` など) は、ここのファイルも見る。
  ここのファイルが原因で赤くなったら、コードを直さず、その検査の対象から `src/archive/` を外す

## 置いてあるもの

| module | 移した日 | 理由 | 一緒に消したもの | 各マシンに残るもの |
|---|---|---|---|---|
| `slack-bbs` (購読した Slack のチャンネルを話題ごとに組み直して読む CLI。issue 706) | 2027-01-02 | 使うのをやめた (issue 1263) | `bin/slack-bbs`・skill `slack-bbs` とその eval・`.github/workflows/src_slack-bbs.yml`・`docs/glogx-ui-guide.md` の slack-bbs の行 | `~/.cache/slack-bbs/` (Slack の本文と分類のキャッシュ)・`~/.config/slack-bbs/` (購読の一覧)・`~/.claude/skills/slack-bbs` の切れた link (`./setup.sh` が消す)・`src/slack-bbs/` (git の管理外のビルドの成果物だけが残った dir。`./setup.sh` が知らせる) |

## module をここへ移すとき

1. `git mv src/<name> src/archive/<name>` (中身は書き換えない。rename だけにすると `git log --follow` で履歴を追える)
2. その module の入口を消す: `.github/workflows/src_<name>.yml`・`bin/<name>` (と root の Makefile の `ZSH_SYNTAX_FILES` の行)・skill と `_claude/CLAUDE.md` の skill の一覧の行
3. `git grep <name>` で、archive の外に残った名指し (文書・README の表・例に使っているテスト) を直す。`src/README.md` の行は上の「置いてあるもの」へ移す
4. `scripts/go_packages_index.sh` で `src/PACKAGES.md` を作り直す
5. `make test-lint test-unused-excluding-tests test-dupscan-gate` を回す
6. 統合の後も各マシンの checkout には `src/<name>/` が残る。中身は launcher の置いたバイナリと `.autobuild.*` で、git の管理外なので pull では消えず、
   `git status` に untracked で出る。`./setup.sh` が最後の段でその dir と中身を知らせる (`scripts/warn_archived_module_leftovers.sh`)。
   成果物だけなのを見て、人が消す (自動では消さない)。skill を消したなら、`~/.claude/skills/<name>` の切れた link も `./setup.sh` が消す

## 戻すとき

1. `git mv src/archive/<name> src/<name>`
2. 移した commit (`git log --oneline --diff-filter=A -- src/archive/<name>/go.mod`) を `git show --stat` で見て、一緒に消したものを戻す
3. `go mod tidy` を打ち、共有の module の今の API と依存のバージョンに合わせて直す (tuikit を使う module は、x/ansi・bubbletea などを tuikit と同じバージョンにする。`tests/scripts/test_tuikit_consumers_aligned.sh`)
4. 上の「置いてあるもの」の行を `src/README.md` の一覧へ戻す
