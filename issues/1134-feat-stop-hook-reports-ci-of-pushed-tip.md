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

- [x] `gh` を差し替えたテストで: 赤 / 走っている (次の Stop でも見る) / 取り消し / 緑 / gh の失敗、の 5 つの扱いを確かめる
- [x] 対象でない repo では何も出さないことを確かめる
- [x] 他のセッションが後から push した場合に、他人の commit だけが原因の赤で止めないことを確かめる
- [x] settings の hook の `timeout` に収まる (gh の呼び出しは repo ごとに 1〜2 回)。超えたときに Stop を止めないことを確かめる
- [x] 実装をわざと壊して確かめる: 赤の判定を外すと、赤の場面を作るテストが落ちる / 「走っている」で印を付ける形に戻すと、2 回目の Stop で赤を見るテストが落ちる

## 決めること

- 対象の repo を有効にする方法 (repo の中の設定ファイル / hook の側の一覧)
- 新設か、既存の Stop hook (`issue-progress-check`・`commit-followup-check`) に相乗りか
- 1133 の `bin/land` が CI を待つ形を取るなら、役割が重ならないようにする

決めた (2026-12-04): 有効にする方法は repo の中の印のファイル (ユーザー決定。コードでは「有効化のファイル」と呼び、知らせた run を覚える印 (session_marks) と分けた)。既存の Stop hook に相乗りせず新設した (commit_followup_check と共通なのは transcript の読み取りだけで、それは `transcript_bash.py` に切り出した)。`bin/land` は CI を待たず、待つコマンドを案内するだけなので重ならない

## 関連ファイル

- `.claude/rules/use-ci-log-for-ci-inspection.md` / `bin/ci-log`
- `_claude/hooks/commit-followup-check.sh` / `_claude/hooks/lib/commit_followup_check.py` (transcript から commit を拾う作り)
- `.github/workflows/` (concurrency) / issue 1000 (Tests の所要)
- memory: CI は push のときだけ起動し、作業中の確認は後回しでよい

## 進捗

- [x] 知らせ方を決める (ユーザー決定 2026-12-04): **赤は 1 run につき 1 回だけ block** して、モデルに完了の報告へ赤を書かせる。
  走っている・取り消し・判定できないは `systemMessage` でユーザーにだけ出す (モデルに続きを処理させない)
- [x] 対象の repo の決め方 (ユーザー決定 2026-12-04): **repo の中の印のファイル** を commit した repo だけを見る。dotfiles には同じ変更で置く
- [x] 実装 (2026-12-04): Stop hook `_claude/hooks/ci-pushed-tip-check.sh` → `_claude/hooks/lib/ci_pushed_tip_check.py`。有効化のファイル `.claude/ci-check-on-stop` を dotfiles に置いた。
  transcript の Bash の読み取りと repo の解決は `commit_followup_check.py` と共通の `_claude/hooks/lib/transcript_bash.py` に切り出した (別の commit)。
  判定の規則と承知の上の制限は `ci_pushed_tip_check.py` の冒頭に書いた (ここには写さない)
  - 拾う push: push しうるコマンド (`PUSH_CMD`。git push・land・issue_claim) の時刻の窓に入る、remote-tracking の ref の reflog の「update by push」の行のうち、
    sha が push の出力の形 (`PUSHED_SHA`: `land: pushed <sha>`・issue_claim の「push した (<sha>」・git push の `<old>..<new> … ->`・--porcelain の行) で
    新しい側に出た先端だけ。窓に入った他のセッションの push は、自分の出力では古い側か取り込みの行にしか出ない
  - 1133 で決めること (land の push をどう拾うか): reflog で拾い、自分の push かは `land: pushed` の行で見分ける。
    land はこの行を段 5 (origin に入ったことを確かめた直後) で出すように変えた (後の段 6・7 の rc=4 で止まっても出る)
  - 背景のコマンド (run_in_background・前景から自動で背景へ回されたもの) の窓は完了の通知 (user / attachment / queue-operation の行の task-notification) まで。
    通知が無ければ起動から 2 時間まで。出力はハーネスが書いたファイル (背景の出力・大きすぎて先頭だけ載った出力) の末尾から読む
  - 窓に入る自分の先端は全部、新しい順に見る。run は branch の一覧 (1 回) から取り、一覧が push の時刻まで届いていなければ commit で引く。
    push から 5 分を過ぎて全部の run が終わった先端は、緑の workflow を印に残して次の Stop から gh を引かない
  - 実データ (このセッションの transcript と本物の gh、最終のコード、2026-12-04): 1 回目の Stop は 8 秒で block を返した。止めたのはこのセッションの 3 つの先端の赤 (d498e7b15 は runner が割り当てられなかった 8 本・fb943836a は Bench・512847f9d は src/restartable)。2 回目は印があるので 0 秒で何も出さない。cwd を本体の checkout にすると、印のファイルがまだ master に無いので黙った (印の有無で対象を決める動作どおり)
- [x] 受け入れ条件のテスト: `tests/claude/test_ci_pushed_tip_check.sh` (gh を差し替える)。land の行は `tests/bin/test_land.sh` の 10 (本体の pull で止まる場合)
- [x] 実装をわざと壊してテストが落ちるかを確かめた (mutate-verify-list): 4 周目の修正の後のコードで 44 本が全部想定のテストで落ちた。5・6 周目の修正の後に、変えた箇所の 7 本 (詰め直しの失敗を書けないと数える・MOVED の 2 つ目の形を外す・行頭の照合を外す・頭だけを見る・背景の判定を外す・印の失敗でも止める・上限の後も残りの repo を見る) を当て、全部落ちた。land の行を段 8 へ戻すと `tests/bin/test_land.sh` の 10 が落ちる
- 敵対レビュー (opus、6 周):
  - 1 周目で採った指摘: 最後の先端だけを見ていた・背景の push の窓が起動の直後で閉じた・block の続きの赤が何も出なかった・push の正規表現が広い・
    action_required を緑扱い・gh に repo を名指ししていなかった
  - 2 周目: 狭めた push の正規表現が `for … do git push`・`if ! git push`・`bash scripts/issue_claim.sh`・引用符を含む `git -c` を取りこぼす
    (広い形に戻し、他人の先端は sha の照合で除く) / 通知が attachment の形で来ると窓が閉じない / 前景から自動で背景へ回されたコマンドの窓 /
    gh の呼び出しが先端の数だけ増える (branch の一覧 1 回と新しい順に変えた) / 窓に入った他人の先端の赤で止める /
    前の先端の取り消しの「判定できない」が毎回出る / ssh の Host の別名の remote / 同じ先端の重複
  - 3 周目: 「sha が transcript のどこかに出た」では、自分が git log で見た他人の sha も自分の push と読む (push の出力の形での照合に変えた) /
    背景の push の出力は transcript に載らない (ハーネスの出力のファイルを読む) / branch の一覧に先端の run が一部しか無い / 印を書けないと同じ赤で止め続ける /
    終わった先端を毎回 gh で引き直す (終わりの印を足した)
  - 4 周目: land が段 6・7 の rc=4 で止まると `land: pushed` が出ず、赤を通す (段 5 の直後に出す) /
    一部の workflow の run だけが先に出た先端を終わりと見る (push から 5 分は終わりと見ない) /
    途中まで出力してから背景へ回されたコマンドを背景と読まない (行頭・ID・出力のファイルまで照合する。実 transcript 80 本で 68 件中 66 件に当たり、外れ 2 件は引用) /
    `settled` の赤の条件が常に真 (消した) / 印を書けるかを開くだけで試していた (put の失敗を見てから止める) /
    出力のファイルが /dev/zero・FIFO だと読み切らない (通常のファイルだけを上限付きで読む) /
    branch の一覧の時刻を読めない run・時計のずれで、一覧が push まで届いたと誤る (読めない run があれば commit で引く・60 秒のずれを見込む)
  - 5 周目: 時間がかかって自動で背景へ回された形 (`Command was moved to the background (ID: x) after running for 180s.`) を背景と読まない (MOVED に足した。全 project の実 transcript で 326 件中 314 件に当たり、外れ 12 件は引用) / 印の追記は通り詰め直しだけが失敗すると止めない (`session_marks.put` が追記できたかを返す) / 時間の上限を transcript を読んだ後から数えていた (起動から数える)
  - 6 周目: 新しい P1・P2 は無し。採った P3: 上限を過ぎても残りの repo の git を呼び続ける (飛ばす) / MOVED の注記が cat の出力を考えていない (直した)。記録だけの P3: 自動で背景へ回された形の秒数が 180s 以外・分の書き方は観測していない (外れても通知の後の Stop で拾う) / 印を書けて読めない権限だと同じ赤で止め続ける (差分より前から。起きにくい)。6 周目の修正の差分 (上限の後の break と注記) は小さいので 7 周目は回していない
  - 却下した指摘: 1 周目の「cat bin/land を push と読む」は、2 周目の取りこぼしの方が重いので広い形に戻した (push でないコマンドの窓は短く、
    そこに入った先端も push の出力の照合で落ちる)。「block の続き (stop_hook_active) では止めない」は 2 周目の指摘どおり外した
    (印があるので同じ赤では繰り返さない。続きの連鎖の間に赤になった run を見逃すほうが重い)
  - 壊せなかった観点 (4 周目): 取り込みの行 (`a..X master -> origin/master`) を他人の push と読み違える形 / 時間の上限の内側の最後の先端の取り違え /
    終わりの印の値が壊れているときの例外 / `\` で継いだ行の正規表現の後戻り / commit_followup_check の窓 (master と同じ扱い)
  - 確かめていない形 (テストが無い): 出力のファイルが /dev/zero のとき止まらないこと (hook の timeout まで待つテストになるため。コードで通常のファイルだけを読む) / 上限を起動から数えること (遅い transcript を作らないと試せない。最大 222MB の transcript を読む時間は未実測)
- テストの組み方の誤りを 1 件直した: 19 は ref が既に同じ先端を指していると update-ref が reflog を書かないので、テスト 8 の行が 5 秒の窓に入ったときだけ通っていた
  (負荷の下で 3 回落ちた。窓の外の時刻で一度別の commit へ動かしてから戻す)
