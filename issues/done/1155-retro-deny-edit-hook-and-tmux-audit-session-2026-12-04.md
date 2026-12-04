# 1155 (retro): issue 1145 (edit-guard) と tmux 監査 (1150) のセッションの振り返り

起票日: 2026-12-04

## 概要

1 つのセッションで tmux の監査 (issue 1150) と、検証が走っている作業ツリーへの Write / Edit を止める hook (issue 1145) をやった。
踏んだ所は transcript (6519 行) を読み取りだけのサブエージェントに洗わせて 14 項目を拾い、ここでは回りくどさが大きかったものと、他の作業でも同じ形で起きるものを残す。

## どこで踏んだか

1. **CI の完了を待つ `gh run watch --exit-status` が、GitHub の一時的な 502 で途中で抜けた**。
   210c45fde の Tests の run (47236049932) で `failed to get jobs: HTTP 502: Server Error` が 4 回出た (最初の watch で 1 回、60 秒おきに 3 回まで回す再試行で 3 回とも)。
   jobs の API を使わない `gh run view --json status,conclusion` の 30 秒おきの読み取りに張り直して、3 本目の待ちで完了を見た。
   一時的な外部の失敗を間隔を空けて上限つきで再試行する規範は `~/.claude/CLAUDE.md` にあり、そのとおりに再試行したが、その再試行を毎回手で組んだ。
   `.claude/rules/use-ci-log-for-ci-inspection.md`・`bench-watch-after-push.md`・`bin/land` の最後の案内・skill codex-drive は `gh run watch` で待つ形を案内している
2. **`bin/land` を worktree の中から打つと、land が成功しても Bash の結果が rc=1 になることがある**。land は最後に worktree を消すので、
   その Bash の終わりにシェルの cwd が消えている。worktree の中から打った 3 回の land のうち 2 回 (1150 と 1145 の実装) で
   `pwd: error retrieving current directory: getcwd` が出て rc=1 になり、成否を land のログと git state で確かめ直した。1145 を done へ移した 3 回目は出なかった
   (どの条件で出るかは確かめていない)。tmux 側では、実装をわざと壊して確かめるために作った worktree を消した直後の Bash が「Working directory … no longer exists」で実行されなかった
3. **実装をわざと壊してもテストが落ちない形が続いた**。1145 では、`mutate-verify-list` で 1 回目に当てた 9 本のうち 3 本と、2 周目の `relUnder` を文字列の比べに戻した 1 本でテストが緑のままだった。
   原因のうち 2 つは、テストの起こした子に親の環境が引き継がれたこと:
   - 人の global の gitignore が `tmp/` を ignore していて、`tmp/` を止めない判定を外しても、ignore の判定が先に通していた
   - テストの子が親の `PWD` を継ぎ、serial-run が札に書く cwd の綴りが、試したかった綴り (symlink を挟んだもの) にならなかった
   「環境が挙動を止めていないかを疑う」は `verify-execution-not-just-exit-code.md` と `_claude/rules-checklists/mutation-verify-new-tests.md` の「red の読み方」にあるが、
   どちらも「挙動を止める」設定を名指ししていて、`PWD` のように試す入力 (cwd の綴り) を決める環境変数には触れていない
4. **root の `make test` が最後まで `test-instruction-budget` で赤く、land を 3 回とも `--untested` で通した**。他の repo の層が `OTHER_REPO_RESERVE` を 7 字超えていた
   (1044 は done のまま再発)。報告には書いたが issue は起こしておらず、同じ赤をセッションごとに帰属し直していた (1150 と 1145 で 2 回)。
   `--untested` は検査が壊れたときの口で、全部のセッションがこの口を使うと、`bin/land` の「最後に緑で終わった検査が見ていたか」の照合が働かなくなる
5. 敵対的レビューの 2 周目で、1 周目の修正 (covers から `realPath(cwd)` を外した) の作った退行が見つかった。symlink を挟んだ cwd で check-ignore が rc 128 になり、hook は判定せずに通していた
6. `git check-ignore` に `--literal-pathspecs` を記憶で付け、rc 128 で全部の判定が fail-open になった (テストで即座に分かった)
7. `bin/serial-run` に足した `go_autobuild_exec` の行が、`tests/bin/test_go_autobuild_warmup.sh` の前提 (src dir を字面で書く) に反し、root の `make test` を 1 周増やした
8. compaction が 8 回あり、1145 の設計レビューの結果を確かめるのに transcript を読みにいった
9. tmux の監査の途中で 5h 枠が 94% に達し、修正の途中で止めて再開を予約した
10. hook に止められた回り道 (一時領域の浅い dir の `rm -rf`・`git worktree remove` の `--force` の保険・`tmp/` の直下への書き込み) と、組み込みの安全確認に止められた 1 本の Bash (heredoc と `$((…))` を含む長いコマンド。原因の字面は未確認)
11. 小さな書き損じ (`head -0`・`grep -c` の rc を成否と読んだ)

## 提案

各項に「機械で止められるか」を添える (道具 / hook / 文)。

1. **外部の状態を待つ手順は、一時的な失敗 (HTTP 5xx・ネットワーク) で抜けない待ちの道具にまとめる** (踏んだ所 1)。機械: 道具。
   切り出し先: このセッションで実装する。`bin/ci-log` に `-w <workflow> [<commit>]` を足す (run の ID を名指しで引き、jobs の API を使わずに run の状態を読み、
   一時的な失敗は間隔を空けて上限つきで読み直し、run の結論で rc を返す)。`use-ci-log-for-ci-inspection.md`・`bench-watch-after-push.md`・`bin/land` の案内を `ci-log -w` に寄せる
2. **自分が居る dir を消す操作は、その dir の外から打つ** (踏んだ所 2)。機械: 文 (`bin/land` は既に `<worktree>` を引数に取るので、道具は足さない)。
   切り出し先: このセッションで直す。`worktree-per-session.md` の「worktree の中で `bin/land` を打つ」を「本体の checkout から `bin/land <worktree>` を打つ」に直し、
   `bin/land --help` の「いつ使う」も同じ形にする。rc=1 になる条件は確かめていないので、land に cwd の失敗を説明する出力は足さない
3. **子を起こすテストで、子が継ぐ環境 (`PWD`・`HOME`・global の設定) が、試したい挙動を先に決めてしまわないかを確かめる** (踏んだ所 3)。機械: 文 (何を継がせるかは試す挙動ごとに違い、字句で決まらない)。
   切り出し先: `_claude/rules-checklists/mutation-verify-new-tests.md` の「red の読み方」にある「手元の環境がその挙動を既に止めていないかを疑う」の項を、
   入力を決める環境変数 (`PWD`) まで広げる (新しい項にしない。起動時に読まれないので常時読み込みの量を増やさない。global の層は上限まで残り 19 字)
4. **全セッションに当たる赤 (master の木でも赤い検査) を理由に gate を飛ばすときは、issue を起こして push し、その番号を飛ばす理由に書く** (踏んだ所 4)。機械: 文。
   「落ちた検査の open の issue を探す」は `instrument-before-second-fix.md` の手順 3 に既にあり、足すのは「無ければ起こす・番号を理由に書く」の部分。
   land に `--untested` の理由の issue の実在を確かめさせる案は採らない: 検査そのものを直す push のような、issue の無い正当な `--untested` まで止める。
   切り出し先: `worktree-per-session.md` の `--untested` の項に追記する。今回の赤は 1156 に起こした
5. **サブエージェントの返答で届いたレビュー・監査の結果も、受け取った時点で結論と却下の理由を issue に書く** (踏んだ所 8)。機械: 文。
   `move-report-conclusions-to-issues.md` の発動点は「`./tmp` に書き出した瞬間」で、会話の中にしか無い結果は入らない (このセッションでは、1145 の設計レビューの結果を
   compaction の後に transcript から読み直した)。切り出し先: `move-report-conclusions-to-issues.md` の発動点に追記する (`paths:` の rule なので常時読み込みの量は増えない)

却下:

- 踏んだ所 5: 却下。`list-masked-failure-modes-before-removing-guard.md` (外す分岐が防いでいた失敗を先に挙げる) が同じ発動点で既にあり、
  `adversarial-review-own-safeguards.md` §7 (直した差分にもう 1 周) がこの退行を捕まえた。仕組みは働いている
- 踏んだ所 6: 却下。`measure-external-cli-streams-separately.md` の「記憶にある道具の挙動も同じく仮説」が既にあり、テストが即座に検出した
- 踏んだ所 7: 却下。root の `make test` (変更を検査する設計された gate) が検出した。字面の前提は検査が守っている (局所)
- 踏んだ所 9: 却下。`subagent-model-tiering.md` の 5h 枠の項 (大きな作業の前に見る・リセット後に回すなら予約する) のとおりに止めて予約した
- 踏んだ所 10: 却下。hook は設計どおりに止めた。組み込みの安全確認は 1 回だけで、原因の字面が確かめられていない
- 踏んだ所 11: 却下。局所の書き損じ
- tmux の push (207e05ed5) で Tests (`tests/devtool/test_mutate.sh` の INT の 1 ケース) と Bench (40 分の上限で取り消し) が赤だったが、後の push の run は両方緑で、再発していないので起票しない
- Stop hook `issue-progress-check` が、このセッションで本文を書き換えていない issue (1069・1087・1126) を更新漏れとして名指しした。1 回だけで原因 (差分をどの単位で帰属しているか) が確かめられていないので、記録だけにする

## 進捗

- [x] 提案 1 (`ci-log -w`): 「feat(ci-log): CI の run が終わるまで待つ -w を足す (retro 1155)」ほか 6 commit
  - 入口の寄せ: 「docs: retro 1155 の提案を入口へ当てる …」と「chore(land): 段 8 の説明を ci-log -w に揃え …」。
    対象は `use-ci-log-for-ci-inspection.md`・`bench-watch-after-push.md`・`bin/land` の案内・skill codex-drive の phases-4-7
  - テスト: `tests/bin/test_ci_log.sh` は 74 件 (bash と /bin/bash。`RUNTIMEOUT=/nonexistent` を継いでも同じ)
  - 実装をわざと壊してテストが落ちるかを `mutate-verify-list` で確かめた。壊し方は 18 通りで、どれでもテストが落ちた
    - 失敗の回数の扱い: 結論が空の回に戻す / 読めた回に戻さない / 上限を外す
    - 結論の読み方: cancelled や skipped を success と読む / 状態が空の応答を読めた回と数える
    - gh の呼び方: runtimeout を通さない / 継いだ RUNTIMEOUT を使う / run view に ID を渡さない / gh の上限 0 を通す / sleep を外す
    - ID を引く段: 一度の失敗で抜ける / 名前の誤りを読み直す / push 済みかを出力の有無で判定する / まだ無いことを毎回言う
    - 期限: 現れるまでの期限を外す / 期限で諦めない / 直前の失敗を見ない / 失敗の印を倒し忘れる
    - 初回は、現れるまでの期限を外してもテストが通った。全体の期限が同じ rc と文言で抜けたため。秒数の文言で見る形に直し、落ちることを確かめた
  - 敵対的レビュー: opus 3 体 (壊す・素通り・回帰) と、直した差分への opus 1 体
    - 採った P2: gh の失敗が続く間に現れるまでの期限が来ると、rc=4 (paths filter で起動しない) を返していた (3 体とも)。
      止まった gh api を、出力の有無で「commit は在る」と読んでいた
    - 採ったテストの穴: 偽の gh が run の ID を見ない / 間隔が 0 でしか動かない / 続けた失敗を数えない、など
    - 2 周目の P3 は 4 件で、全部採った (期限のケースの判定・失敗の後に run が無いケース・文言・見つからない workflow の案内)
    - 却下: 止められると一時ファイルが残る (bash は SIGTERM でも EXIT の trap を走らせる。実測で rc=143、ファイルは消えた)
    - 却下: 期限を最大約 150 秒過ぎる (3600 秒に対して小さい。分岐を増やさない)
    - 却下: `CI_LOG_WAIT_INTERVAL=0` を通す (テストを即時に回すのに要る。明示して渡したときだけ起きる)
    - 却下: gh api の失敗でも「gh run list に失敗しました」と出す (変更前からの文言。直前の行に rc と出所が出る)
    - 未確認のリスク: 同じ commit の PR や workflow_dispatch の run を返しうる (-i と同じ照合で、変更前から。PR の run の headSha の形は未確認)
    - 未確認のリスク: gh が端末で入力を求めて止まる (起きるかは未確認。起きても上限まで読み直して rc=1)
- [x] 提案 2 (land を worktree の外から打つ): 「docs: retro 1155 の提案を入口へ当てる …」で `worktree-per-session.md` と `bin/land --help` を直した
- [x] 提案 3 (mutation-verify のチェックリスト): 同じ commit で `_claude/rules-checklists/mutation-verify-new-tests.md` の既存の項に子の項を足した
- [x] 提案 4 (`--untested` の前に issue を起こし、番号を理由に書く): 同じ commit で `worktree-per-session.md` の `--untested` の項に足した。今回の赤は 1156
- [x] 提案 5 (サブエージェントの返答で届いた結果も issue に書く): 同じ commit で `move-report-conclusions-to-issues.md` の発動点に足した
- [x] 反証レビュー (opus 1 体。P2 5 件・P3 4 件。全部採った: 502 の回数・land の rc=1 が 3 回中 2 回で条件が未確定 (提案 2 を文に下げた)・提案 3 の追記先は既存の項・
  却下していた踏んだ所 8 は既存の rule の発動点に入らない (提案 5 にした)・提案 4 の半分は既存・寄せる先に codex-drive が漏れていた)
