# 1154 (test): 共有 module の「使う module」の一覧を go.mod と import から確かめて落とす

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-03

## 概要

`src/` の共有 module (atomicfile・subproc・tuikit・termsafe・ctxwait など) の README / CLAUDE.md には、
「この module を使う module」の一覧を手で書いている。取り込む側が増えても一覧は誰も直さず、検査も無いので漏れる。

## 詳細 (2026-12-03 の claude-md-refresh で見つけた漏れ)

同じ日の一括点検と、この issue の反証レビューで、次の一覧が実体と食い違っていた (どれも同じ日の docs の commit で直した。
直した後も別の書き方の一覧が残っていないとは言えない。網羅は検査を作ってから確かめる)。

| 文書 | 漏れていた module | 実体の根拠 |
|---|---|---|
| `src/tuikit/CLAUDE.md` (取り込む module)・`src/tuikit/README.md` (CI が走る workflow・termsafe を replace する module) | slack-bbs | `src/slack-bbs/go.mod` の replace・`.github/workflows/src_slack-bbs.yml` の paths |
| `src/tuikit/README.md` の package の表 (`editor`・`hintfit` の行) | treefiler (editor)・slack-bbs (hintfit) | 各 module の本番コードの import |
| `src/README.md` (tuikit・userdirs の行) | slack-bbs | slack-bbs の `.go` の import |
| `src/termsafe/CLAUDE.md`・`src/termsafe/README.md` | slack-bbs | `src/slack-bbs/go.mod` の replace |
| `src/atomicfile/CLAUDE.md`・`src/atomicfile/README.md` | ja-writing・slack-bbs | 本番コードの `atomicfile.Write` / `IsTemp` |
| `src/subproc/README.md`・`src/subproc/CLAUDE.md` (取り込む module・`boundarycheck.Run` を呼ぶテスト) | ja-writing・slack-bbs (boundarycheck は ja-writing) | go.mod の replace・`src/ja-writing/exec_boundary_test.go` |
| `src/ctxwait/README.md` (`Sleep` を使う module) | ratelimit | `src/ratelimit/usage/shared.go` |
| `src/process_supervisor/README.md` | 「本体の依存はゼロ」と書いていたが ctxwait を使う | `src/process_supervisor/supervisor.go` |
| `src/zundamon-kaisetsu/README.md`・`_claude/skills/zundamon-kaisetsu/README.md` (sparse checkout で取り出す dir) | ctxwait・testwait | `src/zundamon-kaisetsu/go.mod` の replace |
| `src/termsafe/README.md`・`src/doctor/CLAUDE.md`・`src/doctor/README.md` (`displaycheck.Run` を呼ぶ package) | doctor/health・doctor/uninstall | `src/doctor/*/display_coverage_test.go` |

前例: `issues/done/594-research-tuikit-audit-2026-10-01.md` も tuikit の消費者一覧から restartable が漏れていたのを見つけている
(restartable は `go install …@<疑似バージョン>` のため replace を持たない)。同じ漏れは 2 回目。

一覧の形は 3 つある:

- **module の一覧** (どの module がこの共有 module を使うか)
- **共有 module の中の package ごとの一覧** (tuikit の package の表の「どこが使うか」)
- **package・テストの一覧** (どのテストが `boundarycheck.Run` / `displaycheck.Run` を呼ぶか)。呼び出しの grep で出せる

「使う」の意味が一覧ごとに違い、機械で出すときに取り違えやすい:

- go.mod の replace がある = 直接使うとは限らない。推移的な依存のための replace がある
  (glogx・pro-con は ctxwait を、glogx・pro-con・ratelimit は proctree と safefs を、glogx は userdirs を、go.mod では `// indirect` で持つ)。
  `src/safefs/README.md` は利用者を doctor・treefiler・tmpclean と書くが、safefs を replace する module はそれより多い
- replace が無くても使う module がある (restartable は require だけで tuikit・termsafe を疑似バージョンで持つ)
- 本番コードの import とテストだけの import を分けて書く一覧がある (subproc の boundarycheck)
- sparse checkout の一覧は「使う module」ではなく「ビルドに要る dir」(replace を辿って要る dir の全部) で、漏れると初回のビルドが落ちる。別の検査として扱う

既にある近い検査:

- `scripts/check_go_project_lanes.sh` の不変条件 4: workflow の paths に replace で取り込む共有 module の dir が入っているか。workflow の一覧は既にここで守られている (文書は見ない)
- `tests/scripts/test_tuikit_consumers_aligned.sh`: tuikit を go.mod に持つ module を数え、x/ansi・bubbletea・ultraviolet のバージョンと forbidigo の禁止を揃えているかを見る。利用者の列挙の仕方 (`go list -m`・`GOWORK=off`) は使い回せる
- `scripts/go_packages_index.sh` が `src/PACKAGES.md` を生成し、`make test-lint` の `test-go-packages-index` が生成し直して差分で落とす。生成した一覧を commit する形の前例

## 対応方針

案 A (推奨): 一覧を手で書くのをやめ、道具が出す一覧を読ませる。

- 共有 module の利用者を出す道具 (例: `scripts/go_module_consumers.sh <module>`。本番コードで import する module・テストだけで import する module・
  replace だけを持つ module を分けて出す) を作り、文書には一覧の代わりに「使う module は `<道具> <module>`」と書く
- 失うもの: 文書を読むだけでは利用者が分からなくなる (道具を 1 回打つ)。用途の説明 (「atomicfile を状態キャッシュに使う」のような何に使うか) は一覧と一緒に消えるので、残すなら用途だけを書く

案 B: 一覧を残し、`make test-lint` の検査が文書の一覧と実体を突き合わせて落とす。

- 文書の一覧を機械で読める形にする必要がある (今は「glogx (状態キャッシュ)・ratelimit (…) が replace で取り込む」のような文の中にあり、括弧の注記・区切り (`・` / ` / `) が文書ごとに違う)
- 失うもの: 文の書き方の自由 (印の付いた形に揃える)

案 C: `go_packages_index.sh` と同じく利用者の一覧を生成して commit し、`make test-lint` が生成し直して差分で落とす。文書は生成した一覧を指す。

- 失うもの: 案 A と同じく、各 README から一覧が消える。生成物が 1 つ増える

どの案でも、package・テストの一覧 (boundarycheck / displaycheck) と sparse checkout の一覧は別に扱う。
sparse checkout の漏れはビルドが落ちる実害があるので、他より先に検査してよい。

## 関連ファイル

- `src/*/README.md`・`src/*/CLAUDE.md`・`src/README.md`・`_claude/skills/zundamon-kaisetsu/README.md`
- `scripts/go_module_graph.sh` (go.mod のグラフが解決できるかを見る。利用者は出さない)・`scripts/check_go_project_lanes.sh`・
  `tests/scripts/test_tuikit_consumers_aligned.sh`・`scripts/go_packages_index.sh`

## 進捗

- [x] 案 A / B / C を決める: **案 A** (道具を作り、文書は道具を指す)。sparse checkout の一覧の検査も同じ作業で作る (ユーザー決定 2026-12-04)
- [ ] 道具か検査を作り、`make test-lint` か入口の文書に配線する
- [ ] sparse checkout の一覧の検査を作る
- [ ] 上の表の一覧を、決めた形に揃える
- 反証レビュー (opus、2026-12-03): 指摘 5 件。表に無かった漏れ 3 件 (doctor/README・tuikit の package の表) は docs で直して表に足した。
  replace と import の取り違え・require だけの利用者・sparse の別扱い・既存の検査 3 本・案 C は本文に入れた。種別は test のままにする (案 A なら chore に近い)
