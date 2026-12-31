---
name: issue-sync
version: 4.0.0
description: Open Issues のうち実は完了済みのものを検出し、done/ への移動 (readme に一覧テーブルを持つ repo ではその更新も) を行う。再開条件が満たされた pending / waiting の issue も報告する。「issueを整理して」「issue-sync」「完了issueを片付けて」「done漏れを直して」で発火。引数 all で、絞り込みをせずに全件をコードと突き合わせる。
---

# Issue Sync

open の issue から、もう完了しているものを見つけて `done/` へ移す。完了の候補を本文と commit の履歴で絞り、候補だけをコードと突き合わせる。

**前提**: `issues/` + `issues/done/` で運用する repo (ディレクトリ名が `issue/` なら読み替える)。global の `issues/done/` が無ければ、
その旨を報告して終了する (`issue_done.sh` は無ければ作ってしまうので、呼ぶ前に確かめる)。group の `issues/epic/<name>/done/` は無ければ作ってよい。

**状態の正本はファイルの置き場所**。readme の一覧テーブルは、持つ repo と持たない repo がある派生物で、起点にしない。

| 置き場所 | 状態 | この skill での扱い |
|---|---|---|
| `issues/` 直下・`epic/<name>/` | open | Phase B で判定する |
| `next/`・`epic/<name>/next/` | 作業中 (claim)。`../NNN-x.md` への symlink で、実体は 1 つ上にある (旧運用では実ファイルのこともある) | 判定はするが、完了していても移さずに報告する |
| `pending/`・`epic/<name>/pending/` | 着手保留 | 再開条件を見る |
| `waiting/` | 外部の事象待ち | 待っている事象が起きたかを見る |
| `done/`・`epic/<name>/done/` | 完了 | 対象外 |
| `epic/` 直下の md・`epic/<name>/` の下の上に無い名前 (`closed/`・`waiting/` など) | 置き場所の誤り | 報告に「迷子」として出し、判定は open と同じにする |
| `issues/` 直下の、上に無い名前 | repo ごとに違う | `closed/` `completed/` `resolved/` は完了、`hold/` `on-hold/` は保留。それ以外 (製品別・時期別の分類など) は `issues/README.md` で意味を確かめ、書いていなければ open として読む |

## Step 1: 対象を列挙する

`git fetch` し、`origin/HEAD` より遅れていれば、その repo の手順で追い付かせてから読む。
作業ブランチにいる checkout・変更のある checkout は動かさず、`origin/HEAD` との差の commit 数を報告に書く。
読み始める前に `git rev-parse HEAD` を控える (**判定に使った commit**。Step 7 で、判定の後の変化を見る起点にする)。

**issues/ を git で管理しない repo がある**。`git ls-files -- issues | head -1` が空なら管理外で、次のように変える (`issues/README.md` も読む):

- claim は手元の `next/` だけを見る。判定に使った commit の代わりに、読み始めた時刻を控える
- Step 7 は、管理外のときの手順で行う。**`git add` しない** (手元だけのメモを repo へ出してしまう)

```sh
# 起点には repo の issue dir を全部並べる (obaket は `issues macOS/issues`)。
# 🚨 `issues/*.md` の glob にしない (zsh は 0 件だとコマンドごと失敗する)。`-path issues/done` にもしない (起点の書き方が違うと一致せず、done の全件が open に混ざる)
find issues -name done -prune -o -type f -name '*.md' -print | grep -E '/[0-9]{3,}-[^/]*$' | sort

# claim は origin の分も見る (他のマシンの claim は fetch しないと見えない)。ここと Step 4 の `issues` も、issue dir が複数なら全部並べる
{ find issues -path '*/next/*' -name '*.md'; git ls-tree -r --name-only origin/HEAD -- issues | grep '/next/.*\.md$'; } | sort -u
```

README が issue ではないと書いている dir (`logs/` など) と、1 つの issue の資料を集めた dir の中、直下の `closed/` など完了を意味する dir は除く (Step 2 でも同じ)。

種類によって判定のしかたが違う。human・retro・epic の親はここの条件だけで決め、Step 4 へ送らない:

- **`NNN-human-*.md`**: 人がやるまで open が正しい。Step 2 の期限の報告だけを行い、完了の判定をしない
- **`NNN-retro-*.md`**: コードとは突き合わせない。本文の残課題が全部決着 (issue 化・rule 化・却下) していれば完了、残っていれば件数を報告する。
  規範は `~/dotfiles/_claude/issue-rules.d/retro-issue.md`
- **epic の親 issue** (group 名と同じ番号): 子が全部 `done/` にあり (今回移す子は done に数える)、親の本文にも残りが無ければ完了。**今回移すはずの子が 1 件でも外れたら (選ばれない・判定の後に変わった・移動に失敗した)、親も移さない**。pending / waiting の子が残っていれば完了ではない
- それ以外は Phase B で判定する

## Step 2: 期限を点検する

本文の行頭の `期限: YYYY-MM-DD` を拾い、**期限切れと 3 日以内のものを、出力の冒頭で報告する**。0 件なら「期限切れなし」と書く。

```sh
find issues -name done -prune -o -type f -name '*.md' -print0 | xargs -0 grep -HE -m1 '^期限[:：]'
# 期限を読めない human issue (期限が無い・箇条書き・太字)。1 件でも出たら、本文を開いて報告する
find issues -name done -prune -o -type f -name '*-human-*.md' -print0 | xargs -0 grep -LE '^期限[:：][[:space:]]*[0-9]{4}-[0-9]{2}-[0-9]{2}'
```

## Step 3: Phase A — readme の一覧テーブルとの照合

readme に issue の一覧テーブルがある repo だけで行う。無ければ「テーブルが無いため Phase A は該当なし」と報告する。
「優先度の高いもの」のような抜粋のテーブルでは、記載漏れを数えない。Step 1 の列挙と `done/` の実体を正として、次を探す:

- 更新漏れ: テーブルでは open だが、実体は `done/` にある
- 逆向きの更新漏れ: テーブルでは完了だが、実体は open の置き場所にある (開き直した issue)
- 記載漏れ: 実体は open の置き場所にあるが、テーブルに無い
- 参照切れ: テーブルにあるが、実体がどこにも無い

## Step 4: Phase B — 完了しているかを判定する

🚨 Phase A だけで終えない。「ファイルは open のまま、中身は済んでいる」issue を見つけるのは Phase B だけ。

### 1 段目: 本文と commit の履歴で候補を絞る

本文の冒頭・進捗・受け入れ条件・残りと、issues/ の外を変えた commit の件名を読む。履歴は 1 回だけ取り、番号ごとに `git log` を回さない:

```sh
skill-tmpdir issue-sync   # 作業 dir を作ってパスを出す (dotfiles の無いマシンでは mktemp -d)。下の <作業 dir> に使う
git log --format='%h %ad %s' --date=short -- . ':(exclude)issues' > <作業 dir>/log.txt
# 番号 123 の commit。021 のような番号は、先頭の 0 を落として 21 と書く (2 桁以下は日付に多く当たる)。日付や件数に当たることもあるので件名を読む (英小文字の隣を外すのは、hash の中の数字に当てないため)。
# 🚨 `/usr/bin/grep` と書く。Claude Code の Bash の `grep` は別の実装に差し替えられていて、この種の式では在る番号の多くに 0 件を返す (2.1.358 で確認)
/usr/bin/grep -E '[^0-9a-z]0*123([^0-9a-z]|$)' <作業 dir>/log.txt
```

次のどれかに当たれば候補にする。迷ったら候補に入れる (落とすとコードを見ないまま終わる):

- チェックボックスが全部 `[x]`
- 本文が「実装した」「済んだ」と書いているか、残りを別の issue に渡している
- 調査・設計の issue で、結論が本文にある
- 「対応しない」と決めた記録が本文にある
- 番号の付いた commit があり、本文の進捗がそれより古い
- pending / waiting で、再開条件か待っている事象が満たされている。**条件は全件で読み、今の値を 1 つずつ確かめる** (日付・依存先の新しいバージョン・マシン・動いている process)。本文を読んだだけでは、外で起きたことが条件のものを落とす

引数が `all` なら絞り込まず、Phase B の対象を全部 2 段目へ送る。`all` でないときは、**絞り込みで外した件数と「コードとは突き合わせていない」ことを報告に書く**。
本文にも commit の件名にも痕跡の無い完了は、1 段目では見つからない。

### 2 段目: 候補をコードと突き合わせる

候補ごとに、本文を最後まで読み、要求の鍵になる名前 (型・関数・コマンド・UI の部品) をコードとテストで探し、チェックリストの各項目を確かめる。
候補が 5 件以上なら、数件ずつサブエージェント (general-purpose・sonnet・読み取りのみ) に分ける。抜粋だけを読む Explore は、本文の後ろにある残りを見落とすので使わない。
issue ごとに「判定・根拠のファイルとシンボル・本文に残っている項目」を返させる。

| 判定 | 条件 |
|---|---|
| ✅ DONE | 要求がコードにある (調査・設計の issue なら結論が、「対応しない」と決めた issue ならその決定と理由が、本文にある)。**かつ、本文に残りが無い** |
| ❓ PARTIAL | open で、一部か全部が実装済み。残り (観測待ち・人の確認を含む) がある |
| 🔴 NOT DONE | open で、未実装 |
| ▶ 再開できる | pending / waiting で、残りがあり、再開条件か待っている事象が満たされた |
| 保留のまま | pending / waiting で、残りがあり、条件がまだ満たされていない (一部が実装済みでもここ) |

- 「残り」には未実装の項目のほか、観測待ち・人の確認・実データでの試用・期日を決めた判断を含める。別の issue が引き受けた項目は残りに数えない (引き受けた issue の実在を確かめる)
- チェックボックスが全部 `[x]` でも、それだけで DONE にしない。残りが本文の別の場所に書かれていることがある
- 確信が持てなければ DONE にしない
- 根拠のコードは `origin/HEAD` に在ることを確かめる (`git grep <名前> origin/HEAD`)。作業ブランチや未 commit の変更にしか無ければ PARTIAL (残り: merge)
- **DONE と「再開できる」は、報告する前に自分で根拠を開いて確かめる**。サブエージェントの判定をそのまま載せない

## Step 5: 報告する

完了が 0 件でも、全部の欄を出す (該当が無い欄は「なし」と書く。欄が無いと、点検していないことと区別できない)。

```
## 期限
期限切れ N 件 / 3 日以内 N 件 / 期限を読めない human N 件
| # | タイトル | 期限 | 今の置き場所 |

## 完了している issue: N 件
| # | タイトル | 今の置き場所 | 根拠 (ファイル・シンボル・テスト。残りが無いことの根拠) |

## 完了しているが作業中 (claim) のため移さない issue
## 再開できる pending / waiting
| # | タイトル | 満たされた条件と根拠 |

## PARTIAL
| # | タイトル | 残り |  (残りが少ないものだけ。ほかは番号を並べる)

## NOT DONE / 保留のまま
番号を並べる

## 未決着の retro / 未完了の epic の親 (残っている子) / 迷子
## Phase A: readme のテーブルとの食い違い
## 検証の範囲
判定に使った commit: <sha>
列挙した N 件 = human N / retro N / epic の親 N / コードと突き合わせた N / 絞り込みで外した N (コードは見ていない)
完了 N 件 = retro N / epic の親 N / コードと突き合わせた DONE N (claim 中で移さない分も含む)
コードと突き合わせた N 件 = DONE N / PARTIAL N / NOT DONE N / 再開できる N / 保留のまま N
```

移すものも、直すテーブルも無ければ、ここで終わる。

## Step 6: 確認を取る

AskUserQuestion で、移す issue の番号を並べて「done/ へ移して commit と push まで行うか」を聞く (issues/ が git の管理外なら「done/ へ移すか」だけ)。選択肢は「全部移す」「番号で選ぶ」「移さない」。
readme のテーブルも直すなら、別の質問として聞く。
ユーザーが「完了したものは移して」のように先に指示していれば、移す質問は省く。その指示は commit と push を含むとみなす (repo が push に別の承認を求めているなら、push だけ聞く)。
作業中 (claim) のものは、指示があっても移さない。「再開できる」issue は知らせるだけで、ファイルを動かさない。

## Step 7: 移して届ける

**issues/ が git の管理外なら**、worktree を作らず、その checkout で 2 (ファイルの更新時刻が読み始めた時刻より後かを見る)・3・4・5・8 だけを行い、commit も push もしない。
前後の `git status --short` を比べ、issues/ の外で書き換わった追跡ファイルがあれば報告する (人の作業ブランチに差分が残るため)。
README が移動を手作業と決めていれば、3 の代わりに「手で移すとき」に従い、`git mv` と `git rm` は `mv -n` と `rm` に読み替える (素の `mv` は同名のファイルを上書きし、git からも戻せない)。

1. **もう一度 `git fetch` し、最新の origin から作業する木を用意する**。変更の無い木で行う (`issue_done.sh` は参照元を repo 全体で書き換え、件数しか出さないので、他の変更があると自分の差分を見分けられない)。
   dotfiles では worktree を作る (`.claude/rules/worktree-per-session.md`)。ほかの repo でも、手元に他の変更があれば worktree を使う
2. **判定した後の変化を見る**。その木で Step 1 の claim のコマンドを打ち直し、`git log <判定に使った commit>..HEAD -- <移す issue>` を読む。
   claim されたもの・もう移されたもの・残りが書き足されたものは外して報告する
3. **`~/dotfiles/scripts/issue_done.sh <NNN> [<NNN>...]` を、その木の中から打つ**。移動・claim の目印と担当者バナーの削除・本文のリンクと参照元の張り直しを行い、リンク検査が落ちた issue は元に戻す
   - 先に repo の `issues/README.md` と `bin/issue-done` を見る。別の完了コマンドがあれば、そちらを使う (`ISSUES_DIR` を付けて呼ぶと、`issue_done.sh` は `bin/issue-done` があっても案内せずに移す)
   - `issue/` の repo では、repo の root で `ISSUES_DIR="$PWD/issue"` を付ける
   - 失敗した番号で止まり、後ろの番号は処理しない。前の番号の移動は残る。出力の `✓` の行で、どこまで移ったかを確かめる。
     失敗した番号の理由を控え、**済んだ番号と失敗した番号を外して、残りだけで打ち直す** (済んだ番号を含めると「実体が見つからない」で止まる)。
     出力に「rollback が完全には戻せなかった」とあれば打ち直さず、先に `git status` を見て手で直す。失敗したものは open のまま報告し、移った分は 4 へ進める
   - 1 件も動く前にリンク検査が赤いなら、前からある壊れたリンクが原因。直せるなら別の commit (管理外なら commit せず) で直してから打ち直し、直せなければ何も移さずに報告する
   - epic の親は、子が全部 `✓` になった後に別に打つ
   - `epic/` 直下・`epic/<name>/closed/`・`issues/` 直下の `hold/` や製品別の dir は受け付けない (`epic/<name>/waiting/` は受け付ける)。最初から番号に入れず、下の「手で移すとき」に従う
4. **移った issue だけ、本文に次を書く** (移す前に書くと、道具が失敗したときに open の issue に「完了」が残る)
   - 完了と判断した根拠と日付
   - 本文の「現状は〜」を測り直した値。測れなければ「未実測」と書く
   - その番号を参照している open の issue に「NNN で解消」か「NNN の後も継続」の 1 行

   道具が張り直すのは `](…)` の形のリンクだけなので、issues/ の外を移した issue のファイル名で grep し、裸のパス (`issues/012-….md`) があれば番号の参照に直す。
   直すのは文書とコメントだけで、テストの入力・期待値は触らない
5. readme に一覧テーブルがあれば、該当する行のパスと状態、詳細の節を実体に合わせる。直し方の決まり (片付いたら行を消す、など) が readme にあれば従う。**テーブルの無い repo に一覧を新設しない**
6. `git status --short` で差分を読み、`git diff HEAD --name-only --no-renames` に出たパス (移動の前のパスと、書き換わった参照元を含む) を全部 pathspec に並べて commit する
7. push し、commit が origin に載ったことを確かめる。dotfiles では、本体の checkout から `bin/land <worktree>` を打つ
8. **結果を報告する**: 移した番号と移動先 / 判定の後に変わったので外した番号と理由 / 失敗した番号と理由 / origin に載った commit (管理外なら「commit していない」)

### 手で移すとき (dotfiles の無いマシン・迷子の issue)

3 の代わりに行い、終わったら 4 へ戻る。

1. `next/` の目印が symlink なら `git rm` (未追跡なら `rm`) で消し (実ファイルなら issue の本体なので消さず、2 で移す)、本文の冒頭の担当者バナーも消す
2. 移動先に同名のファイルが無いことを確かめ、`git mv` で移す。ファイル名は変えない。移す先:
   - `issues/epic/<name>/` の下にあるもの (迷子を含む) → `issues/epic/<name>/done/` (無ければ `mkdir -p`)。global へ出すと epic の所属が消える
   - それ以外 (`issues/epic/` 直下の md を含む) → `issues/done/`
3. 本文の相対リンクを、移した後の位置から張り直す
4. repo 全体 (`docs/` などを含む) をファイル名で grep し、この issue を指すリンクを張り直す
5. dotfiles があれば `~/dotfiles/tests/issues/test_issue_links_valid.sh <issues の絶対パス>` を**移す前と後で 1 回ずつ**打ち、切れたリンクが増えていないことを確かめる (前から切れているものがある repo では、後だけを見ても分からない)。無ければ、張り直したリンクの先が在ることを 1 本ずつ確かめる
