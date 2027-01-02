---
paths:
  - "_nviminit.lua"
  - "nvim/**"
  - "_tmux.conf"
  - "scripts/tmux_*"
  - "scripts/lib/tmux_*"
  - "zshlib/**"
  - "_zshrc"
  - "bin/tmux-toast"
  - "src/glogx/**"
  - "vendor/nvim-plugins/**"
  - "vendor/tmux-plugins/**"
  - "tests/run_bench.sh"
  - "tests/bench_stats.sh"
  - "tests/check_bench_budgets.sh"
  - "tests/*/bench_*"
---

# nvim / tmux / zsh / glogx 系の変更を push したら、Bench をウォッチしてデグレ確認までがタスク

## ルール

- **以下のパスに触れる変更を push したら、その commit の CI (Bench workflow を含む全 run) の
  完了を watch し、デグレしていないことを確認してからタスク完了を報告する**。push して
  「CI はそのうち通るはず」で終わらない
  - 対象パスはこの rule の `paths:`。Bench が起動するのは `.github/workflows/bench.yml` の `paths` に当たる push だけで、
    `make test-bench-paths` がこの rule の対象を全部含むことを見る。当たらない push では Bench の run は無い (`ci-log -w Bench` は rc=4)
- 測定結果の正本は 2 箇所 (どちらも tests/run_bench.sh → tests/bench_stats.sh が出力):
  - **人間向け**: 各 Bench run の Step Summary (markdown。run ページの Summary タブ)。
    **直近 5 run のプールとの比較テーブル (median + Mann-Whitney U 検定 + 較正器正規化) が自動で載る**
    (baseline 台帳は Actions cache で持ち越し。green run のみ save = 赤 run は基準を汚さない)
  - **機械向け**: ジョブログの `metric=<name> ms=<value>` 行 (per-metric min)。
    `gh run view <run-id> --log | grep 'metric='` で取得する (Step Summary は API 非公開のため、
    ログ出力が CLI で数値比較できる唯一の経路)
- **完了報告には対象 metric の before/after を表で提示する**: Step Summary の自動比較
  テーブル (上記) の該当 job 分を転記すればよい。nvim を触ったら nvim 系、tmux を触ったら
  tmux/zsh 系、と変更に対応する bench job の metric を貼る。予算 green でも省略しない
  (予算は桁級回帰の安全網で、微デグレの追跡と「変わっていない」ことの提示は
  この比較が担う)。「🔺 悪化 (有意)」が出たら 1〜3 の対処判断に進む
- 直近 5 run のプールとの比較は、push の後に CI の傾向の変化を知る合図。変更を採るかを決める比較は、
  `perf-claims-need-measurement.md` のとおり同じ条件で続けて測る A/B で行う (プールは別の時間帯の run なので、差の大きさを採否の根拠にしない。ユーザー決定 2026-12-03)

## 判定保留 (🚨) が出ていたら、まず同じコミットで Bench を再実行する

**「🔺 悪化」より先に、その run が比較に足る環境だったかを見る。** 較正器の cur/baseline 比が
1±25% を外れた run では rel metric の判定を出さず `🚨 判定保留 (環境差 ×N.NN)` になる
(実装は `tests/bench_stats.sh` の `CALIB_TRUST_BAND`)。CLI からは Step Summary が見えないので、
ジョブログの `bench_env_shift=<比> trusted=<yes|no>` 行で同じことが分かる
(`gh run view <id> --log | grep bench_env_shift`)。

- `trusted=no` の run の数字を「デグレ/改善の根拠」として報告しない。**同じコミットで Bench を
  再実行** (`gh run rerun <run-id>`) し、trusted=yes の run で判定する。打つ前に、master でそれより後の Bench の run が走っていないことを確かめる (再実行すると、走っている後の run が取り消される)
- 再実行でも同じ数字が出たら環境ではなくコードなので、下の 1〜3 へ進む
- 起源: run 30683781313 は較正器 ×1.5 の混雑下で `render_large_patch` が換算後も +25% 残り、
  コードに機構が無いのに悪化と読めた。同コミットの再実行で 0.940 (基準 0.950) に戻り flake と確定

## デグレしていたときの対処

1. **真のデグレ (意図しないコスト増)** → 「効果がなかった修正は revert」の原則
   (CLAUDE.md「不具合対応の原則」) に従い、原因 commit を特定して revert または修正。
   直るまでタスク完了を報告しない
2. **意図したコスト増 (機能追加の対価)** → budgets ファイル (`tests/*/bench_budgets.ci`) を
   CI 実測ベースで追従させる。予算の根拠コメント (実測値・margin) も同時に更新する
   (追従漏れで master が赤くなった実例が bench.yml ヘッダにある)
3. **flake の疑い (共有 runner の混雑)** → Bench だけ再実行 (workflow_dispatch / rerun)。
   複数回の min (回数は `tests/run_bench.sh` の BENCH_RUNS) + 混雑補正 (startup の rel) を突き破る単発ノイズは稀なので、再実行でも赤なら
   flake と断定せず 1/2 に戻る

## watch の実務

- run の特定と失敗ログは `bin/ci-log` (`.claude/rules/use-ci-log-for-ci-inspection.md`)。
  完了待ちは同じ rule の手順どおり `ci-log -w -f Bench <sha>` で run を名指しして待ち、報告の前に引数なしの `ci-log` で他の run の失敗も見る
- ホットパス (hook 経路・描画ループ・起動列) に触る規模の変更は push 前にローカルでも
  `tests/nvim/bench_nvim.sh` (BENCH_BASELINE=1) / `tests/tmux/bench_tmux.sh` を回し、
  実測の変化を commit メッセージに残す
- **手元で時間を測る run (上の bench の script と、変更の前後を比べる使い捨ての計測) は、`serial-run -- <コマンド>` で、重い検査と同じ直列の列に入れて回す**。
  hook が列に入れるのは make の test・lint の target や `go test` で、script をじかに起こす計測は入らない。
  列の外で回すと、ほかのセッションの検査と重なっても分からず、どの値が乱されたかを後から言えない。
  retro 1266 では、同じコードの中央値が 329.7ms と 300.8ms で食い違い、2 回とも採る値に使えなかった

## なぜ

パフォーマンス回帰は機能テストでは捕まらず、放置すると「いつからか遅い」だけが残って
原因 commit の特定コストが跳ね上がる。Bench workflow は測る対象を変えた push ごとに予算ゲートを回している
ので、**push 直後に watch して原因 commit が 1 つに絞れている瞬間に検知する**のが最安。
この repo はレイテンシ最適化 (REPLY 契約 / fold 凍結 / fork 削減) に投資してきており、
その資産を守る回帰ゲートの運用側がこのルール。

## 関連

- `.claude/rules/use-ci-log-for-ci-inspection.md` — CI ログ確認の一本化 (本ルールの下請け)
- `tests/run_bench.sh` — 複数回実行 (回数は同スクリプトの BENCH_RUNS が出典) → 統計集約 (bench_stats.sh) → 直近 run プールとの比較つき Step Summary + ログ出力 → 予算チェックの実体
- `docs/feedback-nvim-tmux-2026-07-29.md` — 実測値の基準 (2026-07-29 時点のローカル値)
