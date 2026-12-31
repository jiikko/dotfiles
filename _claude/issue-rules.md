# issue 運用の共通規約（`issues/` を持つ repo 共通）

> この文書は `issues/`（または `issue/`）を持つ repo でだけ、SessionStart hook
> `_claude/hooks/issue-rules-inject.sh` がセッションへ注入する。正本は
> `~/dotfiles/_claude/issue-rules.md`。**各 repo の `issues/README.md` には repo 固有の
> 事項（採番コマンド・完了コマンド・lint・INDEX.md・固有ディレクトリ）だけを書き、
> ここにある規約を写さない**（写したコピーは更新が伝播せず、古いまま残る。dotfiles issue 401）。

## ファイル名

`NNN-<type>-<slug>.md`

- **NNN**: 連番を先頭に置く。新規採番だけは最低 4 桁にゼロ埋めする（`0001`・`0694`・`1846`、`10000` 以上はそのまま）。既存の 3 桁のファイル名・見出し・参照は変更しない。桁数を決め打ちせず、ゼロ埋めを除いた数値で比べる。**`issues/` 配下の全体**（直下・`next/`・`pending/`・
  `waiting/`・`done/`・`epic/<name>/` とその下の状態ディレクトリ）で最大番号 + 1。番号は再利用しない。
  採番前に `git fetch` して origin 側も数える（push 済みの他セッションの採番は working tree に見えない）。
  dotfiles の `scripts/issue_next_number.sh` が両方を数えて次の番号を出す（他の repo でもその repo の中から呼べる。repo が `bin/next-issue-number` を持つならそちら。入れ子の issues/ と通しで採番する repo では、直下だけを数えると番号が重なる）。
  **採番したら即 commit & push する**（ローカルに置いている間は衝突が見えない）。commit 前に反証レビューを待つ issue は、
  骨組み（タイトル・起票日・概要 1 行）だけを先に push して番号を取り、本文はレビューの後に入れる（骨組みはレビューの対象外。
  本文を書き切るまで commit しないと、レビュー待ちの間に他のセッションが同じ番号を取る。obaket retro 1161 で 5 本の採り直し）
  🚨 **骨組みの push もブランチ単位** (claim の規約の同じ注意を採番にも適用する): push の前に `git log --oneline origin/HEAD..HEAD` の出力を読み、骨組み以外の commit が
  あるなら一緒に出してよい (検証済み) かを確かめる。出せないものがあれば、骨組みだけを origin から切った一時の worktree で commit して push する (dotfiles retro 1027: 未検証の WIP 2 本が件名のまま master に出た)
  **push ができない (権限・hook に止められた) ときは、番号を取れていないとユーザーへ伝える。origin に載るまで、その番号を issue の外 (コードのコメント・文書・commit message) へ写さない**。
  issue 自身のタイトルと、同じ変更で起こす issue どうしの参照には書いてよい。issue の外からは epic の名前か slug で指し、番号は origin に載った後に入れる (下の「番号で参照し」の例外)
  (写した後で番号が動くと、その全部を置き換えることになる。obaket retro 1524: 手元だけで確保した番号を origin が先に使い、35 か所と commit message を振り直した)
- 状態ディレクトリへ移してもファイル名は変えない。**`issues/` の外（コード・docs・rules）からは番号で参照し**、
  `issues/done/012-….md` のような裸のパスを書かない（移動で切れる）
- **slug**: kebab-case の短い説明。日付を残すなら末尾に `-YYYY-MM-DD`
- 番号の無い `*.md` は issue ではない（タスクリスト・設計メモ・README）

### type 語彙（どの repo でも使ってよい）

| type | 用途 |
|---|---|
| `feat` | 新機能・機能拡張 |
| `bug` | 不具合修正（commit の `fix` 相当だが issue では `bug`） |
| `refactor` | 挙動を変えない構造改善・複雑性削減 |
| `perf` | 速度・メモリ・リソースの改善（実測を本文に置く） |
| `ux` | 操作性・使い勝手の改善 |
| `test` | テスト追加・テスト基盤・カバレッジの gap 解消 |
| `docs` | ドキュメント・コメント・ルールの整備 |
| `chore` | 雑務（依存更新・CI・ツール整備・表示の手直し） |
| `cleanup` | dead code・未使用・軽微な整理 |
| `design` | 設計判断・境界設計（実装より「どう作るか」の検討が主） |
| `architecture` | レイヤー・依存方向・モジュール境界に関わる大きめの構造 |
| `research` | 調査・設計検討（成果物がコードでないもの） |
| `risk` | 未確認リスク・観測ポイントの記録 |
| `task` | 移行・引き継ぎ等の作業トラッカー |
| `human` | **人間しかできない作業**（動作確認・目視レビュー・外部サービス操作・判断待ち）。`期限:` 必須 |
| `retro` | **セッションの振り返り**。`issue-rules.d/retro-issue.md` |

迷ったら「この issue の主たる成果物は何か」で選ぶ。

## 状態 = ファイルの位置

状態の唯一の出典はファイルの位置。既読ヘッダー・状態チェックボックスは使わない（書き換え忘れで嘘が残る）。

- `issues/*.md` — open
- `issues/next/` — **着手の claim**。issue ファイル本体は動かさず `ln -s ../NNN-x.md issues/next/NNN-x.md` の
  symlink を置き、本文のタイトル直下に `> 🚨 **担当中: <誰>**（YYYY-MM-DD〜）` を書いて、**その 2 つだけを pathspec commit して即 push する**（push されるまで他マシンから見えない。バナーは next/ を見ない入口から来た相手に claim を見せる）。
  着手前に `git fetch` して既に next に居ないか見る。このディレクトリが在ることが opt-in で、無い repo では適用しない
- `issues/pending/` — 凍結。**再開の主導権は自分**。着手条件・trigger を本文冒頭に書く
- `issues/waiting/` — 着手済みで、**こちらから起こせない事象**（再現・観測・外部イベント）待ち。
  待っているものと、それが来たら何が分かるかを冒頭に書く
- `issues/done/` — 完了。移動前に `next/` の目印を消す。本文の相対リンクと他 issue からの参照を張り直す
  （repo に完了コマンドがあればそれを使う）
- `issues/epic/<name>/` — 親テーマでまとめる group issue。**固定 2 段**（これより深く掘らない。`epic/` 直下の md は迷子）。
  group 内の claim / 完了 / 保留は `epic/<name>/next/` `done/` `pending/` へ（global の `done/` へ出さない）。
  epic を新設するときは group 名と同じ番号の親 issue を同時に起票する。**親 issue は数行（目的・状態・本文を持つ子 issue へのリンク）に留め、
  背景・事実・計画などの本文は子 issue に書く**（glogx の viewer では親行の `Enter` が子リストの開閉になる。ユーザー要望 2026-10-09）

## 本文

冒頭のメタ行に `起票日: YYYY-MM-DD`（任意で `期限: YYYY-MM-DD`）。以降の骨子:

```markdown
# NNN (<type>): タイトル

起票日: YYYY-MM-DD

## 概要 / ## 詳細（再現手順・期待動作） / ## 対応方針 / ## 関連ファイル / ## 進捗
```

- **commit のたびに本文へ進捗を追記する**: 受け入れ条件のチェックボックス、各項目の状態と対応 commit
  （hash でなく subject）、結果の実測値、残タスク（未着手 / スコープ外 / 未検証を分ける）。chat の報告は流れる
- done へ移す commit では、その番号を参照している open issue にも「NNN で解消 / 継続」を 1 行足す。
  done の issue に残した「残る制約」・残課題を後の issue が解消したら、その done の issue にも「→ NNN で解消」を 1 行足す (obaket retro 1760: 4 本の連鎖で、前の issue が古いまま残った)
- 取りこぼしは Stop hook（`issue-progress-check.sh`）が差し戻す。ただし hook が見るのは構造までで、本文の正しさは書く側の責任
- **public な repo (dotfiles など。`gh repo view --json visibility` で確かめる) の issue に、private repo で起きたことを書くときは、private repo に固有の名前 (repo 名・型・ファイル・target・commit・issue の番号) を、それが何をするものかの一般の言葉に置き換える**
  (「ある macOS アプリ (private repo)」「画像を表示の向きで作る module」)。起きたこと・原因の形・数値・公開の API と道具の名前は具体のまま書き、情報を落とさない。
  具体への道は private repo の側の issue から public の issue を指して残す (ユーザー指示 2026-12-10)
- **「既存の提案・決定が無い」と書く前に、issues/ 全体 (別の epic・pending・done) と、計画を書いた文書 (todo・docs・README) を概念の語で探す**。epic の中だけを探すと、同じ道具の前の epic にある保留を見落とす (dotfiles retro 1012。swift-smbee retro 248: 決定が todo2.md にだけあった)
  - **観測した挙動を不具合・改善 (`bug` / `ux`) として起票する前にも、その挙動を決めた issue・ユーザー決定を同じように探す**。見つかったら、決定を名指しして変える理由を書いた見直しの提案にする (obaket retro 1397: 失敗の間も前回の一覧を出す挙動を直すものとして書き、502 のユーザー決定と食い違った)
- **段階 (phase) に分けた子 issue を書くときは、前例の同じ段階の issue の本文と commit の変更ファイルを読み、各段階が単独で build とテストを通るかを段階ごとに書く**
  (型を足した時点で compile が止める箇所・同時に変えないと赤くなる不変条件)。前例を語の grep の断片で読まない (obaket retro 1478: 前例の本文に「後ろに回さない」と
  書いてあった箇所を後ろの段階に置き、反証レビューで P1 になった)
  - **進み具合だけを述べる注記 (「次の段階で足す」「まだ選べない」) は issue に書き、コードのコメントに書かない**。途中の段階にだけ要る制約 (破ると何が起きるか・いつ外せるか) は
    今までどおりコードに書く。どちらも、次の段階の受け入れ条件に「前の段階の注記を grep して、消すか直す」を入れる
    (obaket retro 1524: 段階 1 の「今は選べない」が、段階 2 の後も 3 か所に残った。lint もテストも通る)
  - **前の段階を push する前に、残りの範囲 (残っている窓・次の段階に回すもの) を列挙した文書を反証レビューに通す**。残りを列挙させる問いは、済んだと主張する範囲の穴も見つける。
    済んだ範囲だけを攻めさせる問いでは出ないことがある (obaket retro 1637: 敵対的レビューを 3 周しても出なかった段階 1 の穴が、切り出した後続の issue のレビューで出て、push の後に直した)
- **issue の記述を鵜呑みにしない**。着手前に実コードと git 履歴で検証する。特に「〜は存在しない」「呼び出しは 0 件」
  のような不在の主張は数え直し、結果を本文へ書き戻す
- **issue の作業を統合・push する承認を求める前に、本文から、push・統合・リリースの前に満たすと決めた条件（「〜するまで出さない」「〜が必須」）を探す**。
  満たしていないものは、承認を求める文に「issue の〈条件〉をまだ満たしていない」と名指しで書く（「〜は未確認」とだけ書くと、決めた条件に反することが伝わらない）
- 新規作成・大幅改訂は commit 前に反証レビューへ通す（`issue-rules.d/issue-creation-codex-review.md`。同じ hook が別に注入する）
- `./tmp` に出した検証レポートの結論・全数勘定・却下理由は issue へ移すまでが 1 セット

## `human`・`期限:`・`retro`

この 3 つの規約は別のファイルが正本で、同じ hook が 1 本ずつ注入する（1 本の注入が約 10k 字を超えると末尾が落ちるので、1 つの文書に戻さない）。
注入が見当たらなければ、その issue を書く・閉じる前に Read する。

- `human` と `期限:`: `~/dotfiles/_claude/issue-rules.d/human-issue.md`
- `retro`: `~/dotfiles/_claude/issue-rules.d/retro-issue.md`
