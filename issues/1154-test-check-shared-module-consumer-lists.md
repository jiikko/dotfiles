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
- [x] 道具を作る: `scripts/go_module_consumers.sh [-p] <dir>[/<package>]`。.go の import 宣言を字句で読み (go list は build tag の合わないファイルを落とし、依存の解決も要るので使わない)、
  本番コードで import / テストだけで import / go.mod にだけ持つ / replace せず require だけ、に分けて出す。入口は `src/README.md` の冒頭と各 module の文書
- [x] sparse checkout の一覧の検査を作る: `scripts/check_skill_sparse_checkout.sh` (`make test-skill-sparse-checkout`、test-lint に配線)。repo に無いパス・入口 `/bin/<x>` の本体 `/src/<x>/` の抜け・
  一覧の module の replace の閉包 (辿った先も) の抜け・行頭が git でない set の行を落とす。go.mod の replace を読む関数は `scripts/lib/go_mod_replace.sh` に移し、`check_go_project_lanes.sh` と共有した
- [x] 上の表の一覧を道具を指す文に置き換えた (src/README.md・atomicfile・subproc・ctxwait・safefs・doctor・termsafe・userdirs・proctree・tuikit の README / CLAUDE.md)
- 変異で red を確かめた (12 本): 道具 = コメントの取り除き・vendor の除外・入れ子の module の解決・コメントアウトした import・空白を含むファイル名、
  検査 = 一覧ごとの判定・行頭が git の行だけ読む・入口の本体の抜け・コメントの後の `\`・`&&` の後と引用符・行頭が git でない set の行。
  当てた変異のうち 2 本は最初に緑で通った: 文中の言及のテストの文が検査の読む形になっていなかった (書き直した) / match だけを `$0` に戻す変異は退行の形でなかった (行全体を戻して当て直した)
- 反証レビュー (opus、2 周、2026-12-04):
  - 1 周目: 入れ子の module の解決 (P2)・本体 `/src/<x>/` の抜けを見ない (P2)・括弧の中のコメント行と cgo の前文 (P3)・set が 2 つ・文中の言及・usage の文 (P3) を直した
  - 2 周目: 行頭が git でない set の行を読み飛ばして緑 (P2)・コメントの後の `\` を続き行と読む・引用符と `&&` の偽の赤・空白を含むファイル名で rc=1・
    コメントアウトした import をテストが見ていない (P3) を直した。gofmt していない 1 行の import は直さず、道具の「検出しない形」に書いた (gofmt 済みの repo では起きない)
  - 却下・受容: import の括弧を閉じる判定をコメントを落とす前の行に戻す変異はテストが緑のまま。コメントを落としても落とさなくても `)` で始まる行の判定は変わらないので、退行の形が無い (等価)。
    文書から消えた細かい情報 (ctxwait の `Sleep` / `Flock` の使い分け・proctree の `ParseEtime` だけを使う module・tuikit の利用者が termsafe の replace も持つかの一覧) は、
    道具の package 単位の出力 (`-p`) と 2 つの module の出力の比較で作り直せるので受容した
- `make test-lint` は test-instruction-budget だけが赤 (他の repo の層が予算を 7 字超える。master の 4bdb725cd でも同じく赤で、この変更と無関係)
- 反証レビュー (opus、2026-12-03): 指摘 5 件。表に無かった漏れ 3 件 (doctor/README・tuikit の package の表) は docs で直して表に足した。
  replace と import の取り違え・require だけの利用者・sparse の別扱い・既存の検査 3 本・案 C は本文に入れた。種別は test のままにする (案 A なら chore に近い)
