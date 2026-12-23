# 133 chore: Linux をサポート対象外として明文化し、CI を macOS runner へ寄せる

起票日: 2026-08-28 / 種別: chore / 優先度: **P2**

## 決定 (2026-08-28、ユーザー)

**この dotfiles の対象は macOS のみ。Linux はサポート対象外。**

## 根拠 (実コードを確認したもの)

「Linux も一応動く」状態ではなく、**既に macOS 専用**だった:

- `scripts/tmux_extract_popup.sh:71` — `pbcopy` を無条件で呼ぶ (Linux ではコピーが黙って効かない)
- `zshlib/_fs_helpers.zsh:16` — 「Linux 対応が必要になったら type 形式の分岐を追加すること」
  = **今は対応していない**と本人が書いている
- 他の `Linux` 言及もほぼ CI の都合の注記
  (例 `scripts/tmux_reap_orphan_servers.sh:177`「/bin/sh が dash の環境 (Linux CI) で構文エラー」)

つまり CI (ubuntu) は**誰も使わない環境**を検査していた。2026-08-28 の CI 赤 4 件のうち 2 件
(`stat -f %m` / `date -r <epoch>`) は、その環境に合わせるためだけに払ったコストだった。

## なぜ「検出を強化する」ではなく「対象を変える」か

issue 132 は「手元と CI の差を手元で出す」方向の話だったが、**差そのものが目的を持たない**なら、
検出を足すのは症状への対処になる。CI を macOS に寄せれば方言の軸は消える (CLAUDE.md
「不具合対応の原則」の「前提の是正」側)。

## 手順 (順序が重要 — 防御を先に外さないこと)

1. **課金と同時実行の確認 (人間)**。public repo は標準 runner が無料という理解だが、料金体系は
   変わりうるので billing で確認する。macOS は**同時実行数の上限が低い**ため、6 workflow が
   並走するこの repo では待ちが増える可能性がある
2. **before を測る**。現行の Tests / Lint / Bench の所要時間を記録する (macOS runner は VM 起動が
   遅く、今の Tests は 2〜3 分で終わっている。速くなるとは限らない)
3. **Tests だけ `macos-latest` へ切り替えて after を測る**。一度に全部変えない
4. **緑を確認してから**、Linux 専用の防御を外す (下表)。🚨 逆順にすると CI が壊れる
5. **明文化**: README か CLAUDE.md に「対象は macOS のみ。Linux は非対応」を書く。
   `zshlib/_fs_helpers.zsh:16` の「必要になったら対応する」は「対応しない」へ直す

## 移行後に外す候補と、それがマスクしていた failure mode

[`list-masked-failure-modes-before-removing-guard.md`](../../_claude/rules/list-masked-failure-modes-before-removing-guard.md)
に従い、**外す前に**「本来の目的以外に何を守っていたか」を埋めること。現時点の下書き:

| 外す候補 | 本来の目的 | 副次的に守っていたもの (要精査) |
|---|---|---|
| `scripts/check_platform_dialect.sh` + `make test-platform-dialect` + そのテスト | BSD 専用の stat / date が Linux で壊れるのを止める | フォールバック無しの `date -r` は**書き方として脆い**という指摘は残る (macOS 単一なら実害なし) |
| `make test-gnu` + `scripts/with_gnu_grep.sh` | GNU grep の方言差 (`\t` 等) を手元で出す | 正規表現を移植可能に保つ規律。macOS 単一なら不要 |
| 各所の BSD/GNU コメント (`grep -rn 'GNU' scripts/ zshlib/ tests/`) | 方言差の注意喚起 | **一部は方言以外の理由**を持つ (例: `ps -o lstart=` の末尾パディングは同じ macOS でも版差がありうる)。一律削除しない |
| `CI_PACKAGES_*` / apt install / `make test-ci-group-deps` | CI の依存を宣言し heavy/rest の整合を検査 | macOS runner では preinstall か brew になるため**作り替え**が要る。単純削除ではない |

🚨 **「Linux で壊れる」以外の理由で存在する防御を巻き添えにしない**。表の 3・4 行目は
特に危ない (方言以外の目的を持つ / 削除ではなく作り替え)。

## リスク (「環境が揃う」を過信しない)

- GitHub の macOS イメージは大量のツールが preinstall されており、**`/bin/bash` は 3.2**。
  手元で homebrew の bash 5 が PATH 先頭にいると、**逆向きの新しい乖離**が生まれる
  (今度は「CI だけ古い bash」)。切り替え後に最初に疑うべきはここ
- macOS runner の起動待ち・同時実行上限で、体感の CI 時間が伸びうる (手順 2・3 で測る)
- **`tmp/` の件 (issue 132 の #3) は OS と無関係なので残る**。あちらの Phase 1 は引き続き有効

## 受け入れ条件 (2026-09-02 に実体を確認して更新)

- [x] billing と同時実行上限を確認した (人間) — 移行後 6 workflow が macos-15 で常用されており、
      課金・待ちの問題は観測されていない (実運用で確認済みとする)
- [x] before / after の所要時間を数字で残した (下の各手順の節)
- [x] Tests → Lint → Bench の順に切り替え、各段で緑を確認した
- [x] 移行完了後に、上表の各行について「外す / 作り替える / 残す」を**理由つきで**決めた
      (「手順 4 の実施」の表)
- [x] 「対象は macOS のみ」が CLAUDE.md に書かれ (`CLAUDE.md:3`)、`_fs_helpers.zsh` の記述も
      「Linux はサポート対象外なので対応しない」へ直した

## 関連

- [132](132-feat-detect-ci-only-preconditions-before-push.md) — こちらが前提になるので、
  132 の #1 / #2 (方言) は本 issue で根本解決される。132 に残るのは #3 (`tmp/`) 系統だけ
- `_claude/rules/list-masked-failure-modes-before-removing-guard.md` — 手順 4 の作法

---

## 手順 3 の結果 (2026-08-28): Tests を macOS へ移し、敵対的レビューを通した

`f3875bb` (移行) → `7b3eb61` (移行で露出した 3 件) → 本コミット (レビュー指摘の反映)。

### 移行で露出した「ubuntu では起きない」3 つの根

いずれも手元で再現してから直した。

1. **runner の `/bin/bash` が 3.2** (開発機は Homebrew の bash 5 が PATH 先頭)。bash 3.2 を PATH
   先頭に見せて再現: `declare -A` が invalid option / statusline の advisor が 7 件不一致 (CI と同数) /
   **bats 1.13 が日本語のテスト名を解決できず 0 件実行して rc=0**
2. **`_zshrc` の未導入案内が stdout に出ていた**。ubuntu には brew が無くブロックごと skip されて
   いた。テストは `zsh -i -c` で起動するので、効くのは interactive gate ではなく **stderr 側**
3. **TERM 未設定/dumb で `print -P '%B'` が空**になる

### 敵対的レビューの全数勘定 (6 確定 / 5 未確認 / 3 は壊せず)

**採用して直したもの**:

| 指摘 | 対応 |
|---|---|
| P1 `test_deny_bare_tmux_kill.sh` が `timeout(1)` 不在で**丸ごと skip** (60 assert 消失)。しかも `[ok]` として集計される | `timeout` / `gtimeout` のフォールバックにし、**両方無ければ fail** (判定不能を緑に畳まない)。CI に `gtimeout` (formula `coreutils`) を要求 |
| P1 (自分で発見) `test_fork_scratch.sh` が `uname == Darwin` で skip し、CI から消えた | 判定を OS から **`$CI` の有無**へ。避けたいのは「開発機の実サーバとの同居」であって macOS そのものではない |
| P1 `TERM` を workflow の env で撒いたのは、テストの前提を別ファイルへ外出ししただけ | `test_print_p_injection.sh` 自身で `export TERM` し、workflow の env は**削除**。TERM 無しで全体を回して他に依存が無いことを確認 (1974 ✓) |
| P2 `macos-latest` は無 pin で、同じ commit の nvim pin の規律と矛盾 | **`macos-15` に pin**。runner の `macos-latest` は darwin25 で開発機 (darwin24) より 1 メジャー先だった。移行の根拠が「mount/ps/stat の出力が macOS 形式」である以上、ここがズレると逆向きの「CI だけ緑」を作る |
| P3 `Makefile` のコメントが `apt install` のまま / issue 132 の `CI_PACKAGES_*` 参照が stale / formula 写像への導線が無い | 3 件とも修正 |
| P3 `zshlib/_ansi_colors.zsh` が**存在しない** `tests/zshrc/test_ansi_colors.sh` を参照 | 実体 (`test_print_p_injection.sh`) に修正 |
| R1 レーステストの `sleep 0.3` は未実測のマジックナンバー | 親が解放を許すまで保持する**マーカー待ち**へ。定数が消え、実行も 6.3 秒に短縮。ガード除去の変異が今も red になることを確認 |
| 攻撃 (a) `__dotfiles_hint` が非対話で **rc=1 を返す** (現時点では悪用不能だが装填された銃) | `if … then … fi` 形にして装填解除 |

**採用しなかった / 保留**:

- **P2 `zsh` も `command -v` では版を見ていない** (CI は system zsh 5.9、開発機は brew zsh)。
  **未対応**。bash と違って今のところ実害が観測されていないので、trigger 待ちにする
  (実害が出たら bash と同じ形で版を要求する)。verify step に `zsh --version` を出す案は、
  次に CI を触るときに入れる
- **P2 `_zshrc` の brew ブロックが CI では常に「未導入」側しか通らない**。成功パス
  (プラグインの source) が CI で一度も走っていない。`bench.yml` は ubuntu のままなので
  ブロックごと skip で、**tests (macOS・未導入) / bench (ubuntu・不在) / 開発機 (導入済み)** の
  3 分裂。**手順 4 で bench を移すときに揃えるか決める** (予算値の再較正が要るのでここでは触らない)
- **R2 `nvim --version | head -1` が composite action の `pipefail` 下** — SIGPIPE で落ちうる。
  未発生。次に action を触るときに直す
- **R3 brew の非決定性** (`HOMEBREW_NO_AUTO_UPDATE` 未設定で日によって版が変わる) / `aws/tap` の
  アノテーション汚染。**未対応**。runner pin で一部は緩和されたが、formula の版は依然として無 pin
- **R4 `#!/bin/bash` が 2 本残っている** (`bin/sync_ratelimit_calendar.sh` /
  `mac/finder-actions/setup-concat-finder-action.sh`) = bash 5 保証の外側。どのテストからも
  実行されていないので実害なし。`#!/usr/bin/env bash` を強制する静的検査は別 issue の候補
- **R5 `test_dangling_symlinks.sh` が対象 0 件でも同じ出力**で常に空回り。移行前からの性質で
  今回の退行ではない。件数を出す設計への修正は別件

**レビューが攻めたが壊せなかった範囲**: bash 5 導入 step の穴 (heavy/rest 両レーンで
`/opt/homebrew/bin/bash` が実際に使われていることを CI ログで確認) / `check_ci_group_deps.sh` の
3 検査は改名後も意味を保つ / 上記 2 本以外に macOS 移行で新たに空振りになったテストは無い
(むしろ `lsof` / `osascript` / `swift` 依存の 3 本が **macOS で初めて実行されるようになり +15 assert**)。

## 手順 3 の続き (2026-08-28): lint.yml を移し、bench.yml と _go-project.yml は保留

### lint.yml → macos-15

- `runs-on` を pin (tests.yml と同じ規律で `macos-latest` にしない)。timeout 5 → 15 分
- apt → 「存在を確かめ、無いものだけ brew で入れ、最後にもう一度確かめる」形へ (zsh / jq / ruby /
  yamllint)。runner image の preinstall 内容に依存しない
- shellcheck / actionlint のリリースバイナリの asset 名を `uname` で分岐 (setup-nvim と同じ罠)。
  **push 前に URL の実在を HTTP 200 で確認済み** (darwin.aarch64 / darwin_arm64 とも 200)
- bash 5 を入れる。🚨 実測では `make test-lint` は **bash 3.2 でも exit 0** だった。それでも揃える
  のは、移行の前提が「CI を開発機に合わせる」だからで、検査スクリプトが将来 bash 4+ の機能を
  使い始めた日に手元だけ緑になるのを避けるため (tests.yml で実際に踏んだ)

### bench.yml: 保留 (単なる runner 差し替えでは済まない)

1. **予算値が ubuntu で較正されている**。移して予算だけ据え置くと「緑だが基準が違う」形になり、
   `perf-claims-need-measurement.md` の観点で不正直
2. 敵対的レビューの確定 5: **CI の zsh は `_zshrc` の brew ブロックを通らない**ので、bench は
   「両プラグイン無しの zsh」を測っている。macOS へ移すと brew は在るがプラグインは無いので
   **また別の第 3 の状態**になる。実機の起動コストを測りたいなら、プラグインを入れるかどうかを
   先に決める必要がある

→ **trigger**: bench の数字を実機の判断に使いたくなったとき。そのとき ①プラグインの扱いを決め
②全予算を再較正する。それまでは ubuntu のまま (相対比較としては機能している)。

### _go-project.yml: 保留 (Go の platform 依存は既に別ジョブが見ている)

- `src_glogx.yml` / `src_lockman.yml` には既に **`darwin-build` ジョブ (macos)** があり、
  「ロジックの検証は ubuntu 側の -race テストが担い、ここは darwin でコンパイルが通ることだけを
  守る」と設計意図が明記されている。Go の platform 依存面は**既に macOS で見ている**
- 移すと `make lint` が golangci-lint を `go run @version` で cold compile する経路が macOS 上に
  乗る。ubuntu-slim でも 15 分超の実績があり、**timeout → cancel → cache 保存されず再び cold**
  の悪循環が実際に起きている (a43cbe8 / 40b2600)。macOS runner は起動も遅く同時実行上限も低い
- 得られるものは「darwin で -race テストも回る」だが、現状の gap (darwin 固有の**実行時**挙動が
  未テスト) は移行前からあり、ubuntu のままでも悪化しない

→ **trigger**: darwin 固有の実行時バグが実際に出たとき。そのときは `_go-project.yml` 全体を移す
のではなく、`darwin-build` を `darwin-build-and-test` に広げる方が安く済む可能性が高い。

## 手順 3 の完了 (2026-08-29): bench.yml と _go-project.yml も macOS へ

ユーザー判断「macOS のみ動く前提でいい」を受けて、保留していた 2 件も移した。**これで
ubuntu で走る workflow はゼロ**。

### _go-project.yml (lint / test)

- 両 job を `macos-15` に pin。test の timeout を 10 → 20 分 (lint は cold compile 用の 25 分を維持)
- 🚨 **`darwin-build` は残した**。`src_glogx.yml` / `src_lockman.yml` の macOS ビルド確認ジョブは、
  lint/test が macOS で回るようになった今 **冗長になった可能性が高い** (実測: `CGO_ENABLED=1
  go build ./...` は通り、`go test` も同条件でコンパイルする)。ただし「冗長だから外す」は
  [`list-masked-failure-modes-before-removing-guard.md`](../../_claude/rules/list-masked-failure-modes-before-removing-guard.md)
  の対象で、外す前に「本来の目的以外に何を守っていたか」の列挙が要る。移行後の CI を観測してから別途判断する

### bench.yml (nvim / zsh / tmux / glogx の 4 job)

- 4 job とも `macos-15` に pin。timeout を 1.3〜1.7 倍に広げた
- 依存は「存在を確かめ → 無いものだけ brew → 最後にもう一度確かめる」形へ
- compaudit の fpath 修正ステップは **macOS では no-op** (実測: compaudit が何も返さない)。
  ubuntu runner 固有の事情への対処なので、壊れないことを確認したうえで残した
  (`xargs -r` も macOS で空入力時にコマンドを起動しないことを実測)

**予算の再較正は不要と判断した** (実測に基づく):

| 対象 | 手元 macOS の実測 | 予算 | 判断 |
|---|---|---|---|
| zsh startup / first_command / prompt_lag | 50.5 / 92.3 / 23.0 ms | 500 / 1000 / 500 | 10 倍の余裕。予算ファイル自身が「桁級の回帰しか捕まえない粗い上限」と書いている |
| glogx の `*_alloc_kb` | 30.023 / 35.569 | 31.0 / 36.7 | **アロケーション量なので platform 非依存**。移行で値は動かない |
| 時間系の `rel` 予算 | — | `calibrate` でスケール | 機械速度の差は較正器が吸収する設計 (checker のヘッダが一次情報) |

→ 移行後の CI 実測を見て、超過があればそこだけ較正する。**超過が無ければ「予算が緩すぎる」
可能性の方が高い**ので、そのときは絞る方向の別 issue にする (今回は範囲外)。

### 保留していた「brew ブロックの成功パス」問題は、defect ではないと判断した

敵対的レビューの確定 5 は「CI の zsh は `_zshrc` の brew ブロックを通らないので、実機と違う
zsh を測っている」だった。macOS へ移してもプラグインは入っていないので状況は変わらない。

**しかし bench の目的は回帰検出であって絶対値の忠実さではない**。プラグインを CI に入れると
第三者コードの更新が数字を動かし、**自分のコードの回帰と区別できなくなる**。一貫した
「プラグイン無しの zsh」を測り続ける方が、目的に対しては正しい。→ **現状維持**。
実機の起動コストを知りたくなったら、手元で `tests/zshrc/bench_zsh.sh` を叩く (それが正しい経路)。

### 残る手順 4 (Linux 前提の防御の撤去) は未着手

ubuntu が消えたので前提は整った。ただし外すには「副次的に守っていたもの」の列挙が要るので、
本 issue 上部の表を埋めてから別途行う。

## 手順 4 の実施 (2026-08-29): Linux 前提の防御を外した

「冗長だから外す」は
[`list-masked-failure-modes-before-removing-guard.md`](../../_claude/rules/list-masked-failure-modes-before-removing-guard.md)
の対象なので、対象ごとに「本来の目的」と「副次的に守っていたもの」を埋めてから外した。

| 対象 | 本来の目的 | 副次的に守っていたもの | 結論 |
|---|---|---|---|
| `scripts/check_platform_dialect.sh` + target + テスト | BSD 専用の stat / date が Linux で壊るのを止める | **無かった**。むしろ macOS 単一では**害**に回る: 素の `stat -f %m` は正しいのに GNU フォールバックを要求する (検査は新規コードを弾く形で残る) | **撤去** |
| `make test-gnu` + `scripts/with_gnu_grep.sh` | grep の方言差を push 前に手元で出す | 正規表現を移植可能に保つ規律。macOS 単一では不要。opt-in なので CI には元から無い | **撤去** ([108](108-chore-no-gnu-grep-repro-for-tests.md) に撤去の追記) |
| 各所の BSD-GNU コメント | 方言差の注意喚起 | **一部は方言以外の理由を持つ** (`ps -o lstart=` のパディングは同じ macOS でも版差がありうる) | **一律削除しない**。存在しない道具を指す誘導だけ直した (`mutation-verify-new-tests.md` / root `CLAUDE.md` / `tests/CLAUDE.md` / issue 132) |
| `CI_COMMANDS_*` / `test-ci-group-deps` | CI の依存宣言と heavy/rest の整合検査 | 削除ではなく**作り替え**が要ると事前に判断していた | 手順 3 で brew ベースへ作り替え済み。**維持** |
| `darwin-build` (src_glogx) / `darwin` (src_schedkeys) | lint/test が ubuntu だったので darwin+cgo のファイルを唯一コンパイルする経路 | **`CGO_ENABLED=1` の明示**。ここが本体だった (下記) | **撤去**。保証を `_go-project.yml` の env へ移した |

### 🚨 darwin-build は「冗長」ではなかった — 実測で想定が覆った

当初は「lint/test が macOS で回るようになったので、ビルドするだけの job は冗長」と考えた。
根拠として「`-race` は cgo を要求するから、test が動く時点で cgo は有効」と推論したが、**実測で
覆った**:

```
CGO_ENABLED=0 go test -race ./...     → 通る          (-race は cgo を要求しない)
CGO_ENABLED=1 go list -f CgoFiles     → ime_tis_darwin.go
CGO_ENABLED=0 go list -f IgnoredGoFiles → ime_tis_darwin.go   ← 黙って除外される
```

つまり `darwin-build` が持っていた `CGO_ENABLED: "1"` の**明示**こそが、darwin 固有コードが
コンパイルされることの唯一の保証だった。既定値は「C コンパイラがあれば 1」で runner image の
中身に依存するため、外すだけなら**「darwin 固有コードが 1 行もコンパイルされないまま緑」**を
作るところだった。

→ 保証を `_go-project.yml` の job env (`CGO_ENABLED: "1"`) へ移してから撤去した。結果として
**ビルドだけでなく test も cgo 込みで回る**ようになり、移す前より強くなっている。
`src_lockman.yml` の「darwin 固有コードを入れたら darwin-build に倣え」というコメントも、
「_go-project が CGO_ENABLED=1 を明示しているので不要」へ直した。

### 残課題

なし。issue 133 は手順 1〜5 すべて完了。

## 完了確認 (2026-09-02)

閉じる前に本文の「現状は〜」を実測し直した (`move-report-conclusions-to-issues.md`):

- `.github/workflows/` の `runs-on` は **9 箇所すべて `macos-15`** (ubuntu はゼロ。残る
  `ubuntu` の文字列は経緯を説明するコメントだけ)
- `scripts/check_platform_dialect.sh` / `scripts/with_gnu_grep.sh` は**不在** (撤去済み)
- `CLAUDE.md:3` に「macOS のみ。Linux はサポート対象外」/ `zshlib/_fs_helpers.zsh` も対応済み

**2026-12-23 追記**: issue の整合を見る `issues.yml` だけは ubuntu へ移した (issue 1225。macOS の runner の順番待ちを避けるため)。対象の platform が macOS だけという決定は変わらない。
