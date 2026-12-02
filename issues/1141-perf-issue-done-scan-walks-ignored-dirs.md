# 1141 (perf): issue_done.sh の参照探しが ignore された dir (node_modules など) まで歩いて遅い

起票日: 2026-12-02

## 概要

`scripts/issue_done.sh` の `scan_candidates` は、移す issue を指す参照を `grep -r` で repo の木全体から探していた。node_modules のような ignore された大きい dir まで歩くので、大きい repo では 1 回の走査に 30 秒あまりかかる。走査は issue 1 件につき 3 回 (着手前の canary・手順 4・事後条件) 走る。

## 詳細 (実測 2026-12-02、pj_energy_matching)

- 木のファイル数は `frontend` が 125034 で、ほとんどが `frontend/node_modules` (ignore されている)。`git ls-files -co --exclude-standard` (追跡されているもの + ignore されていない未追跡のもの) は 16659 件
- `/usr/bin/grep` (スクリプトの中で使われる BSD grep) で、元の走査と新しい走査を交互に 3 回ずつ流した。元は 32.1 / 31.8 / 32.1 秒、新しい方は 3.69 / 3.66 / 3.68 秒。ファイルのキャッシュが温まった状態で、測っている間に別の検証が背景で走っていた (両方に同じ負荷が掛かる)
  - 🚨 Claude Code の Bash の `grep` は ugrep の関数で、同じ元の走査が 0.35 秒で返った。スクリプトは `/usr/bin/grep` を使うので、測るときは `/usr/bin/grep` を名指しする
- 1132 を流し直したときの 35 秒は、新旧の比較の前の 1 回目の値

## 対応

- 歩く範囲を、git の作業ツリーでは `git ls-files -z -co --exclude-standard` の一覧に絞る。一覧は起動時に 1 回取り、取れなければ何も動かさずに止める
  - issues/ は移動でファイルが動き、ignore されている repo もあるので、毎回 `find` で全部歩く
  - git の外と、BASE_DIR (ISSUES_DIR の親) が repo の root でないときは、今までどおり木を全部歩く。外側の repo の ignore された dir の中 (tmp/ の下の fixture など) で外側の一覧を使うと、ls-files が rc=0 で空を返し、issues/ の外を探さないまま緑になる
  - 着手前の canary を、git の一覧の側にも張る。src は issues/ の find からも見つかるので、元の canary だけでは一覧の側の破損 (空・パスの結合の誤り) を見ない。src が一覧に載っているかは、結合する前の一覧で見る (結合した方で見ると、結合の誤りでこの確かめごと飛ぶ)。issues/ が ignore された repo では src が一覧に載らないので、この確かめはできない
  - 一覧のうち symlink・通常ファイルでないもの (FIFO・消えたファイル) は grep に渡さない。grep は名指ししたファイルの symlink をたどり、手順 4 が相対リンクを symlink の置き場の dir から解いて指す先へ書き込む。`grep -r` は symlink をたどらなかったので、この形は新しい書き方で初めて起きる
- 挙動の変化: ignore されたファイル (tmp/ のレポート・node_modules) と、submodule・未追跡の入れ子の repo (ignore されていない worktree など) の中のファイルの参照は張り直さない (どちらも一覧に dir 1 行で載り、通常ファイルでないので渡さない。submodule は手元で確かめた)。pj_energy_matching では `tmp/issue-sync-20261202/1132-draft.md` が当たらなくなった (当たりが 2 件から 1 件)。usage にも書いた

## 進捗

- [x] `scan_candidates` を `scan_files` (一覧 + issues/ の find) と `xargs -0 grep` に書き換えた。usage に探す範囲を足した
- [x] `tests/issues/test_issue_done.sh` に 2.10 の追加 (ignore されていない docs/ の FIFO。git は未追跡の FIFO を一覧に出さないので、`-f` の除外は試していない) と 2.11〜2.15 (ignore された dir / issues/ が ignore された repo / git の外 / 追跡された symlink / 外側の repo の ignore された dir の中) を足した。global の ignore (`tmp/`・`vendor`・`node_modules`) が手元と CI で違うので、`GIT_CONFIG_GLOBAL=/dev/null` で揃えた
- [x] 実装をわざと壊す 5 通りを `mutate-verify` で当て、5 通りとも想定の検査で落ちた (未追跡を外す `-co`→`-c` / ignore も歩く `--exclude-standard` を外す / issues/ の find を外す / symlink の除外を外す / git の外の find を `:` に)。テストの中の既存の壊し方 empty-scan は、当て先を新しい行に移した
- [x] 反証レビュー 1 周目 (opus、読み取りのみ): P2 が 3 件・P3 が 3 件
  - P2-1 外側の repo の ignore された dir では一覧が空のまま緑 → 再現した。repo の root のときだけ一覧を使うようにし、2.15 を足した
  - P2-2 canary が一覧の側の破損を見ない → 一覧の側の canary を足した
  - P2-3 2.10 の追加の FIFO は一覧に載らない → 再現した (`git ls-files -o` に出ない)。テストと本文の説明を直した
  - P3-1 入れ子の repo の中も張り直さなくなる → 本文の「挙動の変化」に書いた
  - P3-2 BASE_DIR が .git の中・bare repo だと止まる → repo の root の判定で、木を全部歩く側に入るようになった
  - P3-3 2.14 の `-L` の assert は判別しない (`cat >` で書くので symlink のまま残る) → 消した
- [x] 直した後の木で 7 通りの壊し方を当て直し、7 通りとも想定の検査で落ちた (上の 5 通り + repo の root の判定を外す + 一覧のパスの結合を壊す)
- [x] 反証レビュー 2 周目 (opus): P2 が 1 件・P3 が 2 件
  - P2-1 一覧を読む関数が `[ … ] && printf` で終わり、一覧の最後の行が通常ファイルでないと rc=1 になる。`< <(scan_candidates …)` の中 (set -e を引き継ぐ) で、issues/ の find まで届かない → bash 5 と 3.2 で再現した。if の形に直し、2.12 に最後の行の symlink を足した。`&&` の形に戻すと 2.12 が落ちることを `mutate-verify` で確かめた。同じ形 (最後の文が `&&` の列の関数) は、このスクリプトに他に無い
  - P3-1 repo の root の判定と結合の壊し方はテストに残っていない → 結合の壊し方を `check_mutant list-join-broken` に入れた。これで、一覧の側の canary を飛ばす退行 (`in_scan_list` を常に偽) も捕まる。root の判定の壊し方は外側の repo の fixture が要るので、2.15 と `mutate-verify` の記録で受ける
  - P3-2 大文字小文字の違いで一覧を使わない側へ外れうる → 遅くなるだけで正しさは変わらないので、直さない
- [x] 反証レビュー 3 周目 (opus): P1・P2 は 0 件。P3-1 の「2.12 は zz.md が一覧の最後だと確かめていない」を受けて、前提の assert を足した
- [x] `make test-dir DIR=tests/issues` は緑。`make test-lint` は最後の木で緑
