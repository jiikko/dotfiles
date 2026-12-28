---
name: claude-md-cleanup
version: 0.6.0
description: CLAUDE.md・rule・skill を片付ける 4 つの skill (claude-md-refresh・claude-assets-health・claude-md-compact・claude-assets-review) の入り口。今の字数を見せ、やること・対象・変えてよい範囲をフォームで選ばせてから、選ばれた skill を決まった順に呼ぶ。「/claude-md-cleanup」で発火。
disable-model-invocation: true
---

# claude-md-cleanup

どの skill を使うかを選ばせて、順に呼ぶだけの入り口。点検・書き換え・照合の手順は呼び先の SKILL.md が正本で、ここへ写さない。
ここに書くのは、選ばれた組み合わせごとに「どう呼ぶか」と「どこで止めるか」だけ。

- **今の repo**: cwd の repo の CLAUDE.md・README・`.claude/` (rule と skill)
- **個人用**: `~/dotfiles/_claude/` の CLAUDE.md・rule・skill (`~/.claude/` の実体)。dotfiles のほかの文書は含まない
- cwd が dotfiles なら、対象は dotfiles の全体 (上の 2 つの両方) に決まる

## 1. 測って見せる

`claude-md-compact` の Step 1 の集合と数え方で、今の repo と個人用の、毎回読み込まれる字数を測り、2〜3 行で見せる。
個人用の字数と上限は `~/dotfiles/scripts/check_instruction_budget.sh` が出す。
対象になりうる文書のうち git 管理外のものがあれば、その一覧も見せる。この時点では何も変えない。
数えるのは、repo の root で打った `git ls-files -o --exclude-standard` に出るもの (ignore されたファイルは入れない。例外は毎回読まれる `CLAUDE.local.md`) で、次の 2 つに分ける。

- **指示として読まれるもの**: 上で測った集合に入るもの・`.claude/` の rule (`paths:` 付きも)・skill。対象から外さない
- **それ以外の管理外の CLAUDE.md・README**: 作業の記録に付けた README が多く混ざる。repo 直下の dir ごとに本数を数え (直下に置かれたファイルは「直下」として 1 つに数える)、2 で入れるかを聞く (`claude-md-refresh` の Step 1 の除外を当てた後の本数にする)

## 2. フォームで聞く

AskUserQuestion を 1 回だけ呼び、次の問いを一緒に聞く (3 問。「管理外の文書」は当てはまるときだけ足す)。引数に選択肢と同じ語があれば、その問いは省く。
**変えてよい範囲**は、選択肢の語がそのまま引数に無ければ必ず聞く (「全部きれいにして」を許可と読まない)。やることが 1 つも選ばれなければ、何も呼ばずに終える。
AskUserQuestion が使えないときは、同じ問いを選択肢ごと文で出して止まる。

**やること** (`multiSelect: true`)

| 選択肢 | 説明に書くこと |
|---|---|
| 古い記述を直す | 消えたパス・コマンドなど、実物とずれた記述を直す |
| 矛盾を直す | rule や skill どうしの食い違い・最新モデルに合わない書き方を直す。今の repo を選ぶと、個人用の rule との食い違いも見る |
| 縮める | 決まりを残したまま、毎回読み込まれる字数を減らす |
| 改善案を出す | hook や設定も含めて公式ドキュメントと照らす。提案だけで、何も直さない |

**やること**の問いの文に、時間の目安を書く: 4 つ全部を両方の対象で、候補を出すだけで回すと 1 時間以上かかり、5 時間枠を 16 ポイントほど使った (2026-12-28 に 1 回だけ測った値)。
書き換えまで行う場合と、一部だけ選んだ場合は未計測。5 時間枠の残りが少なければ、それも添える (`ratelimit`)。

**対象**: 今の repo / 個人用 / 両方。cwd が dotfiles なら聞かない。

**管理外の文書** (今の repo に、1 の「それ以外の管理外の CLAUDE.md・README」が 1 本以上あるときだけ。使うのは「古い記述を直す」だけだと説明に書く): 入れない / `<本数が最も多い dir>` の下だけ外す / 全部入れる。
選択肢には CLAUDE.md と README の本数を分けて書く。引数で「古い記述を直す」か「今の repo」が外れているときと、cwd が dotfiles のときは聞かない。1 つの dir にしか無ければ、2 つ目の選択肢は出さない。引数で省けるのは、選択肢の語がそのままあるときだけ。

**変えてよい範囲**: git 管理下も変えてよい / git 管理外だけ / 候補を出すだけ。
「git 管理外だけ」の説明には、個人用と dotfiles では候補を出すだけになることを書く。

## 3. 順に呼ぶ

選ばれたものだけを、**古い記述 → 矛盾 → 縮める → 改善案** の順に Skill ツールで 1 つずつ呼ぶ。前の skill が終わってから次を呼ぶ。
先に縮めると、後で消す文まで整理することになる。改善案は片付いた後の状態に対して出す。

対象が「両方」なら、次の表の 2 つの列を別々に呼ぶ。

個人用の列は、根 `$D` を決めてから行う。書き換えるなら、先に作った dotfiles の worktree の絶対パス、候補を出すだけなら `~/dotfiles`。
書き換えるときに本体の checkout を読むと、直す前の状態を測る・評価することになる。

- **cwd は Skill の呼び出しでも次の Bash でも引き継がれない**。呼び先には「対象の repo は `$D`」と条件に書き、個人用の列のコマンドは毎回 `cd "$D" && …` で始める
- `scan.py` が「配置: _claude/ の無い repo」と出したら、個人用ではなく今の repo を見ている。止めて `--root` を直す
- 測り直しは `$D/scripts/check_instruction_budget.sh` で行う

| やること | 今の repo | 個人用 |
|---|---|---|
| 古い記述 | `claude-md-refresh` (引数なし) と `claude-assets-health 古い記述` (refresh は rule と skill を見ない) | `claude-md-refresh _claude` と `claude-assets-health 古い記述` (どちらも `$D` で) |
| 矛盾 | `claude-assets-health 矛盾 モデル 発火` | `claude-assets-health 矛盾 モデル 発火` (`$D` で) |
| 縮める | `claude-md-compact` に、1 で測った集合のうち今の repo のもの (`CLAUDE.local.md` も) を渡す | `claude-md-compact $D/_claude/CLAUDE.md $D/_claude/rules` |
| 改善案 | `claude-assets-review <repo の .claude の絶対パス>` (`.claude/` が無ければ呼ばない) | `claude-assets-review $D/_claude` |

- 「古い記述」と「矛盾」を両方選んだら、`claude-assets-health` は列ごとに 1 回だけ、観点なしで呼ぶ
- 対象が「両方」なら、`claude-assets-health` は個人用を先に呼ぶ。今の repo の番では、突き合わせる個人用の文を、直した後の `$D/_claude/` から読ませる (`scan.py --personal "$D"`)
- 今の repo だけが対象でも、層をまたぐ矛盾で個人用の文を直すことになったら、個人用を書き換えるときと同じ扱い (dotfiles の worktree・下の範囲の答え) にする
- cwd が dotfiles なら 2 つの列は重なるので、`claude-md-refresh` は引数なしの 1 回、`claude-assets-health` も 1 回、「縮める」と「改善案」は両方の列を行う
- 答えの組み合わせで呼ぶものが無くなった項目は、始める前に一言伝える
- 呼び先が別の skill を起動しようとしても、起動させない (`claude-assets-health` の Step 6)。選ばれているものはこの順番で 1 回だけ呼び、選ばれていないものは報告で勧める

### 変えてよい範囲ごとの止め方

呼ぶ前に、答えを条件として書く。呼び先の手順と食い違うときは、この答えが優先する。

- **候補を出すだけ**: 書き換え・commit・issue の起票をしない。次の所で止め、候補の一覧を返す
  - `claude-md-refresh`: Step 2 の照合まで
  - `claude-assets-health`: Step 3 の区分けまで。「聞く」に分けたものは聞かずに並べる
  - `claude-md-compact`: Step 3 の分類まで (どの段落をどこへ動かすかと、減る字数の見込み)
  - `claude-assets-review`: Step 4 の報告まで
- **git 管理外だけ**: 書き換えるのは 1 で挙げた管理外のファイルと、移し先として新しく作るファイルに限る。git 管理下のファイルは候補を出すだけと同じに扱う。
  個人用と、cwd が dotfiles のときの全体は、管理外のファイルが在っても書き換えない (ほかのセッションの作業中のファイルでありうる)
- **git 管理下も変えてよい**: 管理外のファイルも含めて直す

「管理外の文書」で入れないと答えたものは、どの範囲でも対象にしない。

どちらを直すかを聞くときは、この答えで書き換えられない側を直す選択肢を出さない。両方とも書き換えられない組は、聞かずに候補として並べる。

書き換えてから届けるまでの扱いは、置き場で決まる (2026-12-28 ユーザー指示)。呼び先や repo の規約が別の流れを定めていても、次のとおりにする。

- **今の repo** (dotfiles 以外): 範囲の答えが何であっても、書き換える前に、直す内容 (ファイルごとの前と後) を見せて確認を取る。確認は skill ごとに 1 回にまとめる。commit も push もせず、差分を残す
- **dotfiles**: 確認を取らずに worktree で commit し、全部の skill が終わったら検査を通して `bin/land` で push まで届ける。範囲の答えが「候補を出すだけ」「git 管理外だけ」なら、書き換えないので commit もしない
- issue の起票は、全部の skill が終わった後に、対象を並べて 1 回で聞く

### commit しない repo での比べ方

`claude-md-compact` の `fidelity.py` も、`claude-assets-health` と `claude-md-compact` の反証レビュー (どちらも Step 5) も、commit 済みの内容との差を見る。
commit しない repo では差が空になり、何も見ないまま「問題なし」になるので、一時の repo で比べる。

1. 書き換える skill を呼ぶ前に、`skill-tmpdir claude-md-cleanup` の dir に作った一時の repo へ、対象と移し先の今の中身を**全部**、同じパスで commit する。
   移し先を入れ忘れると、移し先に元から在った記述が「移した記述」と数えられ、消えた決まりを見逃す
2. 直した後に、同じファイルと新しく作った移し先を写し、`fidelity.py` はその repo で `--base HEAD` で回す。その後に commit し、レビューにはその repo のパスと `HEAD~1..HEAD` を渡す
3. レビューに渡す前に、差が空でないことを確かめる
4. 一時の repo の場所を、書き換える前の控えとして報告に書く (管理外のファイルは git で戻せないため)

`claude-md-refresh` の Step 1 は管理下の文書しか列挙しない。管理外の CLAUDE.md・README は、1 の「指示として読まれるもの」のうちの CLAUDE.md・CLAUDE.local.md・README と、2 の「管理外の文書」で入れると答えたものだけを足す。足した一覧を先に見せる。

## 4. まとめて報告する

- 1 と同じ方法で測り直し、今の repo と個人用に分けて前と後の字数を並べる
- skill ごとに、直したもの・候補のまま残したもの・呼ばなかった理由を 1〜3 行で書く
- 反映の時期を書く (次のセッションから。個人用は、dotfiles の本体の checkout に取り込んだ後)
