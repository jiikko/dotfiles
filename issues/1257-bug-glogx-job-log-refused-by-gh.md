# 1257 (bug): glogx の job の詳細で、成功した job のログが出ない (gh がログの出力を断る)

起票日: 2027-01-01

## 概要

glogx は CI の job の詳細 (job を選んで開くポップアップ) にログを出す。
ログを取るコマンドは `gh api repos/<owner>/<repo>/actions/jobs/<id>/logs`。
gh 2.101.0 は、応答に端末の制御文字が入っていると、`--allow-escape-sequences` を付けない限り出力を断る (rc=1・標準出力は 0 バイト)。
GitHub Actions のログは色の制御文字を含むので、この取得は毎回失敗する。
失敗していない job で annotations が無いと、glogx はこのログを出そうとするので、詳細の代わりにエラーが返る。

## 詳細

### 実測 (2027-01-01。`gh version 2.101.0 (2026-09-15)`、repo は jiikko/dotfiles)

標準出力・標準エラー・rc を分けて取った。job 164370883789 は成功した Tests の job、164349789522 は失敗した Tests の job。

| 打ち方 | rc | 標準出力 | 標準エラー |
|---|---|---|---|
| `gh api repos/jiikko/dotfiles/actions/jobs/164370883789/logs` (glogx の打ち方) | 1 | 0 バイト | 99 バイト。`the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway` |
| 上に `--allow-escape-sequences` を足す | 0 | 229072 バイト (2074 行。ESC を含む行は 1520) | 0 バイト |
| `gh run view --job 164370883789 -R jiikko/dotfiles --log` | 0 | 353266 バイト (ESC を含む行は 0) | 0 バイト |
| `gh run view --job 164349789522 -R jiikko/dotfiles --log-failed` (失敗した job の経路の打ち方) | 0 | 22179 バイト (ESC を含む行は 0) | 0 バイト |

- 1 行目の打ち方は、ほかの 3 つの job でも同じ結果だった
  - 成功した job: Issues の 164359450321・Lint の 164360463970
  - 失敗した job: 164349789522
- `gh run view` の 2 つの出力には、制御文字が残っていない (ESC を含む行が 0)

### glogx の関数で起こした結果 (同じ日。本物の gh で `gitdata.FetchJobDetail` を呼ぶ使い捨てのテスト)

| job | annotations | 返ったもの |
|---|---|---|
| 164370883789 (Tests。成功) | 0 件 | 0 行と `GHError` (種類は `GHOther`)。警告の文は「glogx: CI 状態の取得に失敗しました: the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway」 |
| 164359450321 (Issues。成功) | 0 件 | 同じ |
| 164360463970 (Lint。成功) | 10 件 | 33 行 (step の一覧と annotations)。エラーなし |
| 164349789522 (Tests。失敗) | 1 件 | 16 行。エラーなし |

### 通る経路と通らない経路 (`src/glogx/internal/gitdata/github.go`)

- 失敗していない job (`check.State != StateFailure`) では、`FetchJobDetail` が annotations の取得と並べて `fetchJobLogTail` を呼ぶ
- `fetchJobLogTail` が、上の表の 1 行目の打ち方をする
- annotations が 1 件でもあれば、annotations を出してログの結果は (エラーも) 捨てる。だから、annotations の付く job では表に出ない
- annotations が無いと、ログのエラーをそのまま返す (`classifyGHError`。標準エラーに認証・rate limit の語が無いので `GHOther`)
- `FetchJobDetail` のコメントの実測 (2026-07-25) では、成功した job は 10 件中 10 件が annotations 0 件だった。成功した job のほとんどは、このエラーを返す経路を通る
- GitHub Actions の job でないもの (`check.CheckID == 0`) は、gh を呼ばずに断りの 1 行を返すので関係しない
- 失敗した job で annotations が無いときは、`fetchFailedJobLogTail` (`gh run view --job … --log-failed`) を使うので通る
- 「失敗していない job」には、走っている途中の job (`StatePending`) と、取り消し・skip の job (`StateNeutral`) も入る。
  `FetchJobDetail` の中のコメントは、走っている途中の job ではログがまだ取れず、この取得が失敗することを見込んでいる (annotations があれば、その失敗は捨てる)。
  annotations が 0 件なら、その失敗もエラーとして返る。これは上の拒否とは別の失敗で、フラグを足しても残る。走っている途中の job と skip の job で実際に何が返るかは、確かめていない

`fetchJobLogTail` のコメントには 2026-07-25 の所要の実測 (1.16〜1.31 秒) があるので、その時点では取れていた。gh のどのバージョンから断るようになったかは確かめていない。

### 画面での見え方 (コードを読んだ範囲。実際の画面では確かめていない)

- `src/glogx/browse_ci.go` の `onJobDetail` は、返ったエラーを共有の警告 (`m.ghErr`) に入れる
- `src/glogx/internal/commitview/job_detail_overlay.go` の `JobDetailOverlay.Receive` は、取得に失敗すると開いていたポップアップを閉じる
- だから、成功した job の詳細を開くと、ポップアップが閉じて上の警告の文が出るはず。この警告は、次の gh の取得 (CI の状態など) が成功すると消える (`Receive` のコメント)
- `Y` (詳細のコピー。`copyJobContext`) は、詳細をまだ取っていなければ同じ取得を起こす。取得に失敗すると何もコピーしない (`onJobDetail`)

### テストで見えなかった理由

`src/glogx/internal/gitdata/github_test.go` の偽の runner は、`actions/jobs/7/logs` を含む呼び出しに素の文字列を返す。本物の gh が断る挙動を模していないので、フラグの無い打ち方のままテストは緑になる。
同じ拒否は、CI のログを読む `scripts/ci_test_shard.py` でも起きた。
そちらは `--allow-escape-sequences` を足して直してある (retro [1254](done/1254-retro-ci-speedup-2026-12-31.md) の「踏んだこと」の 4)。
repo の中で job のログを `gh api` で取るのは、この 2 か所だけ (2027-01-01 に `actions/jobs/…/logs` を grep)。

## 対応方針 (候補。この issue では直していない)

1. **`fetchJobLogTail` の `gh api` に `--allow-escape-sequences` を足す** (推奨)。速さと色は今のまま。
   ログの行は、`logTail` が 1 行ずつ `term.SanitizeDetailLine` (`src/termsafe` の `DetailLine`) に通す。
   色 (SGR) のほかの制御文字はそこで落ちるので、gh が止めようとしている制御文字は端末に届かない。
   クリップボードへ入れる文は、さらに `term.StripANSI` を通る (`src/glogx/browse_ci.go` の `copyJobContextLines`)。
   `v` (詳細を nvim で開く。`openJobLogInEditor`) に渡す文も、`logTail` を通った行を `jobLogText` (`term.StripANSI`) に通したもの。
   このフラグを知らない古い gh では、`unknown flag` で落ちるはず (確かめていない)。古い gh でも使えるようにするなら、フラグを付けて打ち、フラグを知らないと言われたときだけ付けずに打ち直す。
   取れるようになった後に出うる別の欠け (今は起きていない): `logTail` は、タブで 3 つに分かれる行の前の 2 欄を捨てる (`gh run view --log` が付ける job と step の欄を落とすため)。
   REST の生のログにタブが 2 個以上ある行があると、その行の前が欠ける。2027-01-01 に取ったログ (2074 行) では 0 行だった
2. `gh run view --job <id> --log` に替える。gh 2.101.0 で通るが、run の全部のログを取るので 1 秒ほど遅く (`fetchJobLogTail` のコメントの実測: 2.14〜2.25 秒 対 1.16〜1.31 秒)、色も消える

どちらでも、偽の runner を本物に合わせる: フラグの無い `…/logs` の呼び出しには、上の実測の rc と標準エラーを返して落とす。フラグを付けて呼んだことを assert する。
同じ拒否を模した偽の gh は、`tests/selftest/test_ci_test_shard.sh` にある。

## 受け入れ条件

- [ ] 成功した job (annotations 0 件) の詳細に、ログの末尾が出る。本物の gh で 1 回確かめる (関数の段と、画面の両方)
- [ ] 偽の runner が、フラグの無い `…/logs` の呼び出しを、本物と同じ rc と標準エラーで落とす。フラグを外す変異でテストが赤くなる
- [ ] 色のほかの制御文字を含むログの行が、画面・`Y`・`v` のどこにも制御文字のまま出ない (今ある `SanitizeDetailLine` のテストで足りるかを先に確かめる)
- [ ] 走っている途中の job と skip の job の詳細を開いたときに何が返るかを本物で 1 回見て、この issue で直すか、別の issue に分けるかを書く
- [ ] `src/glogx/README.md` の、ログを取るコマンドの記述を実装に合わせる

## 関連ファイル

- `src/glogx/internal/gitdata/github.go` (`FetchJobDetail`・`fetchJobLogTail`・`fetchFailedJobLogTail`・`classifyGHError`・`logTail`)
- `src/glogx/internal/gitdata/github_test.go` (偽の runner)
- `src/glogx/browse_ci.go` (`onJobDetail`・`copyJobContext`・`copyJobContextLines`・`openJobLogInEditor`・`jobLogText`)
- `src/glogx/README.md` (job の詳細の節。ログを取るコマンドを書いている)
- `src/glogx/internal/commitview/job_detail_overlay.go` (`JobDetailOverlay.Receive`)
- `src/termsafe/termsafe.go` (`DetailLine`)
- `scripts/ci_test_shard.py` (同じ取得。フラグを付けてある)

## 進捗

- 2027-01-01 起票 (retro 1254 の 4 で見つけた拒否が、glogx にもあると分かった)。gh の打ち方と関数の段で再現した。画面では確かめていない。未着手
- 2027-01-01 反証レビュー (sonnet 1 体・読み取りだけ)。この issue への指摘は 4 件 (P2 が 2・P3 が 2)。4 件ともコードで確かめて本文に足した
  - P2 走っている途中の job は、フラグを足しても失敗が残る: `FetchJobDetail` の分岐とコメントで確認。「通る経路と通らない経路」に書き、受け入れ条件で扱いを決めることにした
  - P2 受け入れ条件の節が無い: 足した
  - P3 出力の経路に `v` (nvim で開く) が抜けている・関連ファイルに README が無い: 足した。`v` も `logTail` を通った行を使うので、安全の根拠は変わらない
  - P3 直した後に出うる別の欠け (`logTail` がタブで分かれる行の前の 2 欄を捨てる): 方針 1 に書いた。今のログでは 0 行
  - レビューが反証できなかったもの: 実測の数 (99・229072・2074・1520・353266・22179 と、ESC を含む行が 0)・関数の段の結果・分岐と画面の読み・
    安全の根拠 (画面・`Y`・`v` とも `logTail` を通る。`FetchJobDetail` の本番の呼び出しは 1 か所)・job のログを `gh api` で取るのは 2 か所だけ・同じ問題の issue が無いこと
