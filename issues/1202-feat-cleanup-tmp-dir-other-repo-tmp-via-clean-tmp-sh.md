# 1202 (feat): cleanup-tmp-dir で dotfiles 以外の repo の tmp/ を clean_tmp.sh で片付ける手順を入れる

起票日: 2026-12-22

## 概要

skill `cleanup-tmp-dir` は dotfiles 以外の repo の `tmp/` を「容量を見せるだけ」にしている。2026-12-21 の回で、ユーザーの指示で
`~/src` の下の private の umbrella repo (中に app の repo と worktree を持つ) の `tmp/` も対象にし、dotfiles の `scripts/clean_tmp.sh` を各 repo の root を cwd にして打って片付けた。
手順が skill に無いため手で組み、その集計を読み違えて、候補のある repo を 5 つ承認の質問から落とした。手順を skill に入れる (できれば集計を道具にする)。

出典: 1119 の詳細の 2 (2026-12-02 にユーザーが「作らない。要るようになったら、この節を出典に新しい issue を起こす」と決めた)。
2026-12-22 にユーザーが issue 化を承認した。

## 詳細

### 2026-12-21 の回でしたこと

- umbrella の下の repo と worktree を列挙し、各 root で `DRY_RUN=1 ~/dotfiles/scripts/clean_tmp.sh` を打った (49 の root。
  root の `tmp/` でない `macOS/tmp`・`iOS/tmp`・`node_modules/tmp` は 61 件で、対象外にした)
- `clean_tmp.sh` は root を cwd の `git rev-parse --show-toplevel` で決め (`scripts/clean_tmp.sh` の `root=`)、`<root>/tmp` の実体が root の直下に無ければ止まる。
  dotfiles 専用の前提は無く、`bin/skill-tmpdir` の印 (`.skill-tmpdir`) の dir は session ごとに判定する。つまり他の repo でもそのまま使える
- dry-run で候補のあった repo (30 日より古く、中に 30 日以内の更新と `.git` を持たないエントリ)

  | repo | 候補 | 結果 |
  |---|---|---|
  | macOS アプリ A | 915 件 / 14,839 MB (残す 3) | 承認されて消した |
  | macOS アプリ B | 153 件 / 1,139 MB (残す 2) | 承認されて消した |
  | macOS アプリ C | 37 件 / 266 MB | 質問に出さなかった |
  | Electron アプリ | 57 件 / 174 MB | 質問に出さなかった |
  | macOS アプリ D | 5 件 / 146 MB | 質問に出さなかった |
  | umbrella の root | 58 件 / 98 MB | 質問に出さなかった |
  | GUI の道具 | 1 件 / 9 MB | 質問に出さなかった |

- 🚨 承認の質問には「候補が出たのは 2 つだけで、ほかの repo の tmp/ は 0 件」と書いた。誤りで、下の 5 つ (約 690 MB) を落とした。
  集計 (`summary.txt`。repo ごとの dry-run の最後の行を 1 ファイルに集めたもの) を目で拾ったときの読み落としで、消し過ぎは無い
- 消した中には、issue がパスで指す `tmp/` の下のもの (アプリ A が 34 件・アプリ B が 8 件) もあった。承認の質問に件数を書いて承認を得た。
  skill の手順 5 の `grep -rn 'tmp/' <本体>/issues <本体>/_claude` は dotfiles だけを見る形なので、他の repo では repo ごとに打ち直した

### 1119 の案との違い

1119 の案は tmpclean に「名指しした repo の `tmp/` をゴミ箱へ移す」plan / apply を足すもので、検査点 (`apply.go` の `trashGuard`) と判定の単位
(`tmp/<skill 名>/<session-id>/` の深さ) を決める必要があった。今回の形は既にある `clean_tmp.sh` を使うので、単位の判定は済んでいる。
違いは戻せるかで、`clean_tmp.sh` はゴミ箱を経由せず消す (dotfiles の `tmp/` と同じ扱い)。

## 対応方針

案 (どれにするかはユーザーが決める):

- A. skill の手順だけを足す: 手順 2 で、ユーザーが名指しした dir の下の repo の root ごとに `DRY_RUN=1 <dotfiles>/scripts/clean_tmp.sh` を取り、
  手順 5 で repo ごとの件数・容量・issue が指すパスの件数を表にして承認を取り、手順 6 で取り直してから打つ。`make clean-tmp` は打たない (今の制約のまま)
- B. A の集計を道具にする: 根を受けて repo を列挙し、repo ごとの dry-run を 1 つの表 (repo・候補の件数・容量・残す件数・rc・issue が指す件数) にして出す。
  今回の読み落としは、49 の root の出力を手で集めて読んだところで起きた。表を機械が作れば、候補のある repo の数を落とさない
- C. 1119 の tmpclean の案 (ゴミ箱へ移す)。戻せるが、検査点と単位の設計が要る

どの案でも決めること: 根の範囲 (`~/src` 全体・名指しした dir)、worktree の root の `tmp/` を含めるか (worktree を消せば一緒に消える)、
AskUserQuestion の選択肢が 4 つまでなので repo が多いときの選ばせ方 (2026-12-21 の回は 7 つあった)。

## 反証レビュー (2026-12-22、codex)

- 「`clean_tmp.sh` を他の repo でもそのまま使える」は反証されなかった (helper を `$0` の実体から解決し、継承した git の場所の変数を外してから cwd で root を決める。対象 repo の Makefile・hook には依らない)
- 当日の実測値 (49 の root・候補の件数) は元のログが issue に無いので、レビューでは確かめていない

## 関連ファイル

- `_claude/skills/cleanup-tmp-dir/SKILL.md` (表の `repo-tmp` の行・手順 2・5・6)
- `scripts/clean_tmp.sh`
- `issues/done/1119-feat-tmpclean-scan-failure-other-repo-tmp-and-kept-breakdown.md` の詳細の 2

## 2026-12-23 の回と、入れた手順

ユーザーが名指しした macOS アプリの repo の `tmp/` (8.7 GB) を見た。大きい 2 種類 (Go のビルドキャッシュ 4.4 GB・検証用の動画 3.6 GB) だけを候補として聞き、
残りを外したことを報告に書かなかった。ユーザーは 72 KB の作業 dir を指して「これは消せなかったの？」と聞き、続けて「古いやつ、役目が終わったやつを消して。skill にフィードバックして」と指示した。

- 30 日の日数では 1 エントリしか候補にならない (ほかは全部 9 日以内)。`clean_tmp.sh` の規則 (案 A・B) では、この回の対象は片付かない
- 名前の番号から issue / PR の状態を引き、参照・使用中・差分が入ったか・ほかのセッションの使用を見て分けると、49 エントリ (635 MB) が役目の終わったもの、
  残りは open の issue に関わるもの・道具の置き場・新しいものだった
- 足した手順は skill の「名指しされた repo の tmp/ の分け方」。直下を全部分けて残す理由も見せ、ゴミ箱へ移す
- 整合チェック (codex 3 本。中の整合・外との整合・頭から辿る) の P2 のうち、名指しの repo が複数のときの選択肢・質問の数・dotfiles が名指しされたとき・
  `gh` が cwd の repo を見ること・`issues/` と PR の番号の別・移し先の名前の衝突を直した
  - 却下: 「既知の全 checkout を探す」は、範囲が決まらず走査が終わらない。見た checkout のパスを見せて、漏れをユーザーが指せる形にした。
    「確認を打ち切る条件が無い」は、確かめきれないものを残すと既に決めている。「grader が緩い」は、状態を見ると述べたかだけを見るケースなので直さない
  - 直した差分への 2 周目の却下: 「対象の checkout の未 push の commit も調べる」は、見るのが `tmp/` の中の patch で、commit は repo の `.git` に残り `tmp/` を片付けても消えない
- 同じ日の続き: skill の出力の dir を「道具の置き場」と名前だけで残し、ユーザーに「ここら辺も消せないの？」と聞かれた。中身は終わった回のログだったので、
  出力の dir は中の session や出力ごとに分ける形に条件を直した
- 案 A〜C は多数の repo をまとめて日数で片付ける話として残す (まだ決めていない)

## 進捗

- [x] 名指しされた repo の手順を skill に入れる
- [ ] 多数の repo をまとめて片付ける案 (A〜C) を決める
- [ ] 決めた案で skill (と道具) を直す
