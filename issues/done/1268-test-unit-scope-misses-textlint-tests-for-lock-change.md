# 1268 (test): make test-unit に textlint の lock を渡しても、textlint を動かすテストが選ばれない

起票日: 2027-01-02

## 概要

textlint の置き場は `_claude/skills/ja-writing/textlint/`。そのファイルを `make test-unit PATHS=…` に渡しても、textlint を実際に動かすテスト 3 本が選ばれない。
自作の規則 2 本・`formatter.cjs`・`package.json` は「対応するテストが 0 本」になる。lock で選ばれる 2 本は、偽の `bin/ja-textlint` を使う。
CI では 3 本とも回る。手元の検査が緑のまま push し、CI で初めて壊れたと分かる形になる。

3 本に `# test-scope: reads` で textlint の置き場を書くと、選ばれるようになる (使い捨ての worktree で試した)。

## 詳細

### 3 本のテスト

| テスト | 動かすもの | CI の所要 (`tests/ci_test_seconds.tsv`) |
|---|---|---|
| `tests/bin/test_ja_textlint.sh` | 自作の規則を、本物の textlint に通して固定する | 92.5 秒 |
| `tests/claude/test_ja_textlint_on_edit.sh` | Markdown を書いた直後の hook | 64 秒 |
| `tests/claude/test_ja_textlint_on_commit.sh` | commit の後の hook | 93.5 秒 |

### 実測 (2027-01-02)

置き場のファイルを 1 つずつ、2 つのコマンドに渡した。
`make test-unit DRY_RUN=1 PATHS=<ファイル>` と、`scripts/test_scope.py --tsv --paths <ファイル>` (何も指定しない選び方。CI と同じ)。
置き場の追跡されているファイルは 7 個。`LICENSE-yomiyasu` は表から外した (取り込み元のライセンスの文で、テストと `bin/ja-textlint` のどちらも読まない)。

| 渡したファイル | `make test-unit` が選ぶテスト | うち 3 本 | CI が選ぶテスト | うち 3 本 |
|---|---|---|---|---|
| `package-lock.json` | 2 本 | 0 | 61 本 | 3 |
| `package.json` | 0 本 | 0 | 61 本 | 3 |
| `rules/ja-ai-vocabulary.js` | 0 本 | 0 | 59 本 | 3 |
| `rules/ja-bold-not-rendered.js` | 0 本 | 0 | 59 本 | 3 |
| `formatter.cjs` | 0 本 | 0 | 61 本 | 3 |
| `textlintrc.json` | 2 本 | 2 | 61 本 | 3 |

- lock で選ばれる 2 本は `tests/scripts/test_ja_textlint_deps.sh` と `tests/zshrc/test_dotfiles_check_result_ownership.sh`。どちらも lock のパスを直に書いている。
  どちらも偽の `bin/ja-textlint` を置き、本物の textlint を起こさない (テストの中のコメントに「本物の bin/ja-textlint は起こさない」とある)
- `textlintrc.json` で選ばれる 2 本は `tests/bin/test_ja_textlint.sh` と `tests/claude/test_ja_textlint_on_edit.sh`。このファイルのパスを直に書いている
- 0 本のファイルは、`make test-unit` の出力に「対応するテストが 0 本 (lint だけ)」と名前が出る。rc は 0

### 選ばれない理由

- `make test-unit` が選ぶのは、渡したファイルを直に名指すテストと、`# test-scope: reads` でそのファイルか祖先の dir を書いたテスト。
  dir ごと選ぶ分 (`_claude/` の変更で `tests/claude` の全部) と、dir を数え上げるテストは回さない。CI に任せる
  ([1226](1226-feat-ban-local-make-test-add-test-unit.md) の決定)
- 3 本は、置き場のファイルをほとんど名指さない (名指すのは `textlintrc.json` だけ)。中身を読むのは、テストが起こす `bin/ja-textlint`。
  CI の選び方では「`_claude/skills/ja-writing/` を数え上げるテスト」「`tests/claude` の全部」として選ばれる
- `reads` の宣言は、`tests/bin/test_ja_textlint.sh` に `src/ja-writing` があるだけ。ほかの 2 本に宣言は無い

### 影響

- `bin/land` は、変えたファイルについて `make test-unit` が緑だった記録を見つければ通す。選ばれたテストが 0 本でも緑になる
- 自作の規則を変えて手元の検査だけを回すと、規則を固定しているテスト (`tests/bin/test_ja_textlint.sh`) が 1 度も走らないまま push される。
  壊れていれば、push の後の CI で分かる (CI の赤は知らせるだけで、push は止めない)
- 2027-01-01 に textlint を 16.1.4 から 16.2.6 に上げたときは、3 本を手で別に回した ([1259](../1259-human-dismiss-glob-dependabot-alerts.md) の記録)。
  回すと決めたのは作業者で、道具は何も求めなかった。そのとき lock で選ばれるテストは 0 本だった (今の 2 本は、その後の変更で lock を名指すようになった)
- 頻度は低い。置き場を変えた commit は 17 件 (2026-11-04 から 2027-01-01)。規則を変えた 12 件は、2026-11-21 が最後。
  `make test-unit` を足した 2026-12-23 より後は 2 件 (2026-12-31 の Dependabot の更新と、2027-01-01 の textlint の更新)

### 既にある決定

- 1226: `make test-unit` は、dir ごと選ぶ分と数え上げるテストを回さず、出力の「CI に任せた」の行に種類と件数を出す。対応するテストが 0 本のファイルは、名前を出して lint だけで通す
- 1226 の反証レビューの P2-3: CI が skip するテストのために、`test-scope: reads` で dir を書いたテストを `make test-unit` も選ぶようにした
- `scripts/test_scope.py --help` の「読まないもの」: テストがパスを変数で組んで読むファイルは、宣言で補う

下の案 1 は、1226 が用意した宣言を 3 本に足すだけで、上の決定は変えない。

## 対応方針 (案。選ぶのは着手する人)

1. **3 本に宣言を足す**: 3 本のテストに、textlint の置き場を `reads` で書く
   - `tests/bin/test_ja_textlint.sh` は、今の宣言に置き場を足す (`# test-scope: reads src/ja-writing _claude/skills/ja-writing/textlint`)
   - ほかの 2 本には、`# test-scope: reads _claude/skills/ja-writing/textlint` を足す
   - 使い捨ての worktree で試した (2027-01-02。commit していない)。足した後は、上の表の 6 ファイルのどれを渡しても、
     `make test-unit` の選び方 (`scripts/test_scope.py --unit`) が 3 本を選んだ。宣言の形の検査 (`scripts/check_test_scope_decl.sh`) は rc 0 だった
   - CI の選び方は、見た範囲で 1 か所だけ変わった。`_claude/skills/ja-writing/SKILL.md` を渡したときのテストが 59 本から 58 本になり、`tests/bin/test_ja_textlint.sh` が外れた。
     宣言でパスを名指したテストは、祖先の dir の数え上げでは選ばれなくなる (`scripts/test_scope.py --help` の「選び方」)。
     このテストが skill の dir で読むのは `textlint/` と `words/` (テストの起こす `bin/ja-textlint` が読む分を含む)。
     `SKILL.md` は読まない (コメントでない行を grep した)。外れても、見るものは減らない
   - 見た範囲は、表の 6 ファイル・`words/allow.txt`・`SKILL.md`。`SKILL.md` のほかは、足す前と同じ本数で、3 本とも選ばれた
   - 手元の検査は延びる。3 本の CI の所要は合わせて 250 秒。手元の所要は、この issue では測っていない。
     `tests/claude/test_ja_textlint_on_edit.sh` だけは、[1161](1161-test-ja-textlint-on-edit-crlf-silent-under-load.md) の進捗に、単独で回した値がある
     (2026-12-22。38〜42 秒と 77 秒。そのときの中身で、マシンが混んでいたときの値)
2. **同じ形を機械で挙げる**: 検査を 1 つ足す。対象は、`make test-unit` が 1 本も選ばないファイル (文書を除く)。そのうち、CI の選び方なら dir ごとか数え上げで選ばれるものを挙げる
   - 同じ形がほかの dir に何本あるかは数えていない
   - 1226 は 0 本を「名前を出して lint だけで通す」と決めている。検査を足すなら、その決定を名指しして、0 本のままでよいファイルの線引きを決める必要がある

推奨は 1。2 は、同じ形が別の dir でもう 1 回見つかってから考える。

受け入れ条件 (1 を採るとき):

- [ ] 表の 6 ファイルのどれを渡しても、`make test-unit DRY_RUN=1` が 3 本を選ぶ
- [ ] 宣言を足す前と後で、CI の選び方が選ぶテストを skill の dir の各ファイルで比べ、減るのが上の 1 か所だけだと確かめる
- [ ] `make test-test-scope-decl` が通る
- [ ] 手元の所要を 1 回測って、この issue に書く

## 関連ファイル

- `scripts/test_scope.py` (`--unit` の選び方)・`scripts/test_unit.sh`・`scripts/check_test_scope_decl.sh`
- `tests/bin/test_ja_textlint.sh`・`tests/claude/test_ja_textlint_on_edit.sh`・`tests/claude/test_ja_textlint_on_commit.sh`
- `_claude/skills/ja-writing/textlint/` (`package.json`・`package-lock.json`・`textlintrc.json`・`formatter.cjs`・`rules/`)
- 関連 issue: 1226 (`make test-unit` を足した決定)・1259 (textlint を上げたときの手元の検査の記録)

## 進捗

- [x] 対応方針を選ぶ: 案 1 (2027-01-02。ユーザーの承認)。案 2 (同じ形を機械で挙げる検査) は採っていない
- [x] 実装 (宣言を足す) と、前後の選び方の比較

### 起票時の反証レビュー (2027-01-02、sonnet の読み取りだけのサブエージェント 1 体。本文の commit の前)

この issue への指摘は 2 件 (どちらも P3)。実物で確かめて、2 件とも反映した。

- 直した (P3): 置き場の追跡されているファイルは 7 個で、表は 6 個だった。`LICENSE-yomiyasu` を外した理由を書いた
- 直した (P3): 「手元の所要は測っていない」に、1161 の進捗にある 1 本の値を足した

反証できなかったもの (レビューが自分で確かめた範囲):

- 表の 6 行の本数。`scripts/test_scope.py` を 2 つの選び方で回して、同じ値になった
- CI の所要の 3 つの値 (`tests/ci_test_seconds.tsv`) と、commit の件数 (17 件・12 件・2 件。`git log`)
- 案 1 の効果。レビューは、`scripts/test_scope.py` を読み込み、メモリの上で宣言を足して前後を比べた (ファイルは書き換えていない)。
  置き場の全部のファイルで 3 本が選ばれた。`_claude/` の追跡されているファイル全部のうち、CI の選び方からテストが外れるのは `SKILL.md` の 1 本だけだった。
  この比べ方の結果は、こちらでは回し直していない (こちらで見た範囲は、案 1 の「見た範囲」のとおり)

### 2027-01-02: 実装 (案 1)

commit「test(ja-textlint): textlint を動かすテスト 3 本に、置き場と語の一覧の test-scope の宣言を足す (issue 1268)」

宣言には `textlint` のほかに `words` (語の一覧の dir) も入れた。対応方針の案 1 に書いた形とは、ここが違う。
宣言は祖先の dir の数え上げを止めるので、`textlint` だけを書くと、`words` を変えたときにこの 3 本が選ばれなくなる。

受け入れ条件の照合 (2027-01-02):

- [x] 表の 6 ファイルのどれを渡しても、`make test-unit DRY_RUN=1` が 3 本を選ぶ。
  置き場の追跡ファイル 7 個 (表の 6 個と `LICENSE-yomiyasu`) と `words/` の 2 個を 1 つずつ渡し、9 個とも 3 本を選んだ
- [x] 宣言を足す前と後で、CI の選び方が選ぶテストを比べた。`.claude/` と `_claude/` の追跡ファイル 502 個を 1 つずつ
  `scripts/test_scope.py --tsv --paths` に渡し、選ぶテストの集合を前後で突き合わせた。
  集合が変わったのは `_claude/skills/ja-writing/SKILL.md` の 1 個だけ (61 本から 60 本。外れたのは `tests/bin/test_ja_textlint.sh`)。
  残りの 501 個は同じ集合で、うち 119 個は選ぶ理由の文だけが変わった (skill の dir の数え上げから、`tests/claude` を丸ごと選ぶ理由へ)。
  本数が「対応方針」の値 (59 本から 58 本) と違うのは、比べた木が起票の後の master だから
- [x] `make test-test-scope-decl` が rc 0
- [x] 手元の所要: 3 本を 1 本ずつ直に起こして、`tests/bin/test_ja_textlint.sh` が 42 秒、`tests/claude/test_ja_textlint_on_edit.sh` が 33 秒、
  `tests/claude/test_ja_textlint_on_commit.sh` が 31 秒 (1267 と 1269 でテストを足した後の中身。マシンは空いていた)。
  最終の中身の `make test-unit` では、ほかのテストと並べて回して 43 秒・35 秒・34 秒だった。
  置き場のファイルを変えた差では、`make test-unit` がこの 3 本の分だけ延びる

統合の後の確認 (2027-01-02): 本体の checkout で `make test-unit DRY_RUN=1 PATHS="_claude/skills/ja-writing/textlint/package-lock.json"` を打つと、
3 本が選ばれた (ほかに、lock を直に名指すテストが 2 本)。CI: 統合した先端の commit (`docs(issues): 1267・1268・1269 の実装・検査・敵対的レビューの結果を進捗に書く`) の run で、Tests・Lint・Issues が success。Tests と Lint は、GitHub の runner が付かずに始まらなかった job が 1 つずつあり、起動し直した 2 回目で通った (中身の失敗ではない)

残り: なし。案 2 は、同じ形 (CI は dir ごとに選ぶが、`make test-unit` は 1 本も選ばない) が別の dir でもう 1 回見つかったら考える。
