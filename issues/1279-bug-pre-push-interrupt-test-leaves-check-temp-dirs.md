# 1279 (bug): pre-push の hook を途中で止めるテストが、検査の一時 dir を残し、CI の Tests が赤くなることがある

起票日: 2027-01-02

## 概要

Tests の run 53279571043 (2027-01-02。commit は文書だけ) で、job `dotfiles-tests (rest3)` が赤くなった。テストは 69 件とも通り、落ちたのは後ろの outside-files の段だった。
テストの間に、空の dir が 2 つ増えていた: `$TMPDIR/tmp.5s93DHPGjO/` と `/private/tmp/ttdl.Cct05q/`。赤にしたのは後者である (下の「赤になる条件」)。

`ttdl.` を作る行は `tests/issues/test_human_issues_have_deadline.sh` の 1 つしか無い。この検査を走っている途中で止めるテストは、読んだ範囲では `tests/githooks/test_pre_push.sh` のケース 14 だけだった。
開発機で同じ止め方を繰り返すと、300 回に 3 回の割合で、検査の作った空の dir が残った。残る形のうち 2 つは、検査の中の後片付け (`trap`) では塞げない。

## 詳細

### 赤になる条件

- `.github/actions/outside-files` は、テストの前後で `scripts/outside_files.py` を打つ。CI は終了コード 1 を赤にし、3 はログに出すだけにする
- 3 になるのは、変わったものが「macOS の常駐も書く置き場」(一時領域 `$TMPDIR` など) の中だけのとき。`/private/tmp` は、検査が走っていなければ何も書かれない置き場 (`QUIET`) の 1 つなので、そこに増えると 1 になる
- だから、`$TMPDIR/tmp.*` だけを残した run は緑のままになる。赤くなるのは、`/private/tmp/ttdl.*` を残した run

### どこが作り、どこが止めるか

- `ttdl.` を作るのは、`tests/issues/test_human_issues_have_deadline.sh` の `canary_dir=$(mktemp -d /tmp/ttdl.XXXXXX)` だけ (`git grep ttdl`)。次の行が `trap 'rm -rf -- "$canary_dir"' EXIT INT TERM HUP`。
  置き場を `/tmp` に決めた理由は、この行を入れた commit (2026-09-16) の文とコードのどちらにも無い
- この検査は `githooks/pre-push` の `CHECKS` の 1 本。hook は検査を 1 本ずつ別のプロセスグループで並べて起こす。hook の EXIT の trap は起こしたグループへ TERM を送り、グループが終わるのを待たずに自分の一時 dir を消す
- ケース 14 (「hook が中断されたら、起こした検査とその子を残さない」) は、`CHECKS` の 1 本目だけを偽物 (子を起こして待つだけ) に差し替えて hook を起こす。偽物が pid を書いたのを見てから、hook へ TERM を送る。
  残りの 5 本は本物の検査で、起動して間もない所で TERM を受ける
- 本物の検査を途中で止めるテストは、`pre-push` と `kill` の両方を持つテスト 3 本を読んだ範囲では、ケース 14 だけ
  (`tests/bin/test_land.sh` の INT は push の前に届く。`tests/issues/test_issue_claim.sh` の hook は、テストが書いた偽物)
- ケース 14 は赤くなった job で走っていた (`[ok] tests/githooks/test_pre_push.sh (109s)`)

### 残る仕組み (開発機で測った。macOS 27.0.1・bash 5.3.20・2027-01-02)

**部品の実験 (期限の検査 1 本)**。検査の写しの template を実験の dir の中へ向け (差はこの 1 行)、自分のプロセスグループで起こした。
起動から 0〜60ms の一様な遅れでグループへ TERM を 1 回送り、置き場に残った名前を数えた。

| 条件 | 回数 | dir が残った回 |
|---|---|---|
| 対照: 合図なし | 20 | 0 |
| 対照: 15ms で KILL | 30 | 30 |
| 対照: 40ms で KILL | 30 | 30 |
| TERM (1 回目) | 300 | 3 |
| TERM (2 回目。残った中身・stderr・終了の直後にグループに残ったプロセスの有無も記録) | 300 | 3 |

- 1 回目の 3 回の終了コードは TERM で死んだもの (遅れ 8.3ms)・1 (12.9ms)・0 (56.1ms)。残った中身は記録していない
- 2 回目の 3 回 (遅れ 25.2・30.6・31.2ms) は、どれも検査が TERM で死に、空の `ttdl.XXXXXX/` が残った。
  うち 1 回は、検査が死んだ時点では dir が無く、グループにプロセスが残っていて、0.3 秒後には dir が在った
- 2 回目は、検査が `trap` の行へ届くまでが 1 回目より遅かった (TERM で死んだ試行の遅れの上限が 9.0ms → 42.6ms。マシンのほかの負荷とみられる)

**通しの実験 (ケース 14)**。ケース 14 の本文をテストのファイルから切り出し (足したのは、時刻を控える 1 行)、300 回回した。
`mktemp` は PATH の先頭の shim に差し替えた。shim は本物 (`/usr/bin/mktemp`) を絶対パスで起こし、template なしの呼び出しと `/tmp/…` の呼び出しを実験の dir へ向け、呼び出し元のスクリプト名を dir の名前に付ける。

- ケース 14 は 300 回とも通った (偽の検査とその子は残らない)
- 何かが残ったのは 3 回で、どれも空の dir だった: `test_issue_path_refs_not_stale` の `tmp.*` が 1 回 (偽物が pid を書いてから TERM まで 32.4ms)、
  呼び出し元を読めなかった `tmp.*` が 2 回 (3.2ms・3.8ms)。`ttdl` の形は 0 回
- 偽物が pid を書いてから TERM までは 0.1〜112.1ms (中央 70.4ms)
- 中断した 300 回で shim を通った呼び出しは、期限の検査 261 回・`test_issue_links_valid` 262 回・`test_next_claims_have_banner` 481 回・`test_issue_path_refs_not_stale` 488 回
  (本物の検査が shim を通って走った証拠。期限の検査は `mktemp` を 1 回しか呼ばないので、300 回のうち 261 回で `mktemp` まで進んでいた)

残った形は 3 つに分かれる。

1. **`mktemp` が dir を作ってから、次の行の `trap` が後片付けを登録するまでの間に TERM が届く**。bash はまだ handler を持たないので、そのまま死ぬ。空の dir が残る
   (2 回目の 3 回のうち 2 回。1 回目の「TERM で死んだ」1 回も同じ形とみられる)
2. **グループへの TERM を受けなかった `mktemp` の子が、親が死んだ後に dir を作る**。2 回目の残りの 1 回がこの形だった。
   通しの実験の「呼び出し元を読めなかった」2 回も、この形と合う (shim が親のコマンド行を読めないのは、親がもう居ないとき)。
   fork と、グループへの kill が重なると子が合図を受け損ねる、という説明は確かめていない
3. 1 回目の残りの 2 回 (終了コード 1 と 0) は `trap` を張った後に残っている。中身を記録していなかったので、仕組みは分からない。2 回目の 300 回には出なかった

1 と 2 は検査の中の行の順では塞げない。`trap` を先に書いても、`mktemp` が dir を作ってから親の bash が名前を受け取るまでの間は残る。2 は、検査の bash が死んだ後に起きる。

### CI での頻度

2026-12-29〜2027-01-02 の Tests 40 本 (成功 22・失敗 7・取り消し 11) のうち、成功の 22 本は全 job のログを、失敗の 7 本は失敗ログを読んだ。

- `/private/tmp/ttdl.*` が出たのは、53279571043 の 1 本だけ
- 成功の 22 本で、空の `$TMPDIR/tmp.*/` が増えたと出たのは 3 本。53088479679 と 53094808116 は、`test_pre_push.sh` を回した job (rest3) に 1 個ずつ (一時領域だけなので緑)。
  52489166407 は job `rest` に 2 個。この run の `test_pre_push.sh` は別の job (rest2) で走っていたので、別のテストのもの
- ほかの失敗 6 本の失敗ログに、`ttdl` と一時領域の行は無い。このうち 3 本はテストの失敗で、残りの 3 本は失敗ログが空だった
- どのテストが残したかは、ログからは決まらない (`outside_files.py` は path しか出さない)

### 確かめていないこと

- CI で残った 2 つを作った呼び出し。`ttdl` は期限の検査のものだが、ケース 14 が起こした hook の中のものかは、ログからは決まらない。`tmp.5s93DHPGjO` はどのスクリプトのものかも分からない
- 上の 3 の仕組みと、2 の説明
- CI の runner での割合 (上の 23 本の観測だけ。`test_pre_push.sh` は開発機より遅く、赤くなった job では 109 秒かかっていた)

## 対応方針

守りたいこと: **hook が途中で止められても、検査の作った一時 dir は残らない**。ケース 14 が今見ているのはプロセスだけで、dir は見ていない。

| 案 | 何が起きるか | 残るもの |
|---|---|---|
| A. ケース 14 で、検査を全部偽物にする | 本物の検査を途中で止めるテストが無くなり、CI の赤の出どころが消える。6 本とも偽物にして全部の pid が消えるのを見れば、グループを全部止めることも確かめられる (今は 1 本目だけ) | 本物の push を途中で止めたときは、今までどおり残りうる |
| B. 期限の検査の template を `/tmp` から外す | 残っても一時領域の中なので、CI は赤くならない (ログに出るだけ) | 残ること自体は変わらない |
| C. hook が検査の置き場を持つ | hook が自分の一時 dir の中に検査用の置き場を作って渡し、検査はその中に作る。hook の後片付けは、止めたグループが消えるのを上限つきで待ってから、置き場ごと消す。上の 1 と 2 のどちらで残った dir も消える | 検査 4 本と hook を変える。検査を単独で回すとき (`issues.yml`・make) は、今と同じ置き場に作る |

- 推奨は C。A と B は残る原因を直さず、C は作った側の後片付けを当てにしない形へ変える。C を採らないなら A
- C で渡し方に使えるのは `TMPDIR` だが、この macOS の `mktemp -d` は template を書かないと `TMPDIR` を見ない (`man mktemp` は `_CS_DARWIN_USER_TEMP_DIR` を先に使うと書く。
  この作業でも、`TMPDIR` を差し替えた `mktemp -d` が本物の一時領域に作った)。検査の側は `mktemp -d "${TMPDIR:-/tmp}/<名前>.XXXXXX"` のように template を書く
- C のテスト: ケース 14 の偽の検査に、本物と同じ作り方で dir を作らせ、消さずに待たせる。TERM の後に、その dir が消えていることを見る。
  こうすると、残る退行が毎回赤くなる (確率に頼らない)。今のケース 14 は 300 回とも通っていて、dir が残る退行を検出しない
- 再現するときは本物の置き場で回さない。template なしの `mktemp -d` は `TMPDIR` を差し替えても本物の一時領域に作るので、上の shim のように `mktemp` ごと差し替える

## 関連して見つけたこと (この issue では直さない)

- job `rest` に、`$TMPDIR/tmp.*/` (中に `home`) が成功の 22 本のうち 18 本と 53279571043 で残っている。別のテストの残りで、一時領域の中なので赤にはならない。どのテストかは調べていない
- issues/ を変える差の `make test-unit` は `test_pre_push.sh` を選ぶ (冒頭の `test-scope` の行)。手元でも、同じ割合で残りうる

## 関連ファイル

- `githooks/pre-push` (`CHECKS`・EXIT の trap・検査を起こす loop)
- `tests/githooks/test_pre_push.sh` (ケース 14)
- `tests/issues/test_human_issues_have_deadline.sh`・`test_issue_links_valid.sh`・`test_next_claims_have_banner.sh`・`test_issue_path_refs_not_stale.sh` (`mktemp` と `trap` を持つ 4 本)
- `scripts/outside_files.py`・`scripts/outside_files_allow.txt`・`.github/actions/outside-files`
- 1241 (outside-files の検査を入れた issue)

## 進捗

- [x] CI の赤の切り分けと、開発機での再現 (2027-01-02)
- [ ] 直す案を決めて直す
