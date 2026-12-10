# 1178 (bug): ratelimit -source codex -check が、使い切った codex の週の枠を見ずに rc=0 を返す

> 🚨 **担当中: Mac (obaket の session)**（2026-12-10〜）

起票日: 2026-12-10

## 概要

2026-12-10 15:50 に、codex の週の枠 (cx7d) が 100% (リセットは 16:45) だった。このとき `ratelimit -source codex -check` は rc=0 を返した。
変更前の `-check` は 5h 枠だけを判定し、weekly 系の枠を飛ばしていた (`src/ratelimit/main.go` の `overLimit`。issue 762 の決定)。
codex 系 skill (codex-review・cross-review・codex-lead・codex-drive) は起動時にこの rc を見る。そのため、週の枠を使い切った日は、codex を起こしてから失敗に気づく。

## 対応方針 (ユーザー決定 2026-12-10)

- codex の 5h より長い枠 (weekly) を使い切った (取得時に丸めた値で 100% 以上) ときだけ、`-check` が超過 (rc=1) として 1 行出す。使い切った枠は判断材料ではなく、codex が動かない事実なので、
  「weekly 枠はユーザーが自分で把握しているので判断材料にしない」(`_claude/rules/subagent-model-tiering.md`) の例外にする
- Claude の weekly は、使い切っても今までどおり判定しない
- 使い切った weekly は「判定できた枠の数」に数えない。5h が読めないときは rc=3 のままにするため。ただし使い切りがあれば rc=1 が優先する
- 選ばなかった案: rc は変えずに注記だけを出す (skill は rc しか見ないので止まらない)、今のまま (762 を維持)

## 受け入れ条件

- [x] cx7d 100% で `-source codex -check` が rc=1 と `codex cx7d 100% (… にリセット)` を出す。99%・リセット済み・Claude の 7d 100% は rc=0
- [x] 判定を外す変異と、Claude の枠を除く条件を外す変異で、それぞれテストが赤になる
- [x] 「-check は 5h だけ」と書いた文書 (rule・hook のコメント・README・issue 762) を直した

## 関連ファイル

- `src/ratelimit/main.go` (`overLimit` / `exhaustedCodexWeekly`) / `src/ratelimit/main_test.go` (`TestCheckReportsExhaustedCodexWeekly`)
- `_claude/rules/subagent-model-tiering.md` / `_claude/hooks/ratelimit-warn.sh` / `src/ratelimit/README.md` / issue 762

## 進捗

- 2026-12-10: 起票した (obaket issue 1824 の作業中に、codex の週の枠が 100% なのに `-check` が rc=0 を返したのを見た)
- 2026-12-10: 実装した (commit「ratelimit: 使い切った codex の weekly を -check で超過として出す」)
  - `go test ./...` (src/ratelimit) は緑。新しいテストは 5 ケース
  - 変異 1: `overLimit` から `exhaustedCodexWeekly` の分岐を外す → 「使い切ったら超過」「5h が読めなくても超過」の 2 ケースが赤
  - 変異 2: `src == srcCodex` を外す → 「Claude の weekly は超過にしない」の 1 ケースが赤
- 2026-12-10: codex の敵対的レビュー (gpt の read-only、全 3 件 + 文書 2 件 + 未確認リスク 3 件)
  - 採った: pro-con の `dispatcher/review.go` が rc=1 を「枠が尽きかけ」と書いていた → 「5h 枠が閾値を超えた・weekly を使い切った」へ。
    `_claude/skills/codex-drive/parallel-launch.md` の「`ratelimit -check` が見ない枠」→ 使い切る前の weekly・クレジットに限定。本文の時制 (変更前の動き)
  - 却下 (記録のみ): ①99.5% が丸めて 100% になり超過に数える → 残り 0.5% では run が持たないので使い切りと同じに扱う (コメントに理由)。
    ②7d 以外の 5h より長い枠も対象になる → codex の枠はどれを使い切っても動かないので広いままにし、文言を「5h より長い枠 (weekly)」に合わせた。
    ③`-source all` で Claude が判定不能でも codex の使い切りで rc=1 → 「超過は判定不能より優先」は今までの規則どおり。`-source all -check` を使う呼び出し元は repo に無い (hook は `-source claude`、skill は `-source codex`)
  - 未確認リスク: `resetsAt: null` (Unused) や `resetsAt: 0` のまま 100% を返す応答があれば取りこぼす (実データは未観測)。`-cached` は古いキャッシュで答えるので、使い切った直後は次の更新まで rc=0 のことがある
