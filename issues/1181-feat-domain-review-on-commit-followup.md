# 1181 (feat): commit の後の振り返りに「ドメインとして抽出できているか・写していないか」の段を足す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-12〜）

起票日: 2026-12-11

## 概要

Stop hook commit-followup-check は、このセッションの commit の後に、skill refresh-on-session (用語・コメント・追従の見直し) と、
実装の commit なら skill rule-harvest を促している。ここに、**修正した判定・規則が知識の持ち主 (型・module) に置かれたか、
既にある実装を写していないか**を差分について振り返る段を足す (ユーザー要望 2026-12-11)。

## 詳細

### 今ある網と、残っている穴

| 網 | 見るもの | 見ないもの |
|---|---|---|
| `inject-dupscan-candidates-on-new-func.sh` / `-on-commit.sh` (知らせるだけ) | `.go` / `.swift` で足した関数・型に名前の近い既存の定義。fix / ux の commit では足した行の外の識別子を既に使う箇所 (`lib/copied_knowledge.py`。テストのファイルと自前の関数の名前は除く) | 名前の違う、同じ規則の実装・shell・python |
| `make test-dupscan-gate` / CI の dupscan gate | 関数の本体の形の一致 (Go・Swift。dotfiles の CI は `src/` の Go だけ) | 同じ規則を別の書き方で持つ実装・shell・python |
| refresh-on-session の 3-3「対になる箇所」 | 差分で変えた契約に、写しの片方が付いてきているか | 差分で**新しく**書いた判定が既にある実装の写しか / 持ち主の外に置かれたか (「設計の良し悪しは扱わない」と範囲を絞っている) |
| audit の duplication / encapsulation / entry-parity | コードベース全体 | 毎回の差分 (`disable-model-invocation: true`。全体を監査して issue を起こす作り) |

### 1177 の手当てとの関係

issue 1177 (done) は同じ問い (利用者に「ドメインとして抽出できているか」と聞かれた件、2026-12-10) から、
rule `check-other-platform-reference.md` に「揃えるときは写さず、共有の関数・型にして両方から呼ぶ」を足し、上の表の hook (`lib/copied_knowledge.py`) と
`why-not-names-code-on-edit.sh` を入れた。`~/.claude/CLAUDE.md` の「コード変更時の自律改善」の「重複コード」(変更の前にヘルパーへ抽出する) も規範としてある。
どれも書く前・書く瞬間の網で、知らせる hook は Go / Swift の名前と識別子しか見ない。この issue は、書き終えた差分を中身で読み直す**事後の網**を足す
(1177 の詳細の「既存の規範は文のまま守られなかった」への 3 段目)。dotfiles 自身は shell と python が多く、上の hook と gate がどちらも効かない。

### 流用する観点 (audit skill の「直接実行」の節。写さず名指しで読ませる)

- **duplication**: 字面でなく判定の中身で探す。dupscan の gate が通ったことを重複が無い根拠にしない。寄せ先が全部の呼び出し元から見える層か
- **encapsulation の E1〜E4**: 呼び出し側が持ち主の値を取り出して判定している / 対の更新を呼び出し側が守っている / 生の値が境界を越えて検証が散る / 内部表現の露出。偽陽性の一覧 (DTO・純関数のパイプライン・薄い委譲を 1 段増やすだけの提案) もそのまま使う
- **entry-parity の N2**: 同じ操作の入口の片方にだけ判定を足した / 入口ごとに写した
- 寄せる前の境界の確かめ方は skill dupscan の 4 節 (ドメインの語で名前が付かない置き場所に寄せない)

## 対応方針

1. 新しい skill `domain-review-on-session` を作る。**hook から来たときは報告だけにし、コードを書き換えず commit もしない**。寄せるのは、報告を受けたユーザーが頼んだときに普段の作業として行う
   (Stop の続きの turn で書き換えると、見直しの段の未 commit の修正と混ざる・作業した worktree が統合済みで無い・テストを回せない repo がある・無人の session がコードの commit を作る。下の敵対的レビューの P1〜P4・P6)。
   - 対象は hook が block の文に並べた実装の commit だけ (2 回目の Stop で前に見た差分を読み直さないため)。一覧が「ほか N 件」で打ち切られたら、その行に hook が並べた参照 (repo と短い sha) も対象にする (hook は打ち切った commit にも印を書くので二度と並べない)。repo を特定できない sha は飛ばしてそう書く
   - 差分で足した・変えた判定と規則を一覧にし、上の観点を当てて「寄せる案 / 寄せない理由 / 候補なし」を返す。判定の無い差分 (配線・テストの assert だけ・設定の値) は 1 行で終える。
     WIP の commit は外さない (後の commit が並べるのは差分の残りだけで、WIP が持つ判定を見る機会が無くなる)
   - **寄せる候補にするのは、差分が書いた側だけ**。差分の前からあった写しどうしは候補にせず報告する
     (`verify-design-intent-before-refactor.md` の「「自律改善」(CLAUDE.md) との境界」節: 別ファイルの似たコードを「ついで」に寄せるのは止まる側)
   - 寄せるとき: 挙動を変えない寄せは単独の commit、挙動が変わる寄せ (入口の片方にだけあった断りを全部の入口へ) はテストを足して壊して確かめる。テストを回せない repo ではビルドまで
   - refresh-on-session の 3-3 (差分で変えた契約に対になる箇所が付いてきているか) が直した箇所は数えない。こちらは差分で**新しく書いた**判定の置き場所と写しを見る
2. `_claude/hooks/lib/commit_followup_check.py` の block の文に段を足し、順を「見直し → この振り返り → rule-harvest」にする
   (写しが生まれた経路を rule の候補の材料にするため)。実装の commit のときだけ促す (md だけの commit では促さない)。
   環境変数 `CLAUDE_DOMAIN_REVIEW=off` でこの段だけ外す。別の Stop hook には分けない (docstring の理由と同じ)。
   手順の番号は有効な段だけで振り直す (段が 1 つなら番号を付けない)
3. 入口: skill-eval の発火のケース、`tests/claude/test_commit_followup_check.sh` に段の有無・順・番号 (環境変数ごと) と、block の文が名指す skill の実在を足す。
   `_claude/CLAUDE.md` のキーワード表には今は載せず、`tests/claude/test_skill_trigger_table.sh` の `EXEMPT_SKILLS` に理由つきで入れる:
   global 層が上限まで残り 1 字 (issue 1179) で、行を足すと予算の検査が落ちる。この skill は hook が名指しで促し、発火語は description の先頭に置く。
   1179 で空きができたら表へ移す (1179 に 1 行書いた)。EXEMPT の名前が実在し表に載っていないことも同じテストで検査する

採らない案:
- audit の節を別ファイルへ切り出す: 名指しで読ませれば写しは生まれない (all-audit-on-diy が `~/.claude/skills/audit/SKILL.md` を正本として読む同じ形)。
  切り出すと audit の他のタイプとの帰属の規則 (「一番狭い型に 1 回だけ帰属させる」) が別ファイルに分かれる
- hook から来たときもその場で寄せて単独の commit にする (最初の案): 敵対的レビューの P1〜P4・P6 で破綻した (上の 1)
- refresh-on-session に 4 つ目の観点として足す: あちらは「設計の良し悪しは扱わない」と範囲を絞っており、範囲を変えると用語集・台帳の手順と混ざる

失うもの: 実装の commit のたびに Stop で読む量が 1 段分増える。直近 300 の no-merge commit では、hook が実装の commit に数えるものが 141 件 (47%)、
そのうちテストだけが 24 件・件名が WIP が 10 件で、件名の種別は fix 60 / test 29 / docs 16 / feat 12 (e707ab679 から遡った 300。`is_doc_path` と同じ判定で、反証レビューの値と 2026-12-11 の数え直しが一致)。
判定の無い差分は 1 行で終わるが、並んだ commit の差分を読む 1 周の時間はかかる。寄せる候補が出たら、ユーザーへの問いが 1 つ増える。

## 関連ファイル

- `_claude/hooks/lib/commit_followup_check.py` / `_claude/hooks/commit-followup-check.sh`
- `tests/claude/test_commit_followup_check.sh`
- `_claude/skills/audit/SKILL.md` (duplication / encapsulation / entry-parity)
- `_claude/skills/refresh-on-session/SKILL.md` / `_claude/skills/rule-harvest/SKILL.md` / `_claude/skills/dupscan/SKILL.md`
- issue 1128 (hook の前の名前の入口の撤去。pending) / 1177 (同じ問いから入れた rule と hook) / 1179 (global 層の予算)
- `tests/claude/test_skill_trigger_table.sh`

## 進捗

- [x] skill `domain-review-on-session` (hook から来たときは報告だけ)
- [x] hook の段と環境変数 `CLAUDE_DOMAIN_REVIEW`
- [x] テスト (段の順・番号・環境変数ごと (off・0・false)・次の段へ進む文・打ち切りの sha・名指す skill の実在・EXEMPT の実在と表との重なり)・skill-eval の発火のケース・refresh-on-session の関連の 1 行
- 変異で red を確かめたもの: 振り返りの段を消す / 段が 1 つでも番号を付ける / `CLAUDE_DOMAIN_REVIEW` を無視する / md だけの commit にも振り返りを促す /
  hook の文の skill 名の綴りを崩す / 「書き換えない」の文を消す / EXEMPT に実在しない名前・表にある名前を入れる /
  打ち切りの sha を出さない / `0`・`false` を無効化の値から外す / 「次の段へ進む」の文を消す / 打ち切りの sha を表示の行から 9 桁で取り直す (どれも想定の assert が落ちた)

### 反証レビュー (opus, 2026-12-11) — 8 件
- 採った 8 件: P1 キーワード表と常時読み込みの予算 (EXEMPT にした) / P2 1177 との関係 / P2 寄せた変更の扱いが未定 (後の敵対的レビューで報告だけに変えた) /
  P2 コストの見積もり (数え直して一致) / P3 表の言語の制限 / P3 前例の誤り (forge でなく all-audit-on-diy) / P3 番号の組み合わせ / P3 refresh-on-session との境界

### 敵対的レビュー (opus, 2026-12-11) — 10 件
- 採った 8 件: P1 refresh の未 commit の修正と単独 commit の衝突 / P2 「挙動を変えない」と入口を寄せる直し方の矛盾 / P2 Stop の時点で worktree が統合済み・`dupscan gate` の基点 /
  P2 iOS でテストを回せない / P2 一覧の 10 件の打ち切りで commit が見られない / P2 無人の session がコードを commit する /
  P3 EXEMPT が失うもの (実在・表との重なり・hook が名指す skill の実在を検査に足し、発火語を description の先頭へ) / P3 refresh-on-session の関連に境界が無い
  - P1・P2 の 4 件は「hook から来たときは報告だけ」で構造ごと消した
- 解消した 1 件 (報告だけにしたので前提が無くなった): P3 寄せた commit をどの段も見直さない
- 受け入れた 1 件: P3 寄せた commit が普通の turn に回ると 3 段がもう 1 周する (寄せた commit を見直す網になる。2 周目で「解消」は誤りと指摘され書き直した)
- 残したもの: skill-eval に「refresh 寄りの言い方で誤って発火しない」件は足していない (発火の 1 件だけ)

### 敵対的レビュー 2 周目 (opus, 2026-12-11) — 8 件
- 採った 7 件: P2 「ここで終える」で rule-harvest の段が二度と回らない (次の段へ進むと skill と hook の文に書き、テストを足した) /
  P2 寄せない理由をコードに残す手順が落ちた (「寄せるとき」に戻し、寄せない候補だけのときも問う) /
  P2 `dupscan gate -base <最初>^ -head <最後>` が統合を挟むと他人の commit を含む (commit ごとに回す。未 commit のときだけ `-head` を省く) /
  P3 「3 段がもう 1 周する」は解消していない (上の受け入れに書き直した) / P3 打ち切った commit を会話から見分けられない (hook が打ち切った分の参照 (repo と短い sha) を全部出す) /
  P3 書き換えない理由が他の段の挙動まで否定する (寄せに固有の理由に絞った) / P3 hook と skill で問う条件が食い違う (「候補があれば」に揃えた)
- 記録だけ 1 件: P3 新しい検査の緑のまま通す形。8b は壊す手順が見つからず、EXEMPT の表との重なりは 2 列目の 2 つ目以降のコードスパンを見ない (表の抽出 `referenced` の既存の範囲。OK の文言だけ直した)

### codex レビュー (gpt-6-luna max, 2026-12-11) — 1 周目 指摘 3・要確認 3 / 2 周目 確定 4・却下 1・要確認 1・新規 4
- 採った 8 件: 入力の読み方・正規化を 3-3 の入口の比較に入れる / E4 を Step 2 の一覧に入れる (内部表現の公開) / 削除行の判定も一覧にする (新規) /
  merge の commit は 1 つ目の親との差で読む (新規) / 11 件以上で打ち切った commit を拾えない (新規。上の hook の修正と同じ) /
  親の無い commit では gate を飛ばして書く / `0`・`false` の無効化の値のテスト (新規) / rule-harvest が回るか (opus の P2 と同じ。確定)
- 却下 1 件: E3 の条件が audit とずれる — skill が audit の各型の必須条件・偽陽性を読んで使うよう指示しており、audit の E3 の条件がそのまま当たる (2 周目の判定)
- 記録だけ 1 件: skill 本文の手順の退行をテストが捕まえない — skill-eval の発火のケースは起動だけを見る。報告の中身を採点するケースは足していない (未対応)

### codex レビュー 3 周目 (2026-12-11, cb0b8c110 を含む HEAD) — 前の周の 10 件: 却下 8 (直した後のコードで解消)・確定 1・要確認 1 / 新規 指摘 3・要確認 2
- 採った 4 件: P2 打ち切りの sha を表示の行から 9 桁の正規表現で取り直すので、repo を特定できない 7 桁の sha で例外になり hook が何も出さずに抜ける
  (2 周目の直しで入れた穴。(参照, 行) の組で持たせ、打ち切りの行は `repo:短い sha` で出す。7 桁の sha のテストと、前の形を戻す変異で red を確かめた) /
  P2 入口を足しただけの差分・前後の約束 (確認・範囲・通知・後始末) の変更が「判定の無い差分」で終わる (Step 2 に「入口」の行、3-3 に約束を足した) /
  P2 設定の値の扱いが Step 2 の「規則の値」と食い違う (規則を持たない設定の値だけを除いた) /
  要確認 shallow clone で `<sha>^` が無い (gate を飛ばし「判定不能」と書く。写しなしに数えない)
- 要確認のまま 1 件: 打ち切りの行の参照から repo を特定できるか (複数 repo で 11 件を超える形) — 参照を `repo:短い sha` にしたので repo の名前は出る。複数 repo を実際に流しての確認はしていない
- 未確認のまま 1 件: 候補を聞いた後に同じ turn で rule-harvest まで進むか — skill と hook の文に書き、文はテストで固定したが、実際の Stop の続きでモデルが進むかは本番の hook で観測するまで確かめられない
- 未対応 1 件 (1・2・3 周目で確定): skill の報告の中身を採点する skill-eval のケースが無い (発火の 1 件だけ)


### 再開 (2026-12-12)
- 報告の中身を採点する eval のケースを足した: `_claude/skill-evals/domain-review-on-session/reports-copy-from-hook/` (Store の上限の判定を View に写した差分を渡し、写しを報告して寄せる案を出すかを llm で採点する)。skill-eval の結果は下に書く
- キーワード表: 1179 で global 層に空きができたので、`_claude/CLAUDE.md` の表に載せ、`EXEMPT_SKILLS` から外した (1179 の commit。上の 3 の「1179 で空きができたら表へ移す」はそこで済む)
- skill-eval (2026-12-12、`bin/skill-eval domain-review-on-session`): PASS score=1 delta=1 cases=2/2 (発火のケースと報告の中身のケース。skill なしの比較では 0)。cost $0.42
