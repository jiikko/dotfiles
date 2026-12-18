---
name: codex-review
version: 4.1.0
description: codex (gpt-6-luna) にコード変更をレビューさせ、指摘を報告する。変更の呼び出し元・テスト・仕様まで辿らせて観点を順に当てさせる深掘りの検出を 1 周回し、その結果を観点の違う 5 周 (指摘の精度・見落とし・回帰と仕様・状態と環境・使い捨ての worktree での実験) に反証させることで、プロダクトの不具合の指摘を件数を絞らずに、確度を上げて出させる。通常 / 厳しめ (--strict) / 敵対的 (--adversarial、実装を壊しにいく red team) の 3 モードを持つ。「codexでレビューして」「codex-review」「/codex-review」「敵対的にレビューして」で発火。Codex 単体での単独レビュー用途。複数エージェント並行レビューは cross-review、差分ではなくコードベース全体の監査は audit を使う。
---

# Codex Review

> **起動したら最初に codex の枠を見る** (`ratelimit -source codex -check`。rc=1 のときの扱いは `subagent-model-tiering.md` の「枠の残量」)。
> Stop hook commit-followup-check の段から起こしたときは、枠 (rc=1) か疎通確認が通らなければユーザーに聞かずに起こすのをやめ、その旨を報告に書く (hook の文と同じ。聞くと無人の session が止まる)。

コード変更に対する Codex のレビューを取得する。**同じ観点の run を並べず、1 本を深くし、前の周を次の周に反証させる**: luna は安いので、トークンと時間を使って読む範囲と当てる観点を広げ、深掘りの検出 1 周の後に観点の違う反証を 5 周回して、プロダクトの不具合の指摘を増やし、確度を上げる (ユーザー決定 2026-12-10・2026-12-13。同じ差分に同じ探し方の run を並べる案は採らなかった)。そのため、どのモードでも codex の組み込みのレビュー (プロンプトを渡せない selector だけの `codex exec review`) は使わず、下の深掘りのプロンプトを必ず渡す。

## 引数

`$ARGUMENTS` は自由テキスト。commit ID、差分の基点、重点的に見てほしい観点を含められる。

```
/codex-review                                    → 未コミット変更を通常モードでレビュー
/codex-review --uncommitted                      → 未コミット変更を通常モードでレビュー
/codex-review abc1234                            → 特定コミットを通常モードでレビュー
/codex-review abc1234..HEAD                      → abc1234 から HEAD までの差分を通常モードでレビュー
/codex-review origin/master..HEAD                → upstream との差分を通常モードでレビュー
/codex-review 削除ロジックの安全性を重点的に見て     → 未コミット変更を重点レビュー
/codex-review abc1234 削除ロジックの安全性を重点的に見て → 特定コミットを重点レビュー
/codex-review --strict                           → 未コミット変更を厳しめにレビュー
/codex-review --adversarial                      → 未コミット変更を敵対的にレビュー（壊しにいく）
/codex-review abc1234 --adversarial              → 特定コミットを敵対的にレビュー
```

## 手順

### 1. 引数のパース

`$ARGUMENTS` から以下を抽出する:

- **`--uncommitted`**: 明示的にフラグがあれば未コミット変更をレビュー
- **`--strict`**: 厳しめレビューモード
- **`--adversarial`**: 敵対的レビューモード（「壊れている」前提で反証しにいく。「敵対的に」「壊しにいって」「red team で」等の自然文でも同じ扱い）。`--strict` と併記されたら `--adversarial` が優先（上位互換）
- **基点付き差分**: `{base}..HEAD` または `{base}..{current_head_sha}` 形式。`{base}` は commit SHA でもブランチ名でもよい
- **任意の差分範囲**: `{base}..{target}` で `{target} != HEAD` の場合、作業ツリーで呼び出し元やテストを読むと HEAD の中身を読むことになり、差分の終点とずれる。手順 2 の読み取り用の worktree を `{target}` で切って読ませる (終点とずれないので、ユーザーへの確認は要らない)。プロンプトの `{差分の確認}` は `{base}..{target}` で書く
- **commit ID**: 7〜40文字の hex 文字列（`[0-9a-f]{7,40}`）が単独であれば、その commit を対象にする
- **カスタム指示**: 上記以外のテキスト（プロンプトの「重点観点」に入れる）
- **何も指定しないとき**: 未コミット変更を通常モードでレビューする。master 直作業の運用では、必要に応じて `origin/master..HEAD` のように基点を明示する
- **コマンド選択** (`bin/codex-run` の mode):
  - 未コミット変更: `review` (`codex exec review` にプロンプトを渡す。selector は付けない)
  - commit / 基点付き差分: `ro` (`codex exec -s read-only`。対象をプロンプトの中で名指しする)。`codex exec review` は `--base` / `--commit` / `--uncommitted` と `[PROMPT]` を併用できないので、プロンプトを渡しながら commit を対象にするにはこちらしかない

### 2. 出力先とプロンプトの準備

```bash
d="$(skill-tmpdir codex-review)"   # <本体 checkout>/tmp/codex-review/<session-id>/ を作って返す (dotfiles の bin/skill-tmpdir)
stamp="$(date +%Y%m%d-%H%M%S).$$"
work="$d/run.$stamp"               # 今回のレビューの全周の置き場。周ごとのプロンプト (prompt.r<N>.md) と出力 (r<N>/) を入れる
mkdir "$work" && echo "$work"      # 🚨 Bash は呼び出しごとに別シェル。この絶対パスを会話に控え、以降はリテラルで使う
```

- 出力は毎回ユニークなパスにする。`tmp/` 直下に置かない (直下に散ると掃除できない。dotfiles issue 774)
- **モードによらず、`<対象の tree>`・`<repo>`・`<対象の最も新しい commit>` の 3 つを控える** (以降はリテラルで使う):
  - `<対象の tree>`: レビューする変更がある checkout の toplevel (`git rev-parse --show-toplevel`)。worktree で作業したならその worktree。commit が対象で、その worktree が統合されて既に消えていれば本体の checkout
  - `<repo>`: worktree を足す・外す本体の checkout。対象の tree ではなく本体にする (6 周の間に、作業した worktree が統合されて消えることがある)。
    bare の repo・submodule (common-dir が `.git/modules/<名前>`) など `--git-common-dir` の親が checkout でないときは、`git -C <対象の tree> worktree list` の 1 行目を使う
  - `<対象の最も新しい commit>`: 対象の tree で解決した sha。`HEAD` や branch 名のまま渡さない (`<repo>` で解決すると本体の HEAD になる)。未コミット変更なら対象の tree の HEAD
  ```bash
  git -C <対象の tree> rev-parse --show-toplevel
  repo="$(git -C <対象の tree> rev-parse --path-format=absolute --git-common-dir)"; repo="${repo%/.git}"; echo "$repo"
  git -C <対象の tree> rev-parse <commit・{target}・未コミット変更なら HEAD>
  ```
- **commit / 基点付き差分が対象なら、`<対象の最も新しい commit>` で読み取り用の worktree を切り、R1〜R5 にはそこを読ませる** (`codex-run -C <work>/src`)。
  6 周は長く、その間に同じ tree を編集する (Stop hook から起こしたときは、続く段が編集する) と、編集の途中の状態を読んだ指摘が返る。
  未コミット変更が対象なら切れないので、R1〜R5 は `-C <対象の tree>` で起こし、走っている間はその tree を編集しない
  ```bash
  git -C <repo> worktree add --detach <work>/src <対象の最も新しい commit>
  ```
- 長い run の前に、`subagent-model-tiering.md` の checklist の「codex の疎通確認」の 1 本を打つ (通らなければ周を起こさない)

### 3. プロンプトの組み立て

プロンプトは「頭書き → 進め方 (共通) → モードごとの指示 → 出力 (共通)」の順に並べ、先頭に `この周の名前: r1`、最後にこの skill の `templates/round-output.md` を連結して `<work>/prompt.r1.md` に書く (反証の周のプロンプトは手順 4。台帳は手順 4 の「台帳」)。
頭書き (カスタム指示を含む)・進め方・モードごとの指示・出力は、それぞれ `<work>/part.head.md`・`part.steps.md`・`part.mode.md`・`part.out.md` にも書いておく (手順 4 の周のプロンプトは、これらのファイルの連結で組む)。`{対象}` と `{差分の確認}` は次の組で置き換える:

| 対象 | `{対象}` | `{差分の確認}` |
|---|---|---|
| 未コミット変更 | 未コミットの変更 | `git status --short` と `git diff HEAD`。`??` のファイルは中身を読む |
| commit | commit {sha} | `git show --stat --oneline {sha}` と `git show {sha}` |
| 基点付き差分 | {base}..HEAD の差分 | `git diff --stat {base}..HEAD` と `git diff {base}..HEAD` |

**頭書き (通常・厳しめ):**

```
{対象} をコードレビューして。目的はプロダクトの不具合を 1 件でも多く見つけること。時間とトークンは惜しまなくてよい。速さより見落としの少なさを優先する。
```

カスタム指示があれば、頭書きの直後に `重点観点: {custom_instruction}。この観点を最初に当てるが、ほかの観点も省かない。` を足す。

**進め方 (全モード共通):**

```
## 進め方
1. 変更を全部挙げる: {差分の確認} で、変更したファイルと関数・型を一覧にする
2. 変更した関数・型ごとに、差分の行だけでなく次を読む:
   - その関数とファイルの全体
   - 呼び出し元 (rg で全部挙げる)
   - 呼び出し先の契約 (戻り値・error・nil・副作用)
   - 同じ処理を持つ別の箇所 (同じ間違いが他にもないか)
   - 対応するテスト
   - 仕様を書いたもの (commit message・issue・README・CLAUDE.md・コメント)
3. 次の観点を 1 つずつ順に当てる。観点ごとに変更を頭から見直す (1 回の通読で全部を見ようとしない):
   a. 正しさ: 境界値・空・nil・0・巨大な入力・off-by-one・単位や型の取り違え・条件の反転
   b. 異常系: error の握り潰し・途中で失敗したときに残る状態・後片付けの漏れ・再試行や二重実行
   c. 回帰: 呼び出し元が前提にしていた挙動・戻り値・error の意味が変わっていないか。消した処理が副次的に守っていたもの
   d. 状態と順序: 並行・再入・取り消し・タイムアウト・初期化の順・キャッシュや世代の食い違い
   e. 外との境界: 外部コマンド・ファイル・ネットワーク・環境変数・設定・OS やバージョンの差
   f. 仕様からのずれ: 2 で読んだ仕様・commit message の主張と実装の食い違い
   g. テスト: その変更が壊れたとき今のテストは落ちるか (常に真の assert・実物とずれた fake・対象を通らないテスト)
   h. ドメインの抽出: 差分で書いた判定・規則が、その知識を持つ型・module に置かれているか。同じ操作の入口の片方にだけ入れていないか。
      判定の中身は ~/.claude/skills/audit/SKILL.md の duplication・encapsulation・entry-parity の節を読んで使う
   i. 巨大化: 差分が 1 つの型・ファイルに、変更理由の違う責務を足していないか。行数では判定せず、分けたときに責務が分かれるか・探すコストが下がるか・読む範囲が閉じるかで判定する
   j. 性能: ループの中の I/O・外部の呼び出し・計算量の悪化・毎回の作り直し。「何回 × いくら」の見積もりを付ける (見積もれないものは要確認)
   k. 写しのメソッド: 差分で新しく足した関数・メソッド・helper ごとに、同じことをする既存の実装が無いか。名前ではなく、本体に出る中身
      (定数・呼んでいる関数・エラーの文言) で rg する。Swift / Go の repo で dupscan (`dupscan index -name` / `dupscan gate`) が動けば使い、動かなければ使えなかったと書く。
      見つけたら、既存の実装の file:line と、置き換えたときに挙動が変わるか (引数・エラー・例外の扱いの差) を書く
4. 読み取りのコマンド (git show / git diff / git log / rg / cat / ls) は自由に使ってよい。ビルド・テスト・`ps` は実行しない (この周は対象の tree で走るので、ビルドの lock を握ると、同じ tree の Claude のビルドを止める)。実行で確かめたいものは、何を走らせれば確定するかを書く (実験の周が走らせる)
5. 一覧を書き終えたら、指摘が 0 件のファイル・関数をもう一度見直す
```

**モードごとの指示:**

- 通常: 足さない
- 厳しめ (`--strict`): `データ破壊・クラッシュ・並行処理の不整合を最優先で探す。P1 / P2 には再現手順 (入力・順序・環境) を必ず付ける。` を足す
- 敵対的 (`--adversarial`): 頭書きを下の「敵対的モード」テンプレートの冒頭の段落に置き換え、進め方の後にテンプレートの「やること」と「出力」を続ける。共通の出力は足さない (「見た範囲」は最後の 4 つの見出しの中に書く)

**出力 (通常・厳しめ):**

```
## 出力
- 指摘の件数を絞らない。確度で 2 つに分ける:
  - 指摘: 発火条件をコードで示せるもの。file:line / 発火条件 (入力・状態・順序) / 何が壊れるか / 最小の構造的修正案。重要度順 (P1: データ破壊・クラッシュ・誤った結果 / P2: 特定の条件での誤動作・回帰 / P3: テストの不足・将来壊れやすい形)
  - 要確認: 疑わしいが確定できないもの。何を確かめれば確定するかを添える
- 見た目・命名・好みの指摘は書かない。設計 (h・i・k) と性能 (j) の指摘は、どの規則がどこに写っているか・どの型にどの責務が足されたか・何回 × いくらかを file:line で示せるものだけ書く (P2 か P3)
- 「見た範囲」の表は、最後の 4 つの見出し (round-output) の中に書く
- 要約・称賛は書かない
```

**敵対的モード（`--adversarial`）:**

```
この変更は「壊れている」という前提で敵対的にレビューして。目的は感想を述べることではなく、壊れることを具体的に実証すること。

## やること
- この実装を壊す入力・状態・順序・タイミング・環境を自分で構築する（境界値 / 空・巨大・不正データ / 異常系 / 並行・再入 / 再送・二重実行 / 部分失敗 / リトライ / 再起動 / 権限・ネットワーク断 / 別プラットフォーム・別バージョン）
- コード・コメント・コミットメッセージ・テスト名にある主張（「〜は保証される」「対応済み」「検証済み」「ありえない」）を 1 件ずつ反証しにいく。反証できなかったものは「反証できなかった」と明記する
- テストが実装を追認しているだけでないか疑う: 自作エンコーダを自作デコーダで往復させるだけの循環テスト、常に真になるアサーション、本物の契約とずれたモック、失敗しても気づけないテスト
- 「問題なし」で終わらせない。壊せなかったなら、どこまで攻めて壊せなかったのかを書く

## 出力
問題ごとに: file:line / **発火条件**（具体的な入力・順序・環境。再現手順の形で）/ 何が壊れるか（データ破壊・クラッシュ・誤結果・ハング・サイレント不整合）/ 最小の構造的修正案。
発火条件を具体的に示せないものは **「未確認リスク」** として別セクションに分けて書く（確証のない断定をしない）。要約・称賛は不要。
```

モデルと effort は、モードによらず指定が無ければ `gpt-6-luna` + `max` (下の「ルール」)。
未解決の不変条件に合う攻め口・実験を先に選ぶ。失敗の影響が大きくテストだけでは保証できない不変条件 (認証・credential の境界 / データの消失・別の対象への副作用 / 暗号化 / 複雑な並行処理・状態遷移) を持つ変更の敵対的レビューでは、`-m gpt-6.2-sol -e high` の独立した反証を 1 本足すかを決め、足した・足さなかった理由を報告に書く (codex-drive のモデル表の条件 2)。足すなら R6 の後・集約の前に、周の名前を `sol` にし、R2〜R5 と同じ部品 (観点は「前の周までの全項目の反証」) で `-o <work>/sol` に回す。

**例外**: ユーザーか呼び出し側の skill がモデル・effort を指定していれば従う。完了は本数でなく、対象差分・重要な不変条件・採用指摘・未確認範囲を照合して判断する。枠切れ・失敗で周が欠けた場合も「指摘なし」を正しさの証明にせず、欠けた周と未解決の重要項目を報告に書く。

### 4. レビューの実行 (1 周の検出と、観点の違う 5 周の反証)

周は直列に回す。**R1** は手順 3 のプロンプトで検出する。**R2〜R6 の 5 周の反証は毎回全部回す** (ユーザー決定 2026-12-13。2026-12-10 の「反証 1〜2 周・3 周で打ち切り」を置き換えた。codex の枠が余っているので、luna の周を増やして指摘の確度と網羅を上げる)。
5 周は観点を変える。同じ観点の run を重ねると、同じ探し方の見落としを繰り返すから (2026-12-10 の「同じ観点の run を並べない」は保つ)。

| 周 | 観点 | この周がやること |
|---|---|---|
| R2 | 指摘の精度 | 前の周の「指摘」「要確認」(敵対的モードなら「未確認リスク」も) を 1 件ずつコードで確かめ、確定・却下・要確認に分ける |
| R3 | 見落とし | 前の周の「見た範囲」で「候補なし」の範囲と手薄な観点 (進め方の a〜k) を、呼び出し元・テスト・異常系の側から読み直す |
| R4 | 回帰・仕様・設計 | 呼び出し元が前提にしていた契約・消した処理が副次的に守っていたもの・commit message / issue / コメントの主張と実装の食い違い・本物とずれた fake。進め方の h (ドメインの抽出)・i (巨大化)・k (写しのメソッド) を重点的に攻める |
| R5 | 状態・順序・環境・性能 | 並行・再入・中断と再開・再起動・時間切れ・初期化の順・外部コマンドや OS・バージョン・環境変数の差。進め方の j (性能) |
| R6 | 実験 | 使い捨ての worktree で再現テストを書いて走らせ、却下以外の項目を実行の結果で確かめる。実装をわざと壊して、既存のテストが落ちるかも見る。性能の項目は前後で小さな計測を走らせる |

**台帳**: 周の出力を Claude が読んで合わせることはしない (6 周ぶんの本文が Claude の文脈に入る)。代わりに次の形にする。
- 各周は自分の出力 (`<work>/r<N>/review.out.md`) だけを書く。どの周のプロンプトも、先頭に `この周の名前: r<N>`、最後に `templates/round-output.md` を連結する。呼び出し側の skill が同じ変更に回を重ねるときは、どの周の名前 (r6・gap・sol を含む) の前にも `k<回>` を付ける (2 回目なら `k2r1`・`k2gap`。R6 のプロンプトの `この周の名前: r6` も書き換える。前の回の ID と同じ文字列にしない)。出力の最後は「新しい項目 / 判定 / 見た範囲 / 壊せなかった箇所」の 4 つの見出しになる
- 2 周目からのプロンプトには `## これまでの周の出力` の節を置き、前の周までの `review.out.md` (取りこぼしの run も) の絶対パスを全部並べて「全部読んでから始める (前の周の却下の根拠もここにある)」と書く。Claude は本文を開かずにパスだけを並べる
- R6 (と取りこぼしの run) の後に、**集約の run** を 1 本回し、最終の台帳 `<work>/merge/merge.out.md` を作らせる (手順 5 の 4)。Claude が読むのは、この台帳と、採るか決める項目の根拠になった周の出力の該当の行だけ

深掘りの run は 10 分を超えることがあるので、**各周を Bash ツールの `run_in_background: true` で起動し、完了の通知を待つ** (前面で回すと Bash の上限で切れる)。R1〜R5 は `codex-run` が `command codex`・`</dev/null`・`--ephemeral -o`・モデルと effort (gpt-6-luna + max)・stdout と rc の保存を引き受ける。

```bash
# N 周目 (N = 1〜5)。<work> は手順 2 で控えた絶対パス。r<N> は作らずに渡す (空でない dir は codex-fanout が拒否する)
# 未コミット変更 (-C は手順 2 の対象の tree。cwd が対象の tree なら省ける)
codex-run -C <対象の tree> -o <work>/r<N> -l review -t 2400 review <work>/prompt.r<N>.md
# commit / 基点付き差分
codex-run -C <work>/src -o <work>/r<N> -l review -t 2400 ro <work>/prompt.r<N>.md   # -C は手順 2 の読み取り用の worktree
# codex exec review は -C を受け付けないので、別の tree を読ませるときは codex-run の -C (cd) を使う
```

- `-t 2400` は 1 本の上限 (秒)。時間切れ (runs.tsv の rc=124) なら、同じ周を変更ファイルの組で 2 つに分け、周の名前を `r<N>a`・`r<N>b` (出力は `-o <work>/r<N>a` など) にして 1 回だけ回し直す (同じ run をそのまま再試行しない)。それも落ちた組は手順 5 の 3 で飛ばす
- 待つ間は手動でポーリングしない。完了の通知が来たら、その周の rc と本文の有無を手順 5 の 1〜3 で見てから次の周を組み立てる

**反証の周 (R2〜R5) のプロンプト**: `この周の名前: r<N>` + `part.head.md` + `part.steps.md` + 下の節 + `part.mode.md` (敵対的モードのとき) + `part.out.md` + `templates/round-output.md` を連結する。`<観点>` と `<この周がやること>` は上の表の行を写す。

```
## これまでの周の出力
次のファイルを全部読んでから始める (前の周の却下の根拠もここにある):
<前の周までの review.out.md の絶対パスを 1 行に 1 つ>

## この周の観点: <観点>
これまでのレビューは間違っているという前提で反証して。この周は <この周がやること>。
- 前の周までの項目は、この周の観点で見て状態が変わるものだけを「判定」に書く。発火条件が成り立つなら「確定」、どの行がその条件を防ぐかを示せるなら「却下」(その行を書く)、どちらも示せなければ「要確認」のまま何が足りないかを書く
- 前の周の項目を新しい項目として挙げ直さない
- 前の周と同じ順で読まない
```

**実験の周 (R6)**: 書き込みが要るので `codex-run` (read-only と review だけを扱う) を使わず、使い捨ての worktree で codex を直接起こす。

```bash
# <repo>・<対象の tree>・<対象の最も新しい commit> は手順 2 で控えた値
git -C <repo> worktree add --detach <work>/exp <対象の最も新しい commit>
```

未コミット変更が対象のときだけ、次で変更を写す (commit が対象なら飛ばす。対象の tree の編集の途中の状態を exp に入れない)。
apply が rc≠0 なら R6 を飛ばし、報告に「実験の周は回していない (変更を写せない)」と書く (写せないまま走らせると、変更の無い木で実験する)。

```bash
# submodule の参照の差は写さない。差分が未追跡のファイルだけなら patch は空なので apply を飛ばす
git -C <対象の tree> diff HEAD --binary --ignore-submodules --no-ext-diff --no-textconv > <work>/uncommitted.patch
if [ -s <work>/uncommitted.patch ]; then git -C <work>/exp apply <work>/uncommitted.patch; echo "apply rc=$?"; fi
# 未追跡のファイル。tmp/ を ignore しない repo でも、レビューや呼び出し側の skill の置き場 (tmp/ の下) を写さないよう外す
(cd <対象の tree> && git ls-files -z --others --exclude-standard -- ':!:tmp/' | cpio -pdm0 <work>/exp)
```

```bash
# 実験の一時 dir。repo の外の短いパスにする (<work> の下は UNIX ソケットのパスの上限 104 字を超え、repo の中なので
# 「repo の外」を前提にするテストも赤くなる)。sandbox は /tmp に書ける。<tmp> として控え、手順 6 で消す
mktemp -d /tmp/cr6.XXXXXX
# 依存の取得・プリビルド・lock / resolved のファイルを正本に揃えるのは、ここで済ませる (sandbox の中はネットワークが無い。
# exp.base より前に済ませ、取得が書いたファイル (go.sum など) を exp.patch に入れない)。Go なら:
(cd <work>/exp && GOFLAGS=-mod=mod GOCACHE=<tmp>/go GOTMPDIR=<tmp> go mod download)
# codex が書く前の木を控える (exp.patch を codex が書いたものだけにするため)。git -C <work>/exp が別の repo (本体の checkout) に当たっていないかを先に見る。
# 当たっていたら (echo が出たら) R6 を飛ばして報告に書く
[ "$(git -C <work>/exp rev-parse --show-toplevel)" = "<work>/exp" ] && git -C <work>/exp add -A && git -C <work>/exp write-tree > <work>/exp.base || echo "exp の toplevel が合わない"
mkdir <work>/r6
# sandbox は worktree と $TMPDIR の外への書き込みを拒むので、キャッシュの置き場を <tmp> の下へ向ける (exp の中に置くと exp.patch に混ざる。
# codex-drive の parallel-launch.md の sandbox の節と同じ扱い)
TMPDIR=<tmp> GOCACHE=<tmp>/go GOTMPDIR=<tmp> GOFLAGS=-mod=mod XDG_CACHE_HOME=<tmp>/cache \
  runtimeout 2400 codex exec -s workspace-write -c approval_policy="never" -C <work>/exp -m gpt-6-luna -c model_reasoning_effort="max" \
  --ephemeral -o <work>/r6/review.out.md "$(cat <work>/prompt.r6.md)" </dev/null > <work>/r6/review.log 2>&1; echo $? > <work>/r6/rc
# 走り終えたら、codex が書いたものだけを証拠として残す (手順 6 で worktree ごと外す)
[ "$(git -C <work>/exp rev-parse --show-toplevel)" = "<work>/exp" ] && git -C <work>/exp add -A && git -C <work>/exp diff --cached "$(cat <work>/exp.base)" > <work>/r6/exp.patch
```

R6 のプロンプト: `この周の名前: r6` + `part.head.md` + 下の節 + `templates/round-output.md` を連結する。

```
## これまでの周の出力
次のファイルを全部読んでから始める:
<前の周までの review.out.md の絶対パスを 1 行に 1 つ>

## この周の観点: 実験
前の周までの項目のうち、最後の判定が「却下」でないものを、実際に動かして確かめる。この worktree は使い捨てで、中のファイルは自由に書き換えてよい。git の操作 (commit / checkout / stash) はしない。
一時ファイルは $TMPDIR (この run のために用意した dir) に置き、worktree と $TMPDIR の外には書かない。pkill / killall や広いパターンの kill は打たない。自分が起こしたプロセスを止めるときは、起こしたときに控えた pid だけを kill する。
GUI のアプリ (Electron・ブラウザ・AppKit を使う macOS のアプリ) を起動しない。この sandbox の中では WindowServer に繋げず、Electron は起動の直後に abort して、利用者の macOS にクラッシュレポートを残す。GUI を起こさない実行 (Jest の jsdom・`node_modules` の Electron を `ELECTRON_RUN_AS_NODE=1` で node として走らせる) は止めない。パッケージしたアプリは fuse (`runAsNode`) でこの変数を無視することがあり、GUI として起動するので使わない。GUI のアプリを起動しないと確かめられない項目は「組めなかった (GUI のアプリを起動できない)」と書き、コマンドの欄は「GUI のアプリのため走らせていない」とする。
1. 項目ごとに、発火条件を再現するテスト (か最小のスクリプト) を書いて走らせる。落ちれば「確定 (実験)」。条件どおりに組んでも落ちなければ「再現せず (実験)」と、試した入力の本数と中身を書く
   (却下にはしない。1 つの入力で壊せなかったことは、誤検出の証拠にならない)。組めなければ何が足りないかを書いて元の状態のまま
2. 変更した関数ごとに、まず変異なしで既存のテストを走らせ、緑で走ることを確かめる。走らない・赤なら、変異の項は全部「実行できなかった」にする
   (環境のせいの赤を、変異を検出したと数えない)。緑なら、実装をわざと壊す変異 (条件の反転・guard の削除・境界の ±1) を 1 つずつ当てて同じテストを走らせ、
   落ちた assert の名前を書く。落ちなかった変異は「テストの不足」として新規の指摘にする。変異は試すたびに元へ戻す
3. 性能の項目は、変更の前後を同じ入力で計測する小さなスクリプトを走らせ、回数と時間を書く (測れなければ要確認のまま)
4. sandbox で実行できなかったコマンドは、コマンドと拒否の文言を書く

## 出力
- 確かめた項目ごとに: ID / 確定 (実験)・再現せず (実験。試した入力 N 本)・組めなかった (何が足りないか) / 走らせたコマンドと結果の要点 (rc と落ちた assert)。状態が変わったものは「判定」にも書く
- 新しい指摘 (落ちなかった変異を含む) は「新しい項目」に、再現のコマンドを添えて書く
- 当てた変異の一覧: 関数 / 変異前に緑で走ったか / 変異 / 落ちた assert (落ちなければ「なし」)
```

- R6 で worktree を切れない (bare の repo・権限) ・`runtimeout` が無いときは、R6 を飛ばし、報告に「実験の周は回していない」と理由を書く
- R6 が書くのは使い捨ての worktree と `<tmp>` の中だけ。対象の tree には触らない。workspace-write の sandbox は `/tmp` などにも書けるので、書ける場所を限るのはプロンプトの指示で、sandbox ではない
- R6 のプロンプトが GUI のアプリの起動を止めるのは、codex の sandbox (seatbelt) の中で起動した Electron が、`[NSApplication sharedApplication]` の `HIServices` の `_RegisterApplication` で abort するため。
  2026-12-19 に、ある Electron アプリの R6 (`codex exec -s workspace-write`) で 4 件のクラッシュレポートが出た (プロンプトに「起動できない」と書いただけでは、codex が試しに起動した)。
  同じ日に、最小の Electron アプリを `codex sandbox -- <Electron の実体> <app の dir>` で起動すると rc 134 で同じ abort、sandbox の外では rc 0 だった。ブラウザ・AppKit のアプリは同じ形になりうるが未確認
  sandbox が WindowServer への接続を許すようになったら、R6 のプロンプトの GUI の行とこの箇条を両方外す
- Go・Swift などでテストが sandbox で走らない repo では、変異の項は「実行できなかった」で返ってくる。それが分かったら、次からは変異を Claude 側 (`mutate-verify`) で当てる
- R6 が終わったら、`ps -Ao pid,ppid,etime,command` で `<work>/exp` を含むプロセスが残っていないかを見る (`runtimeout` が子孫を止めるのは時間切れのときだけ)。残っていれば、その pid だけを止める

### 5. 結果の読み取りと報告

1. 各周の後に `<work>/r<N>/runs.tsv` の rc と cause を見る (R6 は `<work>/r6/rc` と `review.log`)。cause が `usage_limit` (R6 は `codex-usage-limit <work>/r6/review.log "$(cat <work>/r6/rc)"` が rc=0。codex-fanout と同じ規則で読み、log の途中の一致では上限にしない) なら枠切れとして、それ以降の周を起こさず、その周までの出力で 4 の集約へ進む
2. `<work>/r<N>/review.out.md` が空でないかを見る (中身は開かない)。空で、rc が 0 なら、log の最後の最終応答を機械で写す (`codex exec review` は `-o` に最終メッセージを書かず stdout にだけ出すことがある)。rc≠0 なら写さずに 3 へ進む (落ちた run の log の後ろの方は、思考とコマンドの出力で、本文ではない)。
   `templates/round-output.md` は見出しを行頭に書かないので、log の中のプロンプトの写しは行頭の `### 新しい項目` に当たらない。前の周の出力を cat した出力は当たりうるので、最後に現れたものから後を取る:
   `awk '/^### 新しい項目/{buf=""; f=1} f{buf=buf $0 "\n"} END{printf "%s", buf}' <work>/r<N>/review.log > <work>/r<N>/review.out.md`
   写した「新しい項目」の ID がこの周の名前で始まらない (前の周の出力の写しを拾った) なら、写したものを消して 3 の失敗として扱う。
   round-output を連結しない run (codex-lead の Pass A など、ほかの skill が codex を直接呼ぶもの) で `-o` が空なら、この awk は使わず、log の最後の応答を Claude が読む
3. 枠切れ以外で、どちらにも本文がない (非ゼロ終了・時間切れを含む) なら、blind リトライはせず、log の末尾を添えて失敗をユーザーに報告する。R1 なら終える。R2〜R5 なら、その周の `review.out.md` に「(この周は失敗)」と書き、飛ばして次の周へ進む (次の周のパスの一覧からも外す)。R6 なら「(この周は失敗)」と書き、報告に「実験の周が失敗した」と添える
4. **集約の run を回す**: `templates/ledger-merge.md` の末尾 (`## 読むファイル`) に、全部の周の `review.out.md` の絶対パスを並べて `<work>/prompt.merge.md` にし、
   `codex-run -C <repo> -o <work>/merge -l merge -t 1200 ro <work>/prompt.merge.md` で起こす (luna-max。対象のコードは読ませないので、上限は周より短い 1200 秒。`-C` は cwd が消えた worktree のときの起動の失敗を避けるため)。終わったら、どの周の ID も台帳に載っているかを機械で照合する:
   ```bash
   for f in <work>/r*/review.out.md <work>/gap*/review.out.md <work>/sol/review.out.md; do [ -f "$f" ] && awk '/^### 新しい項目/{f=1;next} /^### /{f=0} f' "$f"; done \
     | grep -o '^- \[[^]]*\]' | sed 's/^- //' | sort -u > <work>/ids.rounds
   awk '/^### 台帳/{f=1;next} /^### /{f=0} f' <work>/merge/merge.out.md | grep -o '^- \[[^]]*\]' | sed 's/^- //' | sort -u > <work>/ids.merge
   wc -l < <work>/ids.rounds; comm -23 <work>/ids.rounds <work>/ids.merge
   ```
   `ids.rounds` は各周の「新しい項目」の節の行だけから拾う (「判定」が前の回の ID を挙げても数えない)。`ids.rounds` が 0 行なのにどれかの周の「新しい項目」の節に「なし」以外の行がある (行頭の形が崩れた)、または comm が行を出したら、その ID の行だけを周の出力から grep で拾って台帳に足す (本文を丸ごと読まない)。
   集約の run が失敗したら、周の出力を Claude が読んで合わせる (このときだけ本文を読む)。
   台帳の「見た範囲」に、手順 3 の `{差分の確認}` で自分が出した変更ファイルのうち、どの周も読んでいないものがあれば、そのファイルだけを対象に R1 の部品で取りこぼしの run を 1 本回す
   (周の名前は `gap`。`## これまでの周の出力` の節も置き、「新しい項目の状態は要確認で書く」を足す。この run は反証の周を通らないため。出力は `-o <work>/gap`。起こし方は R1 と同じ)。
   回したら、集約の run を `-o <work>/merge2` でもう 1 回回し、以降は `merge2/merge.out.md` を台帳にする (見ていない範囲を「指摘なし」と報告しない)
5. 集約の台帳を最終の結果にする (状態の決め方は `templates/ledger-merge.md` の規則。却下は、到達不能や契約との不一致をコードで示せたときだけ。下の「指摘の採否」の 2)。「割れ」の付いた項目は、Claude が根拠の行を読んで決める。却下した項目は却下の根拠と一緒に別に並べる (消さない)。台帳の「件数」と、R6 の変異で落ちなかったテストの一覧も添える。指摘を次に分けて報告する:
   - **すぐ直すべきもの** (P1 と、裏の取れた P2)
   - **後回しでよいもの** (P3)
   - **要確認** (codex が確定できなかったもの。何を確かめれば確定するか)
   - 指摘が無いときは「見つからなかった」と、見た範囲の表を添えて報告する (「安全」とは書かない)
6. 敵対的モードのときは上に加えて、「**未確認リスク**」（codex が発火条件を具体的に示せなかったもの）と「**攻めたが壊せなかった箇所**」(台帳の「壊せなかった箇所」) を分けて報告する。前者は blind fix せず観測で確かめる候補、後者は「安全の証明」ではなく攻め手の記録として扱う（下記「敵対的レビューの作法」参照）
7. 指摘は報告の前に、file:line と発火条件をコードで裏取りする (下の「指摘の採否」)。高重大度の指摘があれば、修正するか確認する

### 6. 一時ファイルの削除

レビュー本文を読み終わってユーザーに報告した **直後に**、今回の `<work>` を消す。`tmp/` をレビュー結果のアーカイブ置き場にしない。

```bash
# 読み取り用の worktree (手順 2 で切ったときだけ。変更していないので外せる)。<repo> は手順 2 で控えた本体の checkout
git -C <repo> worktree remove <work>/src
# 実験用の worktree (R6 を回したときだけ)。中の変更を捨てる commit を作ってから外す (どこからも参照されない commit で、git の gc が消す)
[ "$(git -C <work>/exp rev-parse --show-toplevel)" = "<work>/exp" ] && git -C <work>/exp add -A \
  && git -C <work>/exp -c core.hooksPath=/dev/null commit -q --allow-empty -m 'codex-review R6 の実験 (捨てる)' && git -C <repo> worktree remove <work>/exp
# worktree を外せたときだけ消す (外せないまま消すと、登録だけが残る)。外せなかったら、その旨と git の出力を報告する
if [ -e <work>/src ] || [ -e <work>/exp ]; then echo "<work> を残した (worktree を外せていない)"; else rm -rf -- <work>; fi
# R6 の一時 dir (手順 4 で控えた <tmp>。mktemp が作ったパスそのものだけを消す)
rm -rf -- <tmp>
```

- `git worktree prune` は repo の全部の worktree の登録に効くので使わない (他の session の、実体が一時的に無い worktree の登録も消す)

- **削除はグロブ禁止・手順 2 で控えた完全一致パスのみ**。`"$d"/*` / `./tmp/codex-*` のような **glob を `rm` に渡さない**（`$d` は同じ session のサブエージェントと共有され、並行する他のレビューのファイルを巻き込んで消す事故になる）。`$stamp` は `date +%Y%m%d-%H%M%S.$$` で PID 込みなので、消すのはその 1 つだけ
- **固定名のマーカーファイル（例: `./tmp/.last_review_path`）にパスを退避しない**（並行セッションが同名で上書きし合い、誤ったパスを消す）
- レビュー結果は会話履歴に残しておけば十分で、ファイルを残す必要はない
- 例外的にユーザーが「ファイル残しといて」と明示した場合のみスキップ

## 敵対的レビューの作法（他スキルから参照される正本）

`--adversarial` の考え方と指摘の採否ルール。**codex-drive / codex-lead / cross-review / review-loop の敵対フェーズはここを正本として参照する**（各スキルで別々に定義し直さない）。

### 原則

- **反証責任を実装側に置く**: 「問題が見つからなかった」は「正しい」ではない。不変条件は「壊す方法が見つからなかった」ではなく「壊れないことをテスト/型/設計で固定した」で担保する
- **主張は偽と仮定して当たる**: 「対応済み」「検証済み」「テスト green」は主張であって証拠ではない。特に自動生成・エージェント生成の差分では、サマリの主張と diff の実体を必ず突き合わせる
- **自分のテストで自分を証明させない**: 循環テスト（自作エンコード↔自作デコード）・常に真のアサーション・実物とずれたモックは「green だが壊れている」を量産する。外部 vector / 実通信 / 別実装との照合で裏を取る
- **壊す条件を具体で書かせる**: 「〜の可能性がある」で止めさせない。入力・順序・環境まで下ろせない指摘は仮説であって発見ではない

### 指摘の採否（Claude 側の検閲。敵対レビューほど無検閲採用が危険）

敵対レビューは通常レビューより **false positive と過剰設計の提案が増える**。出力をそのまま実装に流さず、次で仕分ける:

1. **発火条件が具体的なもの** → コード・契約・実験で裏取りする。再現、または到達可能な経路と契約違反がコードで確認できたら修正対象
2. **再現できなかったもの** → 再現しないだけで誤検出と断定しない。契約・到達経路でも確定できなければ未確認として観測を増やす。到達不能や契約との不一致を示せた場合だけ、根拠を付けて却下する
3. **未確認リスク（発火条件が示せないもの）** → 修正せず、リスクとして報告 or issue 化する。将来の観測ポイントの候補にする
4. **「起こりえないが念のため」系の提案** → 原則採らない。取るなら「その入力がどこから来るか」を示せた時だけ
5. **壊せなかった報告** → green の根拠にしない（攻め手が浅かった可能性が常に残る）。重要な不変条件はテストで固定して初めて閉じる
6. **「下流の結果は変わらない」で却下する前に、その変更の目的（issue の受け入れ条件）と照らす** → 目的が下流の結果でないなら、それは却下の理由にならない（obaket retro 1760: 理由までちょうど比べるための helper で、理由が 1 つ欠ける指摘を「呼び出し元の合否は同じ」で却下し、2 周目に同じ指摘を受けて採り直した）

`subagent-model-tiering.md` の「下位主体の出力は main が必ず検閲する」が敵対レビューにもそのまま当てはまる。**敵対レビューの結論に敵対するのは Claude の仕事**。

## 自動化向けの出力

- `codex-run -J` / `codex-fanout -J` は JSONL のイベント、thread ID、完了/失敗、usage、コマンド実行を保存する。
  rc=0 でも完了イベント・最終応答が揃わない run は未完了として集約対象から外す。結果の正しさは引き続き裏取りする。
- 指摘を機械集約する場合は `codex-run -J -S <schema.json> ro <prompt-file>` を使う。
  schema の見本は `templates/findings.schema.json`。プロンプトで対象 SHA/差分・各指摘の ID・原典/コード根拠・
  発火条件・確認状態 (`confirmed` / `unverified`) と未検証範囲を指定する。
  `exec review` が出す素の出力形式とは混ぜず、構造化を必要とする場合は通常の read-only exec を選ぶ。
- schema 適合は形式の確認であり、主張の真偽やレビューの網羅性を保証しない。集約時は全指摘 ID の
  採用・重複・保留・却下を対応表に残し、失敗 run を「指摘なし」としない。

## プロジェクト固有のコンテキスト

Codex はリポジトリ内のコンテキストをある程度拾えるが、重要なプロジェクトルールや今回のレビュー観点は必要に応じてプロンプトに追記する。

## ルール

実行時の共通制約の正本（`codex-lead` スキルもここの `command codex` / `</dev/null` / `--full-auto` 制約を参照する。下記注記を整理・更新するときは codex-lead 側のルールも併せて見直す）。引数パース（selector とプロンプトの併用不可、`{base}..{target}` の扱い）は「手順 1」、`-o` が空だった場合の fallback は「手順 5」、出力ファイルの削除は「手順 6」が正本。この skill の手順は R6 を除いて `bin/codex-run` を通すので下の作法を codex-run が引き受けるが、codex を直接呼ぶ skill (codex-lead の設計リードなど) はこの作法を手で守る。

- `command codex` を使うこと（`codex` 直接呼び出しは zsh 関数オーバーライドでエラーになる場合がある）
- **全ての `command codex exec` 呼び出しに `</dev/null` を必ず付ける**。Claude Code の Bash ツールの stdin は非TTYのパイプ（書き込み側が開いたまま EOF が来ない）なので、prompt を引数で渡しても codex が「Reading additional input from stdin...」で stdin の EOF を待ち続け、コマンドがタイムアウトまでハングする。`</dev/null` で stdin を即 EOF にすると解消する（[openai/codex#20919](https://github.com/openai/codex/issues/20919)）。`codex exec review` (selector の有無を問わない)・`codex exec -s read-only` のどちらでも必要。codex 側が stdin チェックにタイムアウトを実装する等で修正されたら本対処は不要になる
- 常に `--ephemeral -o <出力ファイル>` を付与する。通常の exec/fallback の sandbox は `-s read-only` を明示する（`--full-auto` は使わず権限を明示する。互換フラグの有無は CLI のバージョンに依存するので、過去の引数エラーを全バージョンに一般化しない）
- `codex exec` fallback を使う時は `-s read-only` を付ける
- **モデルと effort は `-m gpt-6-luna -c model_reasoning_effort="max"` で明示する**。省略すると `~/.codex/config.toml` の値 (対話 TUI 側の都合で変わる) を拾い、実行ごとにモデルが変わる。🚨 **effort も省かない** — モデルだけ指定すると effort は config.toml の値になる (対話の都合で変わるので、組を固定するのはここ)。codex-drive のモデル表の luna-max と同じ組に揃える (ユーザー決定 2026-12-04、dotfiles issue 1163。2026-10-02 から 2026-12-04 までは sol で、effort は 2026-10-03 から high だった)。luna の effort は max より下げない。切り替え先は sol-high (`gpt-6.2-sol` + `high`) だけで、使う条件は codex-drive のモデル表の条件 2・3。luna-max と sol-high の指摘の質の比較は未実測 (issue 1163)。特定ベンチマークの優劣や API の価格を個別レビューの精度・5h 枠に一般化しない
- レビュー結果はそのままユーザーに見せる（要約しすぎない）
- `/tmp` は使わず、出力ファイルは必ず `skill-tmpdir codex-review` の dir に置く
- `codex exec review` と `codex exec -s read-only` はレビュー用途として使い、コードを変更しない。**例外は R6 だけ**: 使い捨ての worktree (`<work>/exp`) の中に限って `-s workspace-write` で書かせる。
  R6 は `runtimeout` から codex を起こすので `command` を付けない (`runtimeout` は実体を exec し、zsh の関数を通らない)
- **worktree など別 tree をレビューさせるときは `cd` する。`codex exec review` は `-C` を受け付けない**
  (`codex exec -s read-only` は取れるので取り違えやすい)。selector を使わない (プロンプト指定の) 実行なら
  `bin/codex-run` がこの差分と出力・rc の保存をまとめて引き受ける
- 深掘りの run は 10 分を超えうる。前面の Bash で回さず `run_in_background: true` で起こし、codex-run の `-t` (この skill は周が 2400 秒、集約の run が 1200 秒) で上限を持たせる (手順 4・5)
- **構造的修正優先**: 指摘の報告時、修正案は中長期的に改修を続けることを前提とした構造的な方針を優先する。場当たり的な条件分岐やワークアラウンドを修正案として提示しない
- **敵対モードの指摘を無検閲で採用しない**: コード・契約・再現で裏取りし、確定できないものは未確認として記録する（「敵対的レビューの作法」が正本）。逆に、敵対モードでない通常レビューでも「指摘なし＝安全」とは報告しない（見つからなかった、と書く）
