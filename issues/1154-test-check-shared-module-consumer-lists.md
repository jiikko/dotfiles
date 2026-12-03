# 1154 (test): 共有 module の「使う module」の一覧を go.mod と import から確かめて落とす

起票日: 2026-12-03

## 概要

`src/` の共有 module (atomicfile・subproc・tuikit・termsafe・ctxwait など) の README / CLAUDE.md には、
「この module を使う module」の一覧を手で書いている。取り込む側が増えても一覧は誰も直さず、検査も無いので漏れる。

## 詳細 (2026-12-03 の claude-md-refresh で見つけた漏れ)

同じ日の一括点検で、次の一覧が実体と食い違っていた (すべて同じ日の docs の commit で直した)。

| 文書 | 漏れていた module | 実体の根拠 |
|---|---|---|
| `src/tuikit/CLAUDE.md` (取り込む module)・`src/tuikit/README.md` (CI が走る workflow・termsafe を replace する module) | slack-bbs | `src/slack-bbs/go.mod` の replace・`.github/workflows/src_slack-bbs.yml` の paths |
| `src/README.md` (tuikit・userdirs の行) | slack-bbs | slack-bbs の `.go` の import |
| `src/termsafe/CLAUDE.md`・`src/termsafe/README.md` | slack-bbs | `src/slack-bbs/go.mod` の replace |
| `src/atomicfile/CLAUDE.md`・`src/atomicfile/README.md` | ja-writing・slack-bbs | 本番コードの `atomicfile.Write` / `IsTemp` |
| `src/subproc/README.md`・`src/subproc/CLAUDE.md` (取り込む module・`boundarycheck.Run` を呼ぶテスト) | ja-writing・slack-bbs (boundarycheck は ja-writing) | go.mod の replace・`src/ja-writing/exec_boundary_test.go` |
| `src/ctxwait/README.md` (`Sleep` を使う module) | ratelimit | `src/ratelimit/usage/shared.go` |
| `src/process_supervisor/README.md` | 「本体の依存はゼロ」と書いていたが ctxwait を使う | `src/process_supervisor/supervisor.go` |
| `src/zundamon-kaisetsu/README.md`・`_claude/skills/zundamon-kaisetsu/README.md` (sparse checkout で取り出す dir) | ctxwait・testwait | `src/zundamon-kaisetsu/go.mod` の replace。sparse の一覧の漏れは初回のビルドを落とす |
| `src/termsafe/README.md`・`src/doctor/CLAUDE.md` (`displaycheck.Run` を呼ぶ package) | doctor/health・doctor/uninstall | `src/doctor/*/display_coverage_test.go` |

形は 2 つある:

- **module の一覧** (どの module が replace / import しているか)。go.mod と `.go` の import から機械で出せる
- **package・テストの一覧** (どのテストが `boundarycheck.Run` / `displaycheck.Run` を呼ぶか)。呼び出しの grep で出せる

## 対応方針

案 A (推奨): 一覧を手で書くのをやめ、道具が出す一覧を読ませる。

- 共有 module の利用者を出す道具 (例: `scripts/go_module_consumers.sh <module>`。replace を持つ module と、本番コード / テストだけで import する module を分けて出す) を作り、文書には一覧の代わりに「使う module は `<道具> <module>`」と書く
- 失うもの: 文書を読むだけでは利用者が分からなくなる (道具を 1 回打つ)。用途の説明 (「atomicfile を状態キャッシュに使う」のような何に使うか) は一覧と一緒に消えるので、残すなら用途だけを書く

案 B: 一覧を残し、`make test-lint` の検査が文書の一覧と実体を突き合わせて落とす。

- 文書の一覧を機械で読める形にする必要がある (今は「glogx (状態キャッシュ)・ratelimit (…) が replace で取り込む」のような文の中にあり、括弧の注記・区切り (`・` / ` / `) が文書ごとに違う)
- 失うもの: 文の書き方の自由 (印の付いた形に揃える)

どちらでも、package・テストの一覧 (boundarycheck / displaycheck) は別に扱う。

## 関連ファイル

- `src/*/README.md`・`src/*/CLAUDE.md`・`src/README.md`・`_claude/skills/zundamon-kaisetsu/README.md`
- `scripts/go_module_graph.sh` (go.mod のグラフが解決できるかを見る。利用者は出さない)・`scripts/check_go_project_lanes.sh` (workflow の paths の書き忘れを止める。文書は見ない)

## 進捗

- [ ] 案 A / B を決める
- [ ] 道具か検査を作り、`make test-lint` (案 B) か入口の文書 (案 A) に配線する
- [ ] 上の表の一覧を、決めた形に揃える
