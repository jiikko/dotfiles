# 抽象が漏れる設計を選ばない — なぜ・例

ルール本文: `~/dotfiles/_claude/rules/no-leaky-abstraction-design.md`（`~/.claude/rules/` に link され、`paths:` に当たるコードのファイルを読み書きしたときに読み込まれる）。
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

## 種別を足すときの書き漏れの項 (2026-12-02)

audit skill の polymorphism の D1 (散らばった種別の分岐)・D3 (種別の表の書き漏れ) を、書くときの規範として引き上げた。
監査で見つけるより、種別の分岐や表を書く時点で書き漏れを止める形を選ぶ方が安い。obaket では provider の種別の switch が
抽象の層の 53 か所に散らばっていたのを、どの監査も発見にしていなかった (dotfiles issue 1105)。
exhaustive な switch が止めるのは 1 つの switch の case の書き漏れだけで、同じ判別子の分岐が何か所にあるかは止めない。
監査での判定 (各件に書くこと・数えないもの) は audit skill の polymorphism が持つ。

## 例 (obaket)

寄せ先の具体は obaket の `.claude/rules/clean-architecture-boundaries.md` の「抽象化が漏れる設計を選ばない」節にある。

| 漏れの形 | obaket での寄せ先 |
|---|---|
| provider の kind で分岐して振る舞いを変える | `StorageCapabilities`・optional protocol (`as? RenamableObjectStorage` 等)・provider の型が宣言する要件 (`presentation-no-provider-specific-behavior.md`。SwiftLint が止める) |
| 具体の error (SFTP の status・HTTP の status) が protocol を越える | `SFTPErrorMapper` のように境界で共通の error に写す |
| 複数の置き場 (connection・Keychain・cache) の削除の順番を呼び出し側が守る | Core の UseCase に閉じる (「Mutation workflow のルール」) |

## 関連

- `verify-design-intent-before-refactor.md` — 既にある構造を変えたくなったとき。この rule は新しく設計を選ぶとき
