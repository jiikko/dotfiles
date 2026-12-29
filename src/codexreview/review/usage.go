package review

// Usage は help の本文。
const Usage = `codex-review — codex にコード変更をレビューさせ、全部の周の出力を 1 つの台帳にまとめる (skill codex-review の本体)

使い方:
  codex-review run [<対象>] [指定…]     レビューを通しで回し、台帳を標準出力に出す (ふつう 10〜90 分。背景で起こす)
  codex-review run --dry-run [同上]      周を起こさずに、見る差分・検出の本数・範囲に入る commit を出す
  codex-review run --resume <run>       止まった run の続きを回す (終わった周と、時間切れの周は回し直さない。検出の項目が増えたら、裏取りは回し直す。
                                        併せて渡せるのは --force だけ)
  codex-review clean <run>              run が作った worktree・一時 dir・置き場を消す
  codex-review ping [-C <dir>]          codex がコマンドを実行できるかを 1 本で確かめる (長い工程の前に打つ。枠は見ない)
  codex-review ledger [--design] [<周の名前>=]<周の dir か出力>…
                                        周の出力 (templates/round-output.md の形) を 1 つの台帳に合わせる

<対象>: 省くと未コミットの変更 / <commit> / <始まり>..<終わり> (merge-base から終わりまで)

run の指定:
  -C <dir>             対象の checkout (省くと今の dir)
  --strict             データの破壊・クラッシュ・並行処理の不整合を最優先で探す。検出 3 本
  --adversarial        壊れている前提で壊しにいく。検出 3 本
  --focus <文>         重点観点 (--focus-file <ファイル> でも渡せる)
  --detect <1〜3>      検出の本数。省くと差分の大きさで決める
  --not-critical       認証・権限・削除や消失・暗号・並行処理・状態遷移に触れない変更だと確かめた (小さい差分なら検出を 1 本にする)
  --prepare <コマンド>  実験の worktree で最初に打つ、依存の取得 (npm ci など)。Go の module は、渡しても渡さなくても取る
  --shared-tests       テストが worktree の外の固定のパス (/tmp の lock など) を取り合う repo。実験の周を並べない
  --no-mutate <理由>   変異の周を起こさない
  --sol                上位モデルの反証を 1 本足す
  --label-only         画面の文言だけの変更を 1 本で見る (台帳を作らず、本文をそのまま出す)。モード・検出・実験・重点観点の指定や --only-fixes とは同時に渡せない
  --force              枠の超過を承知で起こす

同じ変更の 2 回目からの指定 (--round と --prev の値は、前の回の報告の最後の行に出ている):
  --round <何回目か>
  --prev <始点>..<見た木>  前の回に見た変更と、その後の直しを合わせて見る
  --only-fixes             前の回の見た木からの差分 (直し) だけを見る。--not-critical を兼ねる
  --notes <ファイル>       前の回の項目をどうしたか (直した・却下した・残した)

終了コード:
  0 全部の周が終わり、どの項目も、裏取りの周が判定したか、挙げた周が実験で確かめた (m1 の項目は除く)
  1 失敗 (検出が全部失敗した・道具の誤り。シグナルで止めたときは 128 + シグナルの番号)
  2 使い方の誤り
  3 終わったが、欠けた周か、読み取れなかった行か、裏取りを通っていない項目がある (台帳の「欠けたもの」に出る)
  4 周を起こす前に止めた (枠の超過・疎通確認・差分が空)
  5 途中で枠が切れた。終わった分の台帳を出す。枠が戻ったら --resume で続きを回せる

進み具合は標準エラーに出る。所要とトークンは ~/.local/state/codex-review/history.jsonl に、報告を出すたびに 1 行ずつ残る。
`
