# 同じ操作の入口の規則を 1 つの関数に置く — なぜ・例

ルール本文: `~/dotfiles/_claude/rules/entry-point-parity.md`（`~/.claude/rules/` に link され、`paths:` に当たるコードと script のファイルを読み書きしたときに読み込まれる）。
この文書は起動時には読まれない。ルールの根拠・例を保存し、ルールを疑う・改訂するときに読む。

## なぜ (2026-12-02)

audit skill の entry-parity (N1 UI 層の判断・N2 入口ごとに約束が食い違う) を、書くときの規範として引き上げた (ユーザー指示 2026-12-02: audit の観点のうち global rule に転記できるものを転記する)。
dotfiles の issue 1088 は done の bug 240 件を語で絞って N2 の形を 4 件挙げた (語で拾えない書き方は数えていない下限。4 件のうち 1070 は bug ではなく research なので、bug に限れば 3 件)。
見つけ方が broken-code・security・作業中・dogfooding に散っていた。
入口ごとの食い違いは、各入口のテストが自分の入口だけを見るので全部緑のまま通り、利用者が別の入口から同じ操作をしたときに初めて出る。
入口を足す時点で並べて見る方が、監査で探すより安い。

監査での判定 (各件に書くこと・偽陽性として数えないもの) は audit skill の entry-parity が持つ。

## 例

- vlc-multi-video-player の issue `unify-typed-path-reading`: 端末からコピーしたパスを、お気に入りでは開け、サイドバーの入力欄では見つからなかった (入口ごとに読み方が違った)。
  お気に入りのフォームは、名前だけ変えて保存したときも保存済みのパスをエスケープとして読み直した (入口が自分で入れた値を読み直した)
- dotfiles の 1070・860: 断りや値の組み立てが画面の側にあり (UI 層の判断)、CLI・初期設定の入口がそれを通らなかった
- dotfiles の 763: issue を done へ送る入口が Go (glogx の viewer) と shell (`scripts/issue_done.sh`) の 2 実装で、バナーを外すのは viewer だけだった
- dotfiles の 511: backend の入口ごとの組み立てで、画面の一覧から足したカードだけ依頼の原文と issue の紐づけが無かった

## paths: にした理由

`no-leaky-abstraction-design.md` と同じ。常時読み込みの global 層に余りが無い。入口は script でも足すので `*.sh`・`*.zsh` も含める。
