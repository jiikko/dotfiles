# 1201 (feat): ja-writing に本家 yomiyasu v3.1.0 → v3.6.0 の差分を取り込む

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`src/ja-writing` は本家 [yomiyasu](https://github.com/nanaism/yomiyasu) v3.1.0 (commit `db78b9bc`) の Go の写しで、答えを本家と揃えている (epic 1072)。
本家は v3.6.0 (2026-12-20、commit `d0cb703c`) まで 14 commit 進んだ。固定する commit を v3.6.0 に上げ、差分を Go の実装・記録・語の一覧・文書に反映する。
ユーザーの依頼 (2026-12-22): 差分を取り込んで新しくする。時間はかかってよい。やることを先に issue に書き、進めながら更新する。

「本家と答えを揃える」(epic 1072 のユーザー決定 2026-11-12) は変えない。本家の動作が dotfiles に合わない所は、Go の実装でなく
dotfiles の設定 (`_claude/skills/ja-writing/words/`・hook の `jw_rules`) で調整する。

## 差分の大きさ (2026-12-22 に `git diff --no-index --stat` で測定)

| 本家のファイル | 増減の行 | 主な中身 |
|---|---|---|
| `markdown_visibility.py` | 190 | 行の構造をタブを 4 列ごとの位置まで広げて読む・リスト項目と引用の中のコードの囲みの境目・`content_column` |
| `yomiyasu_lint.py` | 342 | `pause_comma` を種類なしでも当て、拾う形を広げる・`calque` の型 4 に 段 / 門 と、git の語が無い枝・`slide_comma` が見出しの読点を全部見る・`ai_phrase` に 2 つの形・`DOC_TYPE_OFF_RULES` |
| `yomiyasu_diff.py` | 3,423 | 午前 / 午後と 24 時制・▲△と負の数・伏せた番号・限定 / 義務 / 期限 / 条件 / 境目の語・入れ子の主語と話題の入れ替わり・保証と再発防止の誓いの言い方・宛名・なら / たら の読点 (足した関数とクラスは 111) |
| `yomiyasu_check.py` | 274 | 登録のロックに OS の排他ロック (`flock`)・登録の後に変わった原文を断る・`start` が途中で失敗したら前の登録を残す・検査の途中の予約を回数の上限と分ける (`run_busy`) |
| `yomiyasu_hook.py` | 123 | 案内のコマンドに `--state-dir` を付ける・最終稿の照合 |
| `references/lists/intensifiers.txt` | 10 | 語の追加 (ほかの一覧 7 本・LICENSE 2 本は同じ) |
| `references/` の Markdown・`SKILL.md` | 計 約 45 | 推敲の手順の文 |

本家の `tests/corpus/` は同じ。`tests/test_*.py` は 113 本から 144 本に 31 本増え、26 本が変わった (入力の集まり `testdata/corpus/upstream-tests/` の出典)。

## 段階

記録 (golden) は本家の出力なので、先に v3.6.0 で作り直し、赤くなった所を Go に写して緑に戻す。途中の段階は赤いので、作業は worktree の中の commit に留め、
**master には全部が緑になってから 1 回で載せる**。

- [x] 0. 変更の前の確かめ: v3.1.0 のまま `make -C src/ja-writing test` が緑であることを確かめ、直した後と所要を比べるためのバイナリを残す
- [x] 1. 固定する commit を上げる: `oracle/upstream.go`・`upstream.sha256`・`lists/`・`check/tools.go` の SHA-256・バージョンの文字列・`record_patterns.py` の `UNREAD_OK` (行番号で持つので作り直す)
- [x] 2. 入力の集まりを新しくする: `references/`・`upstream-tests/` (本家の新しいテストの文を入れないと、足した検出の枝を記録が通らない)
- [x] 3. 足した関数を直に呼ぶ記録の case を足す (本家の新しいテストが試す形を元にする)
- [x] 4. `make golden UPDATE=1` で記録を作り直す。Go を直す前に、変わった記録の一覧が上の差分の範囲に収まるかを見る
- [x] 5. `visibility/` (lint・diff・check が使うので最初)
- [x] 6. `lint/` (`pausecomma/`・calque・slide_comma・ai_phrase・種類の表・ヘルプ)
- [x] 7. `diff/` (本家の関数のまとまりごとに commit する)
- [x] 8. `check/` と hook (ロックは Go では `syscall.Flock`。Windows の枝は対象外 (dotfiles は macOS だけ) なので写さない)
- [ ] 9. 全体の検査: `make -C src/ja-writing lint test`・変異で新しいテストの赤を見る・本家との所要の比べ (`bench/`。大きい文書で本家より遅くなっていないか)
- [x] 10. dotfiles への影響: `ja-textlint` と `ja-textlint-on-edit.sh` の知らせが dotfiles の文書でどれだけ増えるかを新旧のバイナリで数え、増えた当たりを読んで `words/` か `jw_rules` を調整する
- [x] 11. skill `ja-writing` の規範: 本家の `references/`・`SKILL.md` の差分を読み、足すものと足さないもの (理由つき) を下の表に書く
- [x] 12. 文書: `src/ja-writing/README.md` (バージョン・件数・揃わない範囲)・次に上げるときの手順
- [ ] 13. 敵対的レビュー (このマシンでは codex を指示なしに使わないので opus のサブエージェント) と、指摘の対応
- [ ] 14. root の `make test` → `bin/land` → CI の確認

## 気をつけること

- `pause_comma` が文書の種類を指定しなくても出るようになるので、`ja-textlint` の info が増える (rc は `--fail-on error` なので変わらない)。
  編集の直後の hook は 5 規則だけを知らせるので `pause_comma` は出ないが、`calque` は入っていて、足された「段」「門」は dotfiles の文書でよく使う (段階 10 で数える)
- `check` の記録は道具の SHA-256 を持つので、v3.1.0 で残した記録を `verify` すると `tool_changed` になる (本家と同じ)
- 登録のロックは、本家の新旧と Go の新旧が同じ状態フォルダを触る場面がある (hook は古いバイナリで動いている間に、新しい `ja-writing check` を打てる)

## 受け入れ条件

- [ ] 本家 v3.6.0 で作った記録の全件と、Go の出力・rc が一致する (揃わない範囲は README の表にあるものだけ)
- [ ] 足した検出が、記録の case で「当たる」「当たらない」の両方を通っている
- [x] 所要が本家より遅いケースが無い (epic 1072 の終わりの状態を保つ。遅ければ値と理由を書く)
- [x] dotfiles の文書での知らせの増減を数え、増えた分の扱いを決めている
- [ ] CI が緑

## 進捗

- 2026-12-22: 差分を読み、この計画を書いた。本家の写しは GitHub の tarball から取った (`gh api repos/nanaism/yomiyasu/tarball/<commit>`)
- 2026-12-22: 段階 0〜2・5・6 を commit (「固定する commit・入力の集まり・visibility」「lint 一式」)。lint の変異は読点の 7 本が全部赤。ほかの規則の変異は段階 9
- 2026-12-22: 段階 3・7。diff を全部写した。新しい記録 `diff-pairs` (本家のテスト 67 本を写しの上で動かして集めた 4,834 組。`oracle/py/extract_test_pairs.py`) を足し、組ごとに
  `diff()`・その JSON の文字列・人が読む出力を比べる。足した直後に、既にあった記録では緑だった写し誤りを 1 種類 (9 組) 見つけた: 言い方の変化が 0 件のときに
  「渡されていない」と取り違え、「電話かメール → 電話とメール」の候補を出さなかった。直した後、4,834 組と、それを混ぜた乱数の 3 万組 (候補の種類 57) で食い違い 0

- 2026-12-22: 段階 4・8。check と hook を写し、記録 27 本を v3.6.0 で作り直して全部一致。足した case は登録と原文のつながりの 6 つ。登録のロックと、hook の照合の直後に
  最終稿が書き換わる・消える場面は記録で見られないので単体テストで見る
- 2026-12-22: 変異 61 本 (check・hook 22、visibility と lint 17、diff 22) で足した機能を 1 つずつ外し、60 本が赤。残る 1 本 (`armedForSource` の、同じパスの登録を原文の中身で絞る条件)
  は結果が変わらない: どの呼び出し元も、中身の変わった登録を先に断っている。最初は 2 本が緑のまま通り、記録に入力を足した:
  1 文に午前・午後の時刻が並ぶ組 300 (本家のテストは 1 文に 1 つしか入れ替えない)・後ろの候補の状態フォルダにある登録。Go の実装はどちらも足す前から本家と同じだった
- 2026-12-22: 所要の比べ (`bench/pybench.sh -n 3`、`bench/gen.py` の 15 ケース。本家 v3.6.0 と Go を同じ周に混ぜ、中央値)。全ケースで Go が速い。差が小さいのは大きい文書で、
  check の 256 KB の組が Go 1.70 秒・本家 2.27 秒、diff の 256 KB の組が 1.50 秒・1.95 秒、lint の 1 MB が 0.47 秒・0.68 秒。小さい組の check は 0.04 秒・0.47 秒。v3.1.0 の Go とは比べていない
- 2026-12-22: 段階 10〜12。下の 2 つの節と README

## dotfiles の文書での知らせの増減

tracked の Markdown 1,645 本 (`testdata`・`third_party` を除く) に、v3.1.0 と v3.6.0 の Go の `lint --json` を dotfiles の語の一覧つきで掛けた (2026-12-22)。変わったのは 2 規則だけで、消えた当たりは無い。

| 規則 | v3.1.0 | v3.6.0 | 扱い |
|---|---|---|---|
| `calque` | 640 | 669 | 設定を変えない。増えた 29 件を全部読むと、27 件ほどが「ビルドの段」「検査の段」「各段」のような工程の「段」(stage) で、規則の狙いどおりの当たり。hook は書いた行だけを知らせる |
| `pause_comma` | 0 | 1,787 | 設定を変えない。1 本に 1 件ほどの info で、`ja-textlint` の rc を変えず、hook の `jw_rules` にも入っていない。12 件を抜き出して読むと、外してよい読点と残す読点が混ざっていた |

## 本家の規範の取捨 (`SKILL.md`・`references/` の v3.1.0 → v3.6.0)

| 本家の差分 | 扱い |
|---|---|
| 主語と述語の間に別の主語のある節を挟まない | 規範 1 に足した |
| 短い主題・主語・目的語のすぐ後の読点を外す・残す読点の一覧 | 規範 4 に足した (v3.1.0 の本家にもあったが、種類を指定しないと lint が候補を出さなかったので 1080 では見送っていた形。今は候補が出る) |
| 型 4 の「段」「門」 | 規範 3 の直訳語の例に足した |
| 「多岐にわたる」「求められている」 | 規範 7 に足した |
| スライドの見出しの読点・`slide_comma` | 足さない。dotfiles はスライドの原稿を書かない。種類 `slides` を指定すれば lint は出す |
| 紹介記事の勢いの語 (大幅・劇的・心より など) | 足さない。`diff` の一覧 (`lists/intensifiers.txt`) に入り、手直しで足した強さは `ja-writing diff` が出す。「原文に無い強さの語は足さない」は規範 7 にある |
| 一人称の主語を補う位置・check の `--no-record` の手順・規則の説明の更新 | 足さない。推敲の全手順は取り込んでいない (1080 の判断のまま) |
| 否定と肯定を 2 文に分けた形の例外 | 規範 8 に既にある |

## 関連ファイル

- `src/ja-writing/` (実装・記録・README)、`bin/ja-textlint`、`_claude/hooks/ja-textlint-on-edit.sh`、`_claude/skills/ja-writing/`
- 前回の経緯: epic 1072 (`issues/epic/1072/done/`)。1078 が dotfiles への組み込み、1079 が所要の改善、1080 が規範の取捨
