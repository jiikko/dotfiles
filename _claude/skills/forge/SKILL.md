---
name: forge
version: 2.2.1
description: 専門家エージェントの並行実行＋クロスレビューで実装・改善・レビューを行う高品質ワークフロー。「/forge」「forgeで」「専門家エージェントで実装して」、またはバグ修正の自前試行が1-2回失敗した時のエスカレーション先として発火。typo修正・数行の軽微変更には使わない。レビューのみ（修正・実装まで不要）なら cross-review、Codex単体レビューなら codex-review を使う。
---

# Forge

専門家エージェントによる高品質な実装・改善スキル。タスク実装とコードレビュー両方に対応。

## アーキテクチャ（対話シェル + 読み取り専用 CLI）

- **親セッション（この skill）**: モード選択、要件確認、設計承認、実装、セルフレビュー、修正方針、完了レポートを担当する。Phase 2 と Phase 5 のファイル変更は親だけが行う。
- **`bin/llm/forge`**: Phase 1/1.1（事前調査・相互レビュー）、Phase 4〜4.3（レビュー）、Phase 5 の再レビュー、Phase 5.3（最終レビュー）を、読み取り専用のローカル Codex CLI で実行する。`agentType` は役割として渡し、追加権限や別モデルを割り当てない。
- **`_claude/workflows/forge.js`**: ロスター・組み合わせ・プロンプト・スキーマ・制御フローの実装の正本。CLI はこれを Node で評価し、並列処理と agent 呼び出しを接続する。ネイティブランタイムとの互換性は残すが、この skill から **`Workflow` は起動しない**。

並行側はコードやファイルを変更しない。調査・レビューのために別々の書き込み worktree は作らない。モード別仕様やロスターを変更したら、`forge.js` と `_common/{modes,agents,cross-review}.md` を同期する。

## 使い方

```
/forge [タスク説明 または 対象ファイル/ディレクトリ]
```

例:
- `/forge TextElement に letterSpacing プロパティを追加` → 実装モード
- `/forge バグ #123 を修正` → 実装モード
- `/forge Sources/ViewModels/CanvasViewModel.swift` → レビューモード
- `/forge Sources/Services/` → レビューモード

## タスクタイプ判定

`$ARGUMENTS` の内容で自動判定:

| 入力パターン | タイプ | fan-out の kind |
|-------------|--------|----------------|
| ファイル/ディレクトリパス | レビュー | `review`（Ultra 選択時は `ultra`）|
| それ以外（タスク説明） | 実装 | `investigate` →（実装後）`review` |

Ultra では事前調査・レビューのどちらも `--kind ultra`。Dots の場合は `--caller dot` で Ultra になり、`--task` に各段階の目的を渡す。

## Phase -1: モード選択（必須・全タスク共通）

**通常のタスク開始時に、AskUserQuestion でモードを選択させる。** Dots 経由（`--caller dot`）の場合は Ultra 固定なので選択を尋ねない。

> **通常の実行で呼び出し元がモードを明示している場合は、この AskUserQuestion を省略してそのモードを使う**。モードを二重に尋ねない。非対話の CLI で指定が無ければ Standard。

選択肢: Minimum / Minimum+ / Standard / Maximum / Ultra（各モードの意味は `_common/modes.md`）。
提示時に `_common/modes.md` のスコアリングで算出した推奨モードを 💡 付きで明示する（例: 「💡 推奨: Standard（スコア 4）」）。

### モード選択直後に Read する共通ファイル（skill 層で使うもの）

fan-out 自体は `forge.js` が実装するため、skill 層が読むのは **判断に必要な 3 ファイルのみ**:

```
Read: ~/.claude/skills/forge/_common/modes.md          # スコアリング・モード別動作（モード推奨・再評価に使う）
Read: ~/.claude/skills/forge/_common/agents.md         # 条件付き専門家の検出ルール（extraAgents の決定に使う）
Read: ~/.claude/skills/forge/_common/skill-triggers.md # VALIDATION/DIAGNOSTIC/TESTING スキルの起動判定
```

> `_common/cross-review.md` はペアリング/統合の仕様で、実装は `forge.js` 側にある。skill 層が読む必要はない（仕様確認時のみ参照）。

## Forge CLI 呼び出し契約

Phase 1・4・5 の再レビュー・5.3 では、親セッションから対象リポジトリ内で **`~/dotfiles/bin/llm/forge`** を呼ぶ。別のエージェントを手で並べたり、失敗時にネイティブ Workflow や別モデルへ自動で切り替えたりしない。

```bash
# Phase 1: 承認済みの変更テーマと、調査用のファイル・ディレクトリを別々に渡す
~/dotfiles/bin/llm/forge --kind investigate --mode Maximum --language go \
  --path internal/export --path docs/export.md --task '進捗監視を分ける設計案'

# Phase 4: 承認済みの変更箇所と、比較に必要なコード・テストを指定
~/dotfiles/bin/llm/forge --kind review --mode Maximum --language swift \
  --path Sources/ExportState.swift --path Tests/ExportStateTests.swift

# 通常の Ultra: 事前調査・レビュー・最終レビューで同じ入口を使う
~/dotfiles/bin/llm/forge --kind ultra --mode Ultra --language go \
  --path internal/export --task '境界条件と回帰を確認する' --max-rounds 3
```

`--path` はリポジトリのルートからの相対パスで繰り返せる。調査の目的は `--task`、条件付きの観点は `--extra-agent <名前>` を繰り返して渡す。通常は Phase -1 で選んだ `--mode` を使う。CLI を直接起動して省略した場合は Standard。`--model` と `--effort` は選択でき、省略時は隔離された Codex CLI の既定を使う。認証と runtimeout は [README の Forge CLI](../../../README.md#forge-cli) を参照する。

**Dots から呼ぶ場合だけ** `--caller dot` を付ける。事前調査・レビューともに Ultra の反復分析（`kind=ultra`）を実行し、`gpt-6.3-astra` / `max` に固定される。`--kind investigate` や `--kind review` の代わりに、`--task` でその段階の目的を渡し、`rounds` と `integrated` を読む。CLI の制限や失敗を理由に別モデルへ切り替えない。要件確認・承認・実装の役割は変えない。

```bash
~/dotfiles/bin/llm/forge --caller dot --language go --path internal/export \
  --task '進捗監視を分ける設計案を比較する'
```

スコープはユーザーがすでに認可した通常のコード・文書に限る。追跡済みファイルの**作業ツリー上の内容**を読む。未追跡ファイルは対象外なので、必要な新規ファイルが含まれないときは無断でステージせず、対象にできないことを記録する。資格情報、`.git`、`.env` 等を対象に入れず、会話履歴やアカウントの情報を `--task` に書かない。CLI の除外は、本文に秘密が残っていないことを保証するものではない。実行・侵入・脆弱性の再現ではなく、防御目的の静的調査に使う。入力と並行数の上限は [README](../../../README.md#forge-cli) を参照する。

結果は stdout の JSON。終了コード 1 または `cli.status: incomplete` は、一部の成果物があっても**指定したモードの完了ではない**。`cli.failures` を確認し、未完了部分を明記する。途中成果を使う場合も、全専門家の相互レビュー完了として扱わない。長い fan-out は Bash のバックグラウンド実行で終了を待ち、出力を得る前に次の承認段階へ進まない。

### extraAgents の決め方（agents.md の検出ルール）

`forge.js` はモード別の標準ロスターを内蔵している。それに**上乗せする条件付き専門家**だけを skill 層が対象コードの内容から判定して渡す:

- `async`/`await`/`actor`/`Task` を含む → `swift-concurrency-expert`
- ファイル操作 / 外部入力 / API 通信 → `security-auditor`
- リファクタ/分割/抽出/移動/整理タスク → `refactoring-patterns`
- `NSViewRepresentable` 等 → `appkit-swiftui-integration-expert`、`Codable`/`SwiftData` → `data-persistence-expert` 等（agents.md「追加エージェント」表）

> CLI が受けるのは `--extra-agent` の名前だけ。既存のロスターとペアリングは `forge.js` で決める。

### 返り値の使い方

- `investigate`: `{ integrated, reviewed }`（Minimum は `integrated: null` で `raw` に各エージェントの生 findings）。`integrated` を Phase 1.5 の設計書作成の材料にする。Minimum では `raw` を main Claude が直接マージする。
- `review`: `{ integrated, reviewed }`（Minimum は `integrated: null` で `raw`）。`integrated.high/medium/low/excluded/conflicts` を Phase 5 の修正方針提示に使う。`conflicts` は**独自判断せずユーザーに委ねる**。
- `ultra`: `{ rounds, integrated }`。`integrated.rootCause` と `high` を修正方針に使う。

## 実装モードのフロー

```
Phase -1  モード選択（AskUserQuestion）                          [skill]
Phase 0   要件確認（AskUserQuestion）+ skill 候補特定            [skill]   → phases-0-1.md
Phase 1   事前調査 + 1.1 クロスレビュー + 統合                   [Forge CLI。Ultra/Dots は反復分析]
Phase 1.5 設計書作成 → ユーザー承認（AskUserQuestion）          [skill]   → phases-0-1.md
Phase 2   実装 + ビルド確認（難所は Agent で専門家相談可）       [skill]   → phases-2-3.md
Phase 3   セルフレビュー ×5                                     [skill]   → phases-2-3.md
Phase 3.5 VALIDATION スキル自動検証（モードと検出条件に従う）     [skill]   → skill-triggers.md
Phase 4   専門家レビュー + 4.1 + 4.2 統合                        [Forge CLI。Ultra/Dots は反復分析]
Phase 4.5 デバッグ支援（ランタイムエラー時のみ）                 [skill]   → phases-5-completion.md
Phase 5   修正方針（AskUserQuestion）→ 修正 → 再レビュー収束      [skill + bin/llm/forge で再レビュー]
Phase 5.3 最終レビュー（全モード共通）                           [Forge CLI、同じ profile]
Phase 5.5 TESTING スキル（Maximum 以上 / 現状未登録のためスキップ）[skill]
→ 完了レポート                                                  [skill]   → phases-5-completion.md
```

## レビューモードのフロー

```
Phase -1  モード選択（AskUserQuestion）                          [skill]
Phase 4   専門家レビュー + 4.1 + 4.2 統合                        [Forge CLI。Ultra/Dots は反復分析]
Phase 4.5 デバッグ支援（必要時）                                 [skill]
Phase 5   修正方針 → 修正 → 再レビュー収束                       [skill + bin/llm/forge]
Phase 5.3 最終レビュー（変更がある場合）                         [Forge CLI、同じ profile]
→ 完了レポート                                                  [skill]
```

## Phase 5 の収束ループ（skill + CLI）

1. 完了した `bin/llm/forge` の `integrated`（Minimum は `raw`）を確認し、AskUserQuestion で対応方針を確認（全部修正 / 個別確認 / レポートのみ / Issue 化）。
2. 承認された修正を main Claude が実施 → `make lint && make build && make test`（無ければ同等コマンド）。
3. 同じ CLI 設定でレビューし直す。通常は `--kind review`、通常の Ultra は `--kind ultra`、Dots は `--caller dot` を渡す。「指摘なし」または残りが全てスキップ/Issue 化されたら収束。Phase 5.3 でも入口を変えない。
4. 上限 **5 サイクル**。超過時は AskUserQuestion で継続可否を確認（詳細は phases-5-completion.md）。

## 詳細ドキュメント

各フェーズの詳細は `~/.claude/skills/forge/` 配下を該当フェーズ開始前に Read すること:

- `phases-0-1.md` - Phase 0（要件確認・interactive）/ Phase 1.5（設計書・承認・interactive）と Phase 1 の CLI 呼び出し
- `phases-2-3.md` - Phase 2（実装）/ Phase 3（セルフレビュー ×5）/ Phase 3.5（VALIDATION）— すべて skill 層
- `phases-4-review.md` - Phase 4/4.1/4.2 の**仕様**（実行は `bin/llm/forge --kind review`）
- `phase-4.3-ultra.md` - Phase 4.3 の**仕様**（実行は `bin/llm/forge --kind ultra`）
- `phases-5-completion.md` - Phase 4.5/5/5.3/5.5/完了レポート（5.3 は同じ CLI で最終確認）
- `_common/modes.md` / `_common/agents.md` / `_common/cross-review.md` / `_common/skill-triggers.md` - `forge.js` が実装する仕様の出典
- `examples.md` - 使用例
- `forge.js`（= `_claude/workflows/forge.js`） - fan-out エンジン本体
