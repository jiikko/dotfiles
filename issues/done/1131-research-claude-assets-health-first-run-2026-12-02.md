# 1131 (research): claude-assets-health を dotfiles に初めて回した結果 (2026-12-02)

起票日: 2026-12-02

## 概要

skill `claude-assets-health` を 9666d8768 に対して全観点 (古い記述・矛盾・モデル・発火) で回した。
次の run が同じ候補を再び出したときに、ここの却下の理由を読んで重複判定する。

## 件数

| 観点 | 直した | 聞く (ユーザーの判断待ち) | 却下・記録 |
|---|---|---|---|
| 古い記述 | 3 (audit の「まだ実走していない」・claude-assets-review の「hook 15 本」・style-review と forge の「Task ツール」) | 1 (`paths:` の発火を 2.1.334 で測り直すか) | 5 |
| 矛盾 | 10 (下の commit) | 5 | 8 |
| モデル | 0 | 1 (強調・確認を重ねる指示の削減。多くのファイルにまたがる) | 3 |
| 発火 | 0 | 0 | 3 |

直した commit:
- docs(rules,skills): claude-assets-health の点検で裏の取れた古い記述・矛盾を直す (13 件)
- docs(skills): forge の補助ファイルの「Task ツール」を Agent ツールに直す
- docs(rules,skills): claude-assets-health の修正への反証レビュー (opus) の指摘 8 件を直す

サブエージェントの未読: 古い記述の skill の組で liquid-glass・zundamon-kaisetsu・codex-drive の一部が未精読 (矛盾の組では全部読んだ)。
モデルの観点は skill の本文を読まず、語の grep だけ。

## 聞く (ユーザーの判断待ち)

1. `paths:` の発火の実測が 2.1.314 (dotfiles CLAUDE.md・claude-md-compact)。今は 2.1.334。`paths-probe.sh` で測り直すか
2. mutation-verify-new-tests (red を確認してから commit) と no-ios-simulator-verification (テストは実行しない): iOS の回帰テストで両方が発動する
3. perf-claims-need-measurement (別の時間帯の run どうしで比べない) と bench-watch-after-push (直近 5 run のプールと比べた表を報告)
4. comment-no-restate-enforced (テストで表せないかを先に問う。2026-12-02) と zsh-hook-return-via-reply (REPLY の契約を直上のコメントに 1 行)
5. cross-review・refresh-on-session・issue-sync・audit・rule-harvest の並行起動の文と、memory の「サブエージェントは 1 体ずつ直列」
6. ja-writing (「変異」を使わない) と mutation-verify (commit message に「どの変異で red を確認したか」)
7. 強調の密度 (rule 全体で 🚨 146・強い語 163・太字 2241) と確認を重ねる指示 (G6 の候補 8 件) を、公式の推奨 (強い語を和らげる・Opus 5 で over-verification の指示を外す) に沿って減らすか。overtrigger を実際に起こしているかは測っていない

## 聞いた 7 件の決定 (ユーザー決定 2026-12-03)

1. 測り直す → 2.1.334 で `paths-probe.sh` を回した (2026-12-03): none は NONE、read・write・edit はどれも読み込まれた。dotfiles CLAUDE.md と claude-md-compact の記述に 2.1.334 を足した
2. iOS は委ねる → no-ios-simulator-verification に「壊して red を見る手順も提示して委ね、commit message に未確認と書く」を足した
3. 役割を書き分ける → bench-watch-after-push に「プールとの比較は傾向の合図。採否は perf-claims の同じ条件の A/B で決める」を足した
4. コメントを残す → zsh-hook-return-via-reply に「テストがあっても直上のコメントは残す (comment-no-restate-enforced の例外)」を足した
5. memory を優先し、skill は直さない → 実行するときは memory の直列に従う。skill の並行の文は、他の repo・他の人でも使う手順なので残す (再提起するなら、skill を直す理由を添える)
6. commit・issue・rule・skill の中では「変異」を使ってよい → ja-writing に例外を足した (ja-textlint の `ja-ai-vocabulary` は warning のまま。commit message は textlint を通らない)
7. 別の issue にする → 1143 に起票した

## scan.py への反証レビュー (opus、2026-12-03) の結果

指摘 4 件: 直した 2 件 / 記録 2 件。
- P2-1 (直した): 別の repo の名前の後 12 字以内にある dotfiles のパス (`obaket の \`~/dotfiles/bin/x\``・「SnapTrim、\`bin/x\`」・`[obaket の手順](docs/x.md)`) も隠れた。
  `~/dotfiles/`・`~/.claude/`・`_claude/` で始まるパスには文脈の判定を当てず、名前とパスのあいだを句読点・リンクの閉じで切った。リンクの位置はリンク先の先頭にした
- P3-3 (直した): テストが見ていない退行 (窓を広げる・パスの先頭の判定を外す・本文の disable-model-invocation で外す)。fixture にケースを足し、壊す変更 5 本で red を確認した
- P2/P3-2 (記録): disable-model-invocation の skill (audit・all-audit-on-diy) も、キーワード表から SKILL.md を読ませる経路では重なる。発火語の重なりには数えず、SKILL.md に「キーワード表の照合で見る」と書いた
- P3-4 (記録。変更の前からある): 「pro-con の issue 1023」「obaket の dogfood (issue 1023)」の issue の番号は、pro-con と別の repo を題材にした dotfiles の issue でも隠れる。
  issue の番号は文脈だけで repo を決められない (dotfiles の issues/ に pro-con の issue が 144 本ある)。誤って出すより隠す方を選んだまま。再提起するなら、隠れた欠番の実例を添える
- 本物の dotfiles では、外した参照のうち dotfiles の中で解決するものは 0 件 (反証レビューが worktree と本体で列挙)。修正の後も候補は 58 件のまま

## 却下・記録 (再提起するなら、ここに書いた理由を崩す実測を添える)

- bin/mutate・bin/wt が dotfiles に無い: 本文が「その repo に在れば」と別の repo を条件つきで名指ししている
- tmux-probe の後片付けが kill_socket.sh の名前由来の経路を書かない: 規範 (自分の名前・控えたパスだけ消す) と食い違わない簡略
- scan.py の参照の候補 61 件のうち残りは、別の repo (ThumbnailThumb の bin/tt-crash-log・my-products の apps/)・例のパス (`Sources/...`・`docs/CLAUDE.md`)・skill が書き出すファイル名 (friction.md・glossary.md)
- verify-execution (出力を grep で削って読まない) と checklist・worktree-per-session・bench-watch の grep / head: ファイルに落とした後の値の抽出で、合否の判定を削っていない
- 並行作業者の節 (global) と worktree-per-session: 許可と義務で衝突しない / 本体の pull はスクリプトが中で同じ pull を打つ / 反証の観点の ③ は「のように」の例示
- ios-app-developer・watchos-expert の `rm -rf DerivedData/PROJECT-*` と cleanup-tmp-dir の「手で消さない」: 前者はやり直しを望むビルドの直し、後者は掃除
- watchos-expert の Simulator の手順と no-ios-simulator-verification: skill は手段、自発的に動かすかは rule が決める
- refresh-on-session の「commit しない」・branch 単位の作業 dir・review-loop のブランチ削除・Explore の使い方の差: 各 skill が意図を書いている / skill の起動の指示の範囲
- codex-lead の「迷ったら codex に通す」・subagent-model-tiering の「迷ったら sonnet」・git stash に理由が無い: memory の codex の決定で上書き / 検閲つき / ユーザーの規則
- 発火の重なり audit ⊂ all-audit-on-diy: 両方 disable-model-invocation (自動では発火しない)。dupscan ⊂ dupscan-dogfood: dogfood の description が使い分けを書く
- 記録: CLAUDE.md「調査記録は docs/」と move-report「レポート本体を docs/ に commit しない」の境界は曖昧 / style-review の Lighthouse の URL は旧形式の可能性 (未検証) /
  決まった時点の手順を文だけで守らせているもの (pathspec なしの commit・~/dotfiles 直下の編集・submodule の dirty・bench・skill-eval) は hook の候補 /
  _claude/CLAUDE.md 213 行 (公式の目安 200)・liquid-glass 880 行・zundamon-kaisetsu 517 行 (目安 500) / eval の無い skill 11 本

## scan.py への改善の候補 (別の commit)

- disable-model-invocation の skill を発火語の重なりから外す
- 毎回出る別の repo の参照 (ThumbnailThumb・my-products・VLCMultiVideoPlayer) を EXTERNAL_REPO に足す

## 進捗

- [x] 直す 13 件 + 取り残し 1 件 + 反証レビューの指摘 8 件 (上の commit)
- [x] 聞く 7 件の判断 (上の「聞いた 7 件の決定」。docs(rules,skills): 1131 で聞いた矛盾の決定を rule と skill に書く)
- [x] scan.py への反証レビューの指摘 (fix(claude-assets-health): 別の repo の名前の近くにある dotfiles のパスを隠さない)
- [x] scan.py への改善の候補 2 件 (fix(skills): claude-assets-health の scan.py で、別の repo の参照と disable-model-invocation の skill を候補から外す):
  直前に別の repo の名前がある参照と、その名前で始まるパスを、issue の番号と同じくパスでも外す (ThumbnailThumb・VLCMultiVideoPlayer を名前の一覧に足した)。
  発火語の重なりから disable-model-invocation: true の skill を外す。dotfiles で 2026-12-03 に回して、参照の候補 65 → 58 件・発火語の重なり 6 → 3 件
  (消えたのは却下済みの bin/mutate・bin/wt・bin/tt-crash-log 2 件・VLCMultiVideoPlayer/ 2 件・apps/vlc-multi-video-player と、audit ⊂ all-audit-on-diy の 3 件)
- [x] Step 6 の claude-md-compact (2026-12-02): mutation-verify の rule から、ハーネスを書くときだけ要る 3 項目 (guard・判定式・サマリ行) を checklist の「ハーネスを書くとき」へ移した。
  global 層 110687 → 110315 字 (残り 685 字。目安の 2,000 字には届かない)。はじめ 6 項目を移したが、反証レビュー (opus) で
  クリーンビルド・実行件数・timeout は mutate-verify が守らないと分かり rule に戻した。残りを増やすには「スキルファイル参照」の表 (issue 414 で残すと決めた) か規範そのものを動かす必要がある

## 追記: 2026-12-23 の再点検 (rule と CLAUDE.md だけ)

fable のサブエージェント 1 体が、CLAUDE.md 2 本と rule を全部読んだ (skill・agent・hook が注入する文は対象外)。
候補 11 件のうち 8 件を直し、3 件はユーザーに聞く。`claude -p` を起こす手順と `paths:` の発火は測り直していない。

直した 8 件:

- `verify-execution`: 狭い範囲の検査の後は CI を待て、という項が、CI の確認を後回しにしてよい dotfiles の決定と逆だった (`make test` が差の分だけになって、いつも当てはまるようになった)
- `_claude/CLAUDE.md`: 本体を `pull --rebase` で追い付かせる記述。1216 の実測で、別の fetch と重なると止まる。
  上の「却下・記録」の「本体の pull はスクリプトが中で同じ pull を打つ」は、スクリプトが fetch と rebase に分かれたので成り立たない
- `_claude/CLAUDE.md`: worktree を消す前の確認が `&&` だけだった。push は rc=0 で空振りすることがある
- `_claude/CLAUDE.md`: Swift のファイルで読み込まれる rule の一覧に `swiftui-observe-collection-per-element.md` が無かった
- `tmux-probe`: kill-server は対話 TTY でも `bin/tmux` が拒否する
- `bench-watch`: 「min-of-3」は今の回数と違う
- `commit-with-pathspec`: 「下の節」が指す規範は上にある
- `move-report-conclusions`: `tmp/` はセッションの終わりには消えない

聞いた 3 件 (答え 2026-12-23: 返事を待たずに編集を進める / typo・リンクだけの直しは整合チェックの対象外。`git stash` の項は未決): `git stash` の代わりに勧める「別ブランチにコミット」と、無断のブランチ作成の禁止 / CLAUDE.md を作るかの問いで、返事を待つか / skill の整合チェック 3 回に、typo だけの直しを含めるか

却下 (再提起するなら、理由を崩す実測を添える):

- Stop hook `ci-pushed-tip-check` が赤で止めるのは「CI の赤で止める仕組みは作らない」と逆: 後のユーザー決定 (2026-12-04) が hook の冒頭にある
- `escalate-to-forge` の「必ず forge」と 5h 枠の警告での確認: 聞いてから起こす順で両立する
- root の CLAUDE.md の「`やること` 系は 5 ファイル」: 日付つきの測定値
- 参照の候補 14 件: 例のパス・別の repo・実在するもの
