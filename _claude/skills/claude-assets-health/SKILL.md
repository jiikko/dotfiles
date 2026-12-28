---
name: claude-assets-health
description: 指示の文 (rule・skill・CLAUDE.md) の精度を点検して直す。古い記述 (消えた道具・パス・issue・決定に依存した文)・規範どうしの矛盾・最新モデル向けの書き方 (公式の prompting の推奨) への追従・skill の発火の精度 (description の重なり・キーワード表・eval の有無) を見て、裏の取れたものを直し、判断の要るものはユーザーに聞く。常時読み込みの量は claude-md-compact、settings・hook・agent と公式ドキュメントの照合は claude-assets-review に渡す。「rule や skill の矛盾を探して」「古い記述が無いか見て」「最新モデルに合った書き方か点検して」「指示の精度を上げて」「claude-assets-health」で発火。
---

# Claude Assets Health

rule・skill・CLAUDE.md は書き足しが重なると、互いに食い違ったり、消えた道具や決定を指したまま残ったりする。モデルが上がると、
前のモデル向けの書き方 (強い強調・理由の無い禁止) が従いすぎ・過剰な一般化を招くこともある。この skill はそれらを観点ごとに探し、**裏の取れたものだけを直す**。

## 担当の境界

| 観点 | 担当 |
|---|---|
| 古い記述・矛盾・最新モデルへの追従・発火の精度 | この skill |
| 常時読み込みの量 (字数の上限) | `claude-md-compact` (Step 6 で渡す) |
| settings・hook・agent の欄と公式ドキュメント・バージョンとの照合 | `claude-assets-review` (Step 6 で渡す) |
| ディレクトリの CLAUDE.md・README と実体 (コード) のずれ | `claude-md-refresh` |

対象は指示の文として読まれるもの: `CLAUDE.md`・`_claude/CLAUDE.md`・`_claude/rules/`・`_claude/rules-checklists/` (rule が Read を義務づける規範)・`.claude/rules/`・`_claude/skills/*/SKILL.md`。
`_claude/` の無い repo (dotfiles 以外) では、`CLAUDE.md`・`CLAUDE.local.md`・`.claude/CLAUDE.md`・`.claude/rules/`・`.claude/skills/*/SKILL.md`。
hook が注入する文 (`_claude/issue-rules*`) と agent の定義は対象外 (2026-12-02 ユーザー決定)。

## 引数

```
/claude-assets-health                 # 全観点
/claude-assets-health 矛盾 古い記述    # 観点を絞る (古い記述 / 矛盾 / モデル / 発火)
```

作業の dir は `skill-tmpdir claude-assets-health` が返す dir (以下 `$W`)。対象の repo は、指定が無ければ cwd の repo。
直すときは repo の作業の規約 (dotfiles なら worktree を切り、commit して `bin/land` で届ける) に従う。

### dotfiles 以外の repo では

個人用の層 (`~/.claude/CLAUDE.md` と `~/.claude/rules/`) は、どの repo のセッションにも一緒に載る。そのため「矛盾」と「発火」では、個人用の層も突き合わせの相手として読む。

- **候補に挙げるのは、片方が必ず今の repo の文である組だけ**。個人用の文どうしの矛盾は、dotfiles で回したときに見る
- repo の文が「この repo では〜」のように個人用の決まりを名指して上書きしているなら、矛盾ではない
- 層をまたぐ矛盾は、Step 3 で「聞く」に分ける。選択肢は「repo の文を直す」「個人用の文を直す」「repo の文に、上書きだと書き足す」。
  片方が消えた道具を指しているなど、事実で決着するものだけ「直す」に分ける
- dotfiles の worktree に直した後の個人用の文があるなら、本体ではなくそこから読む (`scan.py` には `--personal <worktree の絶対パス>` で渡す)
- 個人用の文を直すときは、実体のある dotfiles で、dotfiles の作業の規約に従って行う

## Step 1: 機械で候補を出す

```sh
python3 -I -B ~/.claude/skills/claude-assets-health/scan.py --root <repo の絶対パス> >"$W/scan.txt" 2>"$W/scan.err"; echo rc=$?
<repo>/scripts/check_instruction_budget.sh >"$W/budget.txt" 2>&1; echo rc=$?   # dotfiles にだけ在る
```

2 本目は dotfiles 以外では打たない (`budget.txt` を使う Step 6 の項も飛ばす。Step 4 の字数の検査は、個人用の文を直したときに dotfiles の worktree で回す)。
`scan.py` は 4 つの節を出す (中身と検出しないものは冒頭の docstring)。rc=2 は対象の取り違え・抽出か解決の較正の失敗・参照を 1 件も解決できなかった群か種類 (パス / rule のファイル名 / issue の番号) なので、stderr を読んで止まる。
出力は**候補**で、skill が書き出すファイル名・例のパス・名前の一覧に無い別の repo の参照も混ざる (直前に別の repo の名前がある参照と、その名前で始まるパスは出さない。`~/dotfiles/`・`~/.claude/`・`_claude/` で始まるパスは出す。名前の一覧は `scan.py` の `EXTERNAL_REPO_NAMES`)。

## Step 2: 観点ごとに読ませる

観点ごとに sonnet の読み取りのみのサブエージェントを **1 体ずつ直列に**起こす (並べない。他の作業と 5h 枠を食い合う)。
指示には次を必ず入れる:

- 「読み取りのみ。ファイルを編集せず、シェルのリダイレクトでもどこにも書かない。`git fetch`・テスト・ビルドは打たない。`cat`・`grep`・`git log`・`git show` は使ってよい」
- 対象のファイル一覧と、担当の観点の節 (下) をそのまま渡す
- **ファイルごとに「候補 N 件 / 候補なし / 未読」を返させる** (読んでいない範囲を「なし」と見分けるため)
- 候補 1 件ごとに「場所 (ファイル + 見出しか近くの語。行番号は添えるだけ)・食い違う 2 つの文の引用・根拠 (grep の結果・commit の subject・issue)」

### 古い記述

- `scan.txt` の 1 節の候補を 1 件ずつ、文脈で判定する: この repo の参照なのに実体が無い (古い) / 別の repo・例・出力のファイル名 (古くない)
- 意味の古さ: 消えた道具・置き換えられた手順・done になった issue の前提・「今は X」「N 本」「〜は未確認」のような時点の主張が今も成り立つか。
  時点の主張は実物 (コマンドの出力・`git log`・ファイルの有無) で測り直させる
- rule の「なぜ」が指す rationale の実例が、規範と食い違っていないか

### 矛盾

- 同じ場面に逆の指示 (する / しない、先に A / 先に B、数値・上限の違い) を出している組を探す。rule どうし、rule と skill、skill どうし、CLAUDE.md と rule。dotfiles 以外の repo では、repo の文と個人用の層の文も
- **発動点が違えば矛盾ではない**。両方の発動点を引用させ、同じ場面で両方が発動することを示させる
- 例外の条項 (「〜のときは除く」) で既に解けているものは挙げさせない

### モデル (最新モデルへの追従)

- この観点のサブエージェントを起こす前に、main が公式の prompting の推奨を用意する: `claude-code-guide` agent か web-fetch agent に、
  Anthropic の prompt engineering のドキュメントから今のモデル向けの best practices を読ませ、main が検閲して `$W/model-guidance.md` に書く。
  観点のサブエージェントには、このファイルを読ませる
- 推奨と照らして、強調 (🚨・太字・「必ず」) が密な rule (`scan.txt` の 2 節)・理由の無い禁止・「しない」だけで代わりの行動が無い文・
  例が特定のケースに寄りすぎて一般化を誤らせる文を挙げさせる
- 候補には、推奨の該当箇所の引用を添えさせる (推奨に無い好みは出させない)

### 発火

- `scan.txt` の 3 節 (発火語の重なり。`disable-model-invocation: true` の skill は description からは起動しないので数えない。キーワード表 (`~/.claude/CLAUDE.md`「スキルファイル参照」) から SKILL.md を Read させる経路は残るので、その skill どうしの重なりはキーワード表の照合で見る) と 4 節 (eval の無い skill。dotfiles 以外では数えない)
- skill の description が、似た skill との使い分け (「〜は X が担当」) を書いているか。`_claude/CLAUDE.md` のキーワード表 (dotfiles 以外では、在れば repo の CLAUDE.md の skill の案内) の語と description の語が食い違っていないか
- 同じ依頼で 2 つの skill が発火しそうな組を、依頼の例文で示させる

## Step 3: 裏を取り、決定と照らす

返ってきた候補は main が全部確かめる (`~/.claude/rules/subagent-model-tiering.md` の検閲の観点)。
特に「〜は存在しない」「呼び出しは 0 件」は main が数え直す。

候補ごとに、同じ話を既に決めていないかを探す: issue (`grep -rln '<語>' issues/`。done・pending も)、
対象のファイルの「採らない」「見送った」「再提起するなら」、rule・CLAUDE.md の「ユーザー指示」「ユーザー決定」。
決定と食い違う候補は直さず、決定を名指しして報告に回す。

候補を 3 つに分け、`$W/ledger.md` に 1 行ずつ書く (観点 / 場所 / 中身 / 根拠 / 区分):

- **直す**: 事実で決着する (参照先が消えた・数値が古い・片方の規範が後の決定で置き換わった)
- **聞く**: どちらの規範を残すか・強調を減らすか・文の意図が変わる書き換え。**強調の削減のように多くのファイルにまたがる変更は、必ずこちら**
- **却下**: 別の repo の参照・発動点の違い・決定で説明できる。理由を 1 行残す

## Step 4: 直す

- 「直す」に分けたものを直す。「聞く」は、選択肢ごとに「何が起きるか」と「今の文から失われるもの」を添えてユーザーに聞き、答えに従う
- 規範の文を消す・短くするときは、`claude-md-compact` の関門 (`python3 -I ~/.claude/skills/claude-md-compact/fidelity.py --base <直す前の rev> -- <直したファイル>`。commit 済みの内容としか比べられないので、git 管理外のファイルは直す前の中身を一時の repo に commit して比べる) を回し、消えた部品を 1 件ずつ説明できるか確かめる
- 常時読み込みの rule と `_claude/CLAUDE.md` を変えたら `scripts/check_instruction_budget.sh` (dotfiles) を回す。上限を超えるなら、足した文を縮めるか Step 6 で compact に渡す
- 新しい規範を足さない (この skill は今ある文の精度を上げる。新しい規範は `rule-harvest` か issue で足す)

## Step 5: 反証レビュー

直した差分を、読み取りのみのサブエージェント (opus) 1 体に渡す。「この差分で、元の文が守っていた規範の一部 (対象・条件・例外) が落ちたものを挙げよ。
直した矛盾の片方が、別の場面で必要だったものを挙げよ。壊せなければ壊せなかったと書け」と頼み、差分の範囲 (`<直す前の rev>..HEAD`) を渡す。
commit しない repo ではこの範囲が空になり、何も見ていないレビューが「壊せなかった」と返る。直す前の中身を commit した一時の repo に直した後を写し、その diff を渡す。
渡す前に、差分が空でないことを確かめる。
指摘は実物で裏を取ってから採る。

## Step 6: 他の skill へ渡す

- `budget.txt` の global 層の残りが 2,000 字を切っていたら、`claude-md-compact` を起動する (この skill の差分を commit した後に)
- `claude --version` が `~/.claude/skills/claude-assets-review/inventory.sh` の冒頭に書いたバージョンと違うなら、`claude-assets-review` を起動するかをユーザーに聞く
  (settings・hook・agent の照合で、こちらの対象の外)

## Step 7: 報告と記録

- 会話の報告: 観点ごとの件数 (直した / 聞いた / 却下)、見つからなかった観点は「なし」、サブエージェントが「未読」と返したファイル
- 直したものは commit message に観点と件数を書く。issues/ のある repo では、件数の勘定と却下の理由を issue に残す
  (`move-report-conclusions-to-issues.md`。却下の理由は、次の run が同じ候補を再び出したときに読む)
- `scan.py` の候補のうち、別の repo の参照など毎回出る却下は、`scan.py` の除外 (`EXTERNAL_REPO_NAMES`) に足すかを報告に書く (足すのは別の commit)
