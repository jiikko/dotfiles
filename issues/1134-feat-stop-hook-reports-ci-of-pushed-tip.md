# 1134 (feat): 完了の報告の前に、このセッションが push した commit の CI を Stop hook が自分で引いて知らせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-02

## 概要

`.claude/rules/use-ci-log-for-ci-inspection.md` は「CI を待たずに push を重ねたときも、完了の報告の前に最後の commit で引数なしの `ci-log` を 1 回打つ」と書く。
ユーザーの方針は「作業中の CI の取り消しは許容、確認は後回し」(push ごとに待たない) なので、確認する時点は完了の報告の前の 1 回だけになる。
その 1 回を忘れて赤いまま完了を報告した例が続いている:

- retro 814: src/glogx の赤を 4 run 続けて見落とし、ユーザーが見つけた
- retro 1015: push を 10 回重ね、一度も CI を見ないまま「全部 master に push した」と報告した
- retro 689: 名指しで待った 3 本の緑を見て、名指ししなかった workflow の赤を 10 本見逃した

rule の文はもう足りている。抜けるのは「打つのを思い出す」所で、ここを Stop hook で取る。

## ユーザーの意見 (2026-12-02)

「dotfiles は CI の費用が無料なので緑が前提だが、private な obaket などは CI が落ちていても普通。ensure (block) にするのは too much かも」。
これを受けて、この issue の方針を次の 2 つに決める:

- **block しない。知らせるだけ** (Stop の注入)。完了の報告に CI の状態を書かせる材料を渡すところまで
- **対象は CI が緑であるのが前提の repo に限る**。dotfiles で有効にし、他の repo は明示して有効にしたときだけ見る (有効にする方法は設計時に決める。repo の中の設定ファイルか、hook の側の一覧)。
  CI が赤いのが普通の repo で毎回知らせると、知らせが読まれなくなる

## 設計の前提 (反証レビューで分かった制約)

- **Stop の時点では、最後の push の run はまだ走っているか、取り消されていることが多い**。`.github/workflows/` の 38 本のうち 37 本が
  `cancel-in-progress: true` で (2026-12-02)、Tests の 1 本は 10〜15 分かかる (issue 1000)。最後の push の直後に完了を報告する場面 (1015 の形) では、
  見えるのは「走っている」か、前の push の「取り消し」だけになる。「走っている → 注入して印を付け、二度と見ない」では 1015 を捕まえられない
- **`ci-log` の引数なしは、HEAD の祖先の各 workflow の最新の赤を全部出す** (`bin/ci-log` の `merge-base --is-ancestor` の段)。祖先には他のセッションの commit が入るので、
  そのまま使うと他人の赤で止まる。自分の push の後に他人が push して自分の run が取り消されると、自分の commit を含む完走した run は他人の commit の run になる
- `bin/ci-log` は cancelled と結論の無い run を読み飛ばす (`recent_tsv` の `select(.conclusion != null and .conclusion != "cancelled")`)

## 対応方針 (案。設計時に上の前提で詰める)

Stop hook が (対象の repo だけ):

1. このセッションが push した commit の範囲 (repo ごとの先端) を知る。transcript の `git push` から拾う案は、1133 の道具が push すると見えなくなる
   (`commit_followup_check.py` の冒頭は、別の道具が作った commit を検出しないと書く)。道具が session の印を残す形にするかを 1133 と一緒に決める
   - 1133 で決めたこと: `bin/land` は transcript に `git push` を出さずに push する。代わりに `land: pushed <sha> to origin/<branch>` の行を出すので、
     検出はこの行も拾う形にする (session の印のファイルは作っていない)
2. その先端の commit に対する run を workflow ごとに見て、状態を分ける:
   - 赤 → 失敗した workflow と run の ID を添えて知らせる
   - 走っている → 印を付けずに「走っている」と知らせる (次の Stop でもう一度見る。完了の報告をし直す前に見られるように)
   - 取り消し → その後の他人の commit の run を見るか、「判定できない」と出すかを決める (緑扱いにしない)
   - 緑 → 無言
3. 赤を知らせるのは同じ run で 1 セッション 1 回

止めない (知らせもしない): 対象でない repo・push していないセッション・GitHub に remote が無い repo・`gh` が無い / 認証切れ (warn を残して通す。`warn-log-on-unexpected-behavior.md`)。

## 受け入れ条件

- [ ] `gh` を差し替えたテストで: 赤 / 走っている (次の Stop でも見る) / 取り消し / 緑 / gh の失敗、の 5 つの扱いを確かめる
- [ ] 対象でない repo では何も出さないことを確かめる
- [ ] 他のセッションが後から push した場合に、他人の commit だけが原因の赤で止めないことを確かめる
- [ ] settings の hook の `timeout` に収まる (gh の呼び出しは repo ごとに 1〜2 回)。超えたときに Stop を止めないことを確かめる
- [ ] 実装をわざと壊して確かめる: 赤の判定を外すと、赤の場面を作るテストが落ちる / 「走っている」で印を付ける形に戻すと、2 回目の Stop で赤を見るテストが落ちる

## 決めること

- 対象の repo を有効にする方法 (repo の中の設定ファイル / hook の側の一覧)
- 新設か、既存の Stop hook (`issue-progress-check`・`commit-followup-check`) に相乗りか
- 1133 の `bin/land` が CI を待つ形を取るなら、役割が重ならないようにする

## 関連ファイル

- `.claude/rules/use-ci-log-for-ci-inspection.md` / `bin/ci-log`
- `_claude/hooks/commit-followup-check.sh` / `_claude/hooks/lib/commit_followup_check.py` (transcript から commit を拾う作り)
- `.github/workflows/` (concurrency) / issue 1000 (Tests の所要)
- memory: CI は push のときだけ起動し、作業中の確認は後回しでよい

## 進捗

- [x] 知らせ方を決める (ユーザー決定 2026-12-04): **赤は 1 run につき 1 回だけ block** して、モデルに完了の報告へ赤を書かせる。
  走っている・取り消し・判定できないは `systemMessage` でユーザーにだけ出す (モデルに続きを処理させない)
- [x] 対象の repo の決め方 (ユーザー決定 2026-12-04): **repo の中の印のファイル** を commit した repo だけを見る。dotfiles には同じ変更で置く
