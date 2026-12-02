# 1131 (research): claude-assets-health を dotfiles に初めて回した結果 (2026-12-02)

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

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
- [ ] 聞く 7 件の判断
- [x] scan.py への改善の候補 2 件 (fix(skills): claude-assets-health の scan.py で、別の repo の参照と disable-model-invocation の skill を候補から外す):
  直前に別の repo の名前がある参照と、その名前で始まるパスを、issue の番号と同じくパスでも外す (ThumbnailThumb・VLCMultiVideoPlayer を名前の一覧に足した)。
  発火語の重なりから disable-model-invocation: true の skill を外す。dotfiles で 2026-12-03 に回して、参照の候補 65 → 58 件・発火語の重なり 6 → 3 件
  (消えたのは却下済みの bin/mutate・bin/wt・bin/tt-crash-log 2 件・VLCMultiVideoPlayer/ 2 件・apps/vlc-multi-video-player と、audit ⊂ all-audit-on-diy の 3 件)
- [x] Step 6 の claude-md-compact (2026-12-02): mutation-verify の rule から、ハーネスを書くときだけ要る 3 項目 (guard・判定式・サマリ行) を checklist の「ハーネスを書くとき」へ移した。
  global 層 110687 → 110315 字 (残り 685 字。目安の 2,000 字には届かない)。はじめ 6 項目を移したが、反証レビュー (opus) で
  クリーンビルド・実行件数・timeout は mutate-verify が守らないと分かり rule に戻した。残りを増やすには「スキルファイル参照」の表 (issue 414 で残すと決めた) か規範そのものを動かす必要がある
