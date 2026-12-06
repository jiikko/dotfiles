# survey-receiver-guards-before-passing-new-values — 発動したときに読む手順

rule `_claude/rules/survey-receiver-guards-before-passing-new-values.md` の本文から、常時読み込みの字数を減らすため 2026-12-06 に移した (issue 1169)。起動時には読まれない。

## HTTP の fake・stub

- **HTTP の fake・stub は、受け側が応答を届ける時点を変える header (Content-Type・Content-Length・Transfer-Encoding) を本物に合わせて付け、
  「header が届いた後」を前提にするテストは、その状態に入ったことを assert する**。省くと受け側の待ち方が変わり、テストは狙った状態に入らないまま緑になる

## extension の実装つきの要件

- **protocol に、conformer が書かなくても使われる実装 (extension の実装) つきで要件を足すときは、本物を包む conformer (proxy / decorator / wrapper) を全部挙げ、転送を同じ変更で足すか起票する**。
  その実装 (何もしない・1 件だけ返す) はビルドを落とさないので、包む側が転送し忘れると機能が気づかないうちに消える
