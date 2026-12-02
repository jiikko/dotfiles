# 抽象が漏れる設計を選ばない — なぜ・例

ルール本文: `~/dotfiles/_claude/rules/no-leaky-abstraction-design.md`（`~/.claude/rules/` に link され、毎セッション起動時に読まれる）。
この文書は起動時には読まれない。ルールの根拠・例を保存し、ルールを疑う・改訂するときに読む。

## なぜ (ユーザー指示 2026-12-02)

obaket で「抽象化の漏れ出すような設計は選択しない」を鉄則として立てた。原則は repo に依存しないので global に置き、
repo ごとの寄せ先 (その repo の仕組みの名前) は各 repo の rule に置く。

漏れた抽象は、使う側に具体の知識を要求するので、実装を 1 つ足すたびに使う側の全部を見直すことになる。
しかも漏れは compile も lint も止めないことが多く (空の実装・kind の比較・SDK の error の素通し)、気づくのは
新しい実装で使う側が壊れたときになる。

## paths: にした理由 (2026-12-02)

常時読み込みの指示ファイルの合計 (`scripts/check_instruction_budget.sh`) の global 層の余りが 139 字しかなく、375 字に詰めた本文でも収まらなかった。
interface の設計はコードのファイルに触れて進むので、コードの拡張子で条件ロードにした。コードに触れずに設計を議論する場面の入口は
`_claude/CLAUDE.md`「設計方針」の 1 行。常時読み込みに戻すなら、他の rule の実例・根拠を rationale へ移して余りを作ってから。

## 例 (obaket)

寄せ先の具体は obaket の `.claude/rules/clean-architecture-boundaries.md` の「抽象化が漏れる設計を選ばない」節にある。

| 漏れの形 | obaket での寄せ先 |
|---|---|
| provider の kind で分岐して振る舞いを変える | `StorageCapabilities`・optional protocol (`as? RenamableObjectStorage` 等)・provider の型が宣言する要件 (`presentation-no-provider-specific-behavior.md`。SwiftLint が止める) |
| 具体の error (SFTP の status・HTTP の status) が protocol を越える | `SFTPErrorMapper` のように境界で共通の error に写す |
| 複数の置き場 (connection・Keychain・cache) の削除の順番を呼び出し側が守る | Core の UseCase に閉じる (「Mutation workflow のルール」) |

## 関連

- `verify-design-intent-before-refactor.md` — 既にある構造を変えたくなったとき。この rule は新しく設計を選ぶとき
