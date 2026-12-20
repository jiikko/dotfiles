# 1194 (bug): diskdoctor の「Go module キャッシュ (使っていない世代)」が、入っている Go と goenv を通らない go の世代も数える

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`bin/diskdoctor` の `go-modcache-old` (ラベル「Go module キャッシュ (使っていない世代)」) は、`~/go/*/pkg/mod` と `~/go/pkg/mod` のうち
`go env GOMODCACHE` と一致しないものを全部数える (`src/doctor/disk/scan.go` の `GuardGoModcacheOld` の分岐)。
このため、今も使う世代まで「使っていない」と出る。

- goenv に入っている、今の版以外の Go の世代 (切り替えれば使う)
- GOPATH を設定せずに走る go が使う `~/go/pkg/mod` (goenv の版が system のとき・goenv を通らない go・shim を通さずに `versions/<版>/bin/go` を起動したとき)

## 詳細 (実測 2026-12-20、この開発機)

`go env GOMODCACHE` は `~/go/1.26.0/pkg/mod`。goenv の root は `~/.anyenv/envs/goenv` で、入っている版は 1.26.0 と 1.27.5。
`diskdoctor -json` の `go-modcache-old` は 4 件で、合計 3.2 GB だった。

| パス | 大きさ | 最後の更新 | 実態 |
|---|---|---|---|
| `~/go/1.23.4/pkg/mod` | 838 MB | 2026-02-14 | goenv に入っていない。使っていない |
| `~/go/1.23.12/pkg/mod` | 519 MB | 2026-02-14 | goenv に入っていない。使っていない |
| `~/go/1.27.5/pkg/mod` | 444 MB | 2026-12-19 | goenv に入っている。前日に書かれた |
| `~/go/pkg/mod` | 1.4 GB | 2026-12-19 | GOPATH を設定せずに走った go が前日に書いた (どの go かは未確認) |

本当に使っていないのは上の 2 件の 1.36 GB で、残りの 1.85 GB は使っている世代だった。
ラベルを見て消すと、次にその版で build したときに module を取り直す。消えたものは戻るので壊れはしないが、
「使っていない」の表示は、消してよいかの判断を誤らせる。

goenv が版ごとの GOPATH を決める規則: `goenv-exec` は、版が system でなく `GOENV_DISABLE_GOPATH` が 1 でなければ `GOPATH=$HOME/go/<版>` にする
(`GOENV_GOPATH_PREFIX` で前を変えられ、`GOENV_APPEND_GOPATH` / `GOENV_PREPEND_GOPATH` で既存の GOPATH とつなぐ形もある。`~/.anyenv/envs/goenv/libexec/goenv-exec`)。
版の名前は `goenv-version-name` が解決した後の名前 (`1.27` → `1.27.5`) で、世代の dir 名は `versions/` の下の dir 名と同じになる。

## 対応方針

世代を 3 つに分ける。どの世代もちょうど 1 つの行に入る (どの行からも落ちる世代を作らない。issue 235 の不変条件)。
先に `go env GOMODCACHE` と一致するかで現行を決め、残りを 2 つに分ける (GOPATH を手で設定したときなど、現行の世代の版が goenv に入っていないことがある。現行を先に決めないと 2 つの行に入る)。

| 行 | 入る世代 | ラベル |
|---|---|---|
| `go-modcache` (今のまま) | `go env GOMODCACHE` と一致するもの | Go module キャッシュ (現行) |
| `go-modcache-uninstalled` (`go-modcache-old` から改名) | 現行でない `~/go/<版>/pkg/mod` のうち、goenv の root の `versions/<版>` が無いもの | Go module キャッシュ (入っていない Go の世代) |
| `go-modcache-other` (新設) | 現行でない残り (goenv に入っている版の世代と `~/go/pkg/mod`) | Go module キャッシュ (今の go 以外が使う世代) |

- 狭めた行の ID を変える: glogx の doctor 画面は、時間のかかった行の結果を ID をキーに 1 時間まで使い回す (`src/glogx/internal/doctorview/doctor_cache.go` の `doctorReuseFrom`)。
  ID を `go-modcache-old` のまま意味を狭めると、更新の直後は前の計測 (1.27.5 と `~/go/pkg/mod` を含む) が新しいラベルで出て、`other` の行と同じパスが 2 行に並ぶ
- 世代の版の名前は、glob が当たった生のパスの成分から取る (`canonicalPath` で symlink を解いた後のパスから取ると、`~/go` が symlink のときに名前がずれる)
- goenv の root は、`versionmanager-orphan-root` と同じ `effectiveVMRoot(env, "goenv")` で決める。`GOENV_ROOT` と anyenv の側が食い違う・HOME が空なら、
  `old` と `other` を「診断できず」にする (fail-closed)。root の dir が無い (goenv を使っていない) なら、版の付いた世代は全部「入っていない」とする
- `versions/<版>` の stat が「無い」以外のエラーで失敗したら、「診断できず」にする
- 新しい行も `DeleteVia: propose` (消す経路を持たない)。新しい外部コマンドは足さない (stat だけ)
- `SumDeletable` (`scan.go`) は propose の行も「解放可能」の合計に足す。`other` も足す (使っている現行の `go-modcache` も足しているのと揃える。消せば取り直しで戻るキャッシュという点は同じ)
- 残る穴 (fail-open): `GOENV_ROOT` が無く anyenv の dir も無いと、`effectiveVMRoot` は `~/.goenv` を返す。root を別の場所に置く機械で、その `GOENV_ROOT` を持たない環境から走らせると、
  入っている版も「入っていない」に出る。今の挙動 (全部「使っていない」) より悪くはならない

## 再提起の条件 (採らなかった案)

(反証レビュー 2026-12-20 opus: P2 1 件・P3 5 件。全部を上の本文に入れた。3 案の却下理由は反証できなかった)

- **最後の更新日で分ける**: 古さは使っていないことの証拠にならない (半年ぶりに切り替える版もある)
- **`~/go/pkg/mod` を「使っていない」に入れる**: GOPATH を設定しない go が 1 つでもあれば使う。どの go が書いたかを道具の側で決める手段が無い
- **asdf・mise など goenv 以外の道具の版の一覧も見る**: この機械には `~/.asdf`・`~/.local/share/mise`・`~/.gvm` が無く、`~/go/<版>` を作るのは goenv だけ。
  他の道具が `~/go/<版>` の形を作るかは確かめていない。他の道具の版の世代を `~/go/<版>` で見つけたら再開する

## 関連ファイル

- `src/doctor/disk/catalog.go` (`go-modcache-old` の行と Guard の一覧)
- `src/doctor/disk/scan.go` (`GuardGoModcacheCurrent` / `GuardGoModcacheOld` の分岐と、パスを展開する前の Guard の列挙)
- `src/doctor/disk/guard.go` (`effectiveVMRoot`)
- `src/doctor/disk/scan_test.go` (`TestGoModcacheGuardSplitsGenerations` / `TestGoModcacheGuardFailsClosedWhenUnresolvable`)
- `_claude/skills/cleanup-tmp-dir/SKILL.md` (「使っていない世代」の文言と、2026-12-20 の実測の行がこの誤判定を書いている)
- issue 235 (世代を「現行」と「それ以外」の 2 行に分けた)

## 進捗

- [x] 3 つの行に分ける (fix(doctor): Go の module キャッシュの「使っていない世代」を、入っていない版の世代と今の go 以外が使う世代に分ける)
- [x] テスト (`TestGoModcacheGuardSplitsGenerations` / `CurrentWinsOverUninstalled` / `WithoutGoenv` / `FailsClosedWhenGoenvRootUnresolvable`、`FailsClosedWhenUnresolvable` の Guard の列挙) と変異。
  `mutate-verify` で 4 本を当て、全部が赤になった:
  - 判定を元の形に戻す (現行以外を全部「入っていない」へ)。`SplitsGenerations`・`WithoutGoenv` が赤
  - 現行を先に決めない。`CurrentWinsOverUninstalled` が赤
  - root を決められないときに `~/.goenv` として続ける (fail-open)。`FailsClosedWhenGoenvRootUnresolvable` が赤
  - `~/go/pkg/mod` を使っていない側に入れる。`SplitsGenerations`・`WithoutGoenv` が赤
- [x] cleanup-tmp-dir の文言と実測の行を直す (docs(doctor): Go の module キャッシュを 3 行に分けたのに合わせて…)
- [x] この Mac で worktree の `go run ./cmd/diskdoctor -json` (2026-12-20、rc=1):
  `go-modcache` = 1.26.0 (3.75 GB)、`go-modcache-other` = 1.27.5 と `~/go/pkg/mod` (1.85 GB)、`go-modcache-uninstalled` = 1.23.4 と 1.23.12 (1.36 GB)

## レビュー (codex-review、2026-12-20)

luna-max で検出 1 周・反証 5 周・実験 1 周を回し、集約した。対象は commit「fix(doctor): Go の module キャッシュの「使っていない世代」を…」。
台帳は 9 件で、どれも実験の周で確かめられた (再現せず 0・却下 0)。採否:

| ID | 重さ | 中身 | 扱い |
|---|---|---|---|
| r4-1 | P2 | `~/go/<名前>` が版の名前の形でない (GOPATH を手で置いた dir) と「入っていない」に入る | 直した。版の名前の形 (`goVersionNameRe`) でなければ「今の go 以外が使う世代」に入れる |
| r5-1 | P2 | 2 行がそれぞれ stat するので、間に版が入ると同じ世代が 2 行に入る | 直した。1 回の走査の中で世代ごとの判定を 1 回だけ行う (`guards.goModcacheInUse`) |
| r4-2 | P3 | 3 行の走査の範囲を行ごとに写していて、1 行だけずれても既存のテストが落ちない | 直した。`goModcachePaths` を共有し、範囲が同じことをテストで見る |
| r5-2 | P3 | 現行が `~/go/pkg/mod` のときのテストが無い | テストを足した |
| r6-1 | P3 | `versions/` を stat できないとき (診断できず) のテストが無い | テストを足した |
| r2-2 | P3 | cleanup-tmp-dir の実測の行が古い分類のまま | 直した (refresh の commit で先に直っていた) |
| r1-1 | P2 | `GOENV_ROOT` も anyenv の置き場も無いと root を `~/.goenv` と見なし、別の場所の root に入っている版を「入っていない」に出す | 採らない。上の「残る穴 (fail-open)」のとおり今の挙動より悪くならない。root の dir が無いのを診断できずにすると、goenv を消した機械で毎回診断できずになる。`goenv root` を呼ぶ形は、走査の外部コマンドの allowlist (`TestOnlyReadOnlyCommands`) を広げる判断が要る。理由は `scan.go` の分岐のコメントにも書いた |
| r2-1 | P2 | glogx が保存した画面を復元すると、旧 ID の行は落ち、新しい 2 行は次の走査まで出ない | 採らない。カタログに無い ID を落とすのは復元の入口の仕様 (`doctor_cache.go` の `sanitizeDiskCache`) で、どの行の ID を変えても同じになる。次の走査で新しい行が出る |
| r3-1 | P2 | `~/go` が symlink だと 3 行とも診断できずになる | この変更の前からある (前のコードも glob が当てた生のパスを候補に入れ、大きさを測る側が親の symlink を断る)。この issue では直さない |

追加したテストには `mutate-verify` で変異を 4 本当て、全部が赤になった:
- 版の名前の形の判定を外す (`NonVersionDirsAndDefaultCurrent` が赤)
- 判定の使い回しを外す (`VerdictIsSharedWithinScan` が赤)
- stat の失敗を「入っていない」にする (`FailsClosedWhenVersionStatFails` が赤)
- 1 行だけ範囲をずらす (`EntriesShareScanRange`・`SplitsGenerations`・`WithoutGoenv` が赤)

## 結果

この Mac (2026-12-20) では、3.2 GB の「使っていない世代」が次の 2 行に分かれた: 入っていない Go の世代 1.36 GB (1.23.4・1.23.12)、今の go 以外が使う世代 1.85 GB (1.27.5・`~/go/pkg/mod`)。
