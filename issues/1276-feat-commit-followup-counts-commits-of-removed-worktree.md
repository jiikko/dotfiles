# 1276 (feat): commit-followup-check が、統合で消えた worktree の commit も数える (「検出しないもの」の見直し)

> 🚨 **担当中: kojiM3MBP (glogx)**（2027-01-02〜）

起票日: 2027-01-02

## 概要

Stop hook `commit-followup-check` は、このセッションの commit を見つけて、commit の後の段 (見直し・判定の置き場の振り返り・rule の候補探し。codex が許可されたマシンでは codex-review も) を促す。
worktree で commit し、同じターンの中で `bin/land` が統合して worktree を消すと、その commit を見つけられないことがある。段は促されないまま、ターンが終わる。

見つけられないのは、commit の出力に `[branch sha]` の行が出ていないとき (出力を log に落とした・`-q` を付けた)。
この形は hook の冒頭の「検出しないもの (承知の上)」に書いてある (「reflog ごと消えた worktree で `-q` で打った commit」)。
dotfiles では、worktree で作業して `bin/land` で統合するのが決まった手順で、commit の出力を log に落とす形もよく使う。承知の上で受け入れた形が、普段の手順で起きている。
この issue は、その受け入れを見直す提案。

実装は、issue 1275 を実装するセッションが、1275 の変更の中で扱う予定 (2027-01-02 に申告があった。この issue を起こしたセッションは実装しない)。

## 詳細

### 仕組み

`_claude/hooks/lib/commit_followup_check.py` は、commit の sha を 2 通りで取る。

- `read_transcript`: Bash の入力が `git commit` を含み、失敗しなかった呼び出しの結果から、`[branch sha]` の行 (`COMMIT_LINE`) を拾う
- `reflog_commits`: 呼び出しの行き先の dir ごとに HEAD の reflog を読み、呼び出しの時刻の窓に入る commit の行を拾う。dir が無ければ (`os.path.isdir` が偽)、何も返さない

worktree の HEAD の reflog は、worktree ごとの置き場 (`.git/worktrees/<名前>/logs/HEAD`) にある。`bin/land` は、push と本体の pull が済むと worktree を消すので、reflog も一緒に消える。
出力に sha の行が無い commit は、Stop の時点で、どちらの経路でも拾えない。

- dotfiles の worktree は detached なので、commit の記録は HEAD の reflog にしか無い。ブランチ付きの worktree (ほかの repo の運用) では、ブランチの reflog が共通の git dir に残る (ブランチを消すまで)。
  今の hook は HEAD の reflog だけを読むので、この記録は使っていない
- 出力に sha の行がある commit は、worktree が消えた後でも拾える。commit の object は共通の git dir に残るので、transcript に出たほかの dir (本体の checkout など) から引けて、変えたファイルの種類で分けられる
  (`main` の `lookup` と `summaries`)。どの dir からも引けない sha だけが、「repo を特定できなかった」として数えられる

### 近くにある別の取りこぼし (この issue の範囲の外。案を選ぶときに関わる)

- commit を打った Bash が失敗で終わると、`read_transcript` はその呼び出しを捨てる (冒頭の「数える commit」: 「失敗しなかったもの」)。sha の行が出ていても、reflog が在っても数えない。
  `git commit … && bin/land …` を 1 本で打って land が落ちた形が当たる。worktree が消えたかには関わらない

### 実測 (2027-01-02)

- 1 つのセッションで、worktree の中で commit を 2 本作った (スクリプトのコメントを変えた 1 本と、`_claude/` の md を変えた 1 本)。
  出力は log に落とし、同じターンで `bin/land` を打った。Stop hook は止めなかった
- 同じセッションの transcript を hook へ渡し直した。印の置き場は、空の一時 dir に差し替えた
  (`XDG_CACHE_HOME=<一時 dir> python3 -I -B _claude/hooks/lib/commit_followup_check.py` を起こし、Stop の入力の JSON を標準入力で渡す)。
  block の文には、このセッションの commit が 26 本並んだ (実装 18 本・md だけ 8 本)。上の 2 本は、その中に無かった
- 同じセッションの別の commit 3 本は、出力を log へ落とした後、`tail` で log の終わりを出していた。出力に `[detached HEAD <sha>]` の行があるので、worktree が在るうちも、消えた後も数えられる形だった。
  この 3 本では hook が止めた
- push の記録は、worktree が消えた後も残る。本体の共通の git dir の `logs/refs/remotes/origin/master` には、この日の「update by push」の行が 34 あった (22:14 の時点。このマシンの全部のセッションの push)。
  どの行も、古い側が新しい側の祖先で、古い側から新しい側までの commit は 1〜6 本だった。
  別のセッションの push が 27 秒差で並んだ組が 1 つあった (18:26:28 と 18:26:55。後の方は、この issue の骨組みを置いた push)

### 影響

- 促されない段は、実装の commit では 3 つ (見直し・判定の置き場の振り返り・rule の候補探し。codex が許可されたマシンでは codex-review を入れて 4 つ)、md だけの commit では 1 つ (見直し)
- 気づく手がかりは無い。止まらなかったことは、出力と記録のどちらにも残らない
- 上のセッションでは、後から気づいて 3 つの段を手で回した

### 既にある決定

- hook の冒頭の「検出しないもの (承知の上)」: 「`-q` で打ち、その dir を `cd $VAR` のように変数で指した commit と、reflog ごと消えた worktree で `-q` で打った commit」
- sha を reflog から取る経路は、出力に sha の行を出さない commit の多さを理由に足された (冒頭の説明: 直近 40 の transcript の 248 件中 191 件が `-q`)
- `bin/land` (issue 1133) は、統合が済んだ worktree を消す。これは変えない
- 別の Stop hook `ci-pushed-tip-check` (issue 1134) は、`bin/land` の push を、land が出す `land: pushed <sha> to origin/<branch>` の行で見分けている。
  1133 と 1134 では、land が session の印を残す形も検討し、採らなかった (1134 の「1133 で決めたこと」: land は上の行を出し、検出がその行を拾う。session の印のファイルは作っていない)。
  land が commit の sha を控える形を案に足すなら、この決定に触れる
- issue 353 (done。別の Stop hook `issue-progress-check` の issue) は、同じ穴を書いている: 「worktree を消せば記録も消える」「worktree が消えた後の commit をどう拾うかは別途要る」
- issue 1271 (骨組みの push を claim へつなぐ) は、この形を理由に、Stop の側の部品を第一候補にしていない (「案 4 の部品」の項)
- issue 1275 は、件名が `WIP:` で始まる途中の commit を後回しにし、まとめた commit で 1 回だけ求める形にする (retro 1266 の提案 D。ユーザーが 2027-01-02 に採ると決めた)。
  まとめた commit を統合の後に見つけるなら、この issue の形に当たる: まとめた commit の出力に sha の行が無く、`bin/land` が worktree を消すと、拾う経路が無い
  - 1275 は、途中の件名のまま本流へ載せる commit を `bin/land` が載せる前に止める、と決めた (1275 の案 4。2027-01-02。ユーザーは選択を 1275 のセッションに任せ、そのセッションが選んだ。実装はまだ)。
    止められた後は、commit をまとめて同じ turn で `bin/land` を打ち直す流れになり、この issue の形が増える見込み (1275 の本文。数えていない)。
    1275 は「1276 を先に入れるか、同じ変更で扱う」と決めている。「案 1・2・4 に共通」の項には「どちらもしないなら、失うものとして docstring に書く」ともある。
    案 4 で止めるときに出す文には、「1276 が入るまでは、まとめた commit の `[branch sha]` の行を Bash の結果に出す打ち方」の案内を入れる、としている (未実装)

### 並行セッションが測った値 (2027-01-02。issue 1275 を書いているセッションから届いた。ここでは測り直していない。数え方は 1275 の本文)

- push を見つける部品 (`_claude/hooks/lib/ci_pushed_tip_check.py` の `own_shas`) は、`bin/land` の出力を log に落として `tail` で切ると、push の先端を読めない。
  2026-12-20 の push 2 回のうち、`tail -15` で切った 1 回は、結果に `land: pushed` の行が無く、`pushed_tips` が先端を返さなかった
- rebase で sha が変わった commit は、author の時刻と件名で、origin/master の commit と 1 対 1 に照合できた。
  hook が並べた `WIP:` の commit のうち origin に載った 34 本の全部が当たった (同じ sha 7 本・author の時刻と件名 27 本)。件名だけが同じという当たりは 0 本

## 対応方針 (案。選ぶのは実装する人)

1. **commit の直後に sha を控える**: commit の後に走る PostToolUse の hook が、できた commit の sha をセッションごとの置き場に書く。Stop hook は、transcript から拾った sha にそれを足す。
   commit を拾う部品は `_claude/hooks/lib/fresh_commit.py` にある (commit の後の日本語の検査と、写しの候補の知らせが使っている)
   - 拾えない形: commit と `bin/land` を 1 本の Bash で打ったとき。PostToolUse はコマンドの全体が終わってから走るので、その時点で worktree が無い (`fresh_commit.py` の `find` は、在る dir だけを見る)
   - 部品の上限をそのまま引き継ぐ: commit から 120 秒を過ぎると拾わない (`FRESH_SECONDS`。commit の後ろに長い検査を続けた Bash)。`entries` を渡さないと HEAD の 1 本だけ
     (1 本の Bash で作った複数の commit・後ろに `pull --rebase` が続いた commit。`ja_commit_text.py` は 10 を渡している)。20000 バイトを超えるコマンドと merge は見ない
   - 失敗で終わった Bash の commit も数えるなら、PostToolUseFailure にも配線する (commit の後の hook 2 本は、両方に配線している)
   - 別のセッションの commit を控えうる場面がある: 共有の checkout で、実行されなかった commit (`false && git commit`) の後、120 秒以内に別のセッションが commit したとき
     (`inject-dupscan-candidates-on-commit.sh` の冒頭の「検出しない形」と同じ)
   - 失うもの: hook が 1 つ増えるか、既にある hook の仕事が増える。書く置き場と、Stop hook が読む置き場の 2 か所を揃え続けることになる
2. **land の出力から拾う**: Stop hook が、transcript の `land: pushed <sha> to origin/<branch>` の行を読み、その push に入った commit を数える
   - 失うもの: 拾えるのは land を通った commit だけ。land の出力を log に落として切ると、`land: pushed` の行も transcript に残らない (上の並行セッションの値)。
     land が rebase した後の sha になるので、同じ commit を rebase の前の sha でも数えていると、2 回並ぶ (author の時刻と件名で照合すれば 1 つにできる見込み。同じ値)
3. **push の記録から拾う**: Stop hook が、remote-tracking の ref の reflog (共通の git dir の `logs/refs/remotes/…`) の「update by push」の行を読む。
   push しうる呼び出し (`bin/land` など) の時刻の窓に入る行の、古い側から新しい側までの commit を数える。同じ reflog を `ci_pushed_tip_check.py` の `pushed_tips` が読んでいる
   - 出力の扱い (log に落とす・切る) にも、commit と land を 1 本の Bash で打ったかにも左右されない。worktree が消えた後も記録は残る (上の「実測」)
   - 窓だけでは、別のセッションの push を除けない (上の「実測」の 27 秒差の組)。`pushed_tips` は、自分の出力に出た sha と照合して除いているが、出力を切った push ではその照合が使えない。
     除く条件の候補: commit の author の時刻が、このセッションの `git commit` の呼び出しの窓に入ること (rebase は author の時刻を変えない。並行セッションの値の照合と同じ材料)
   - 失うもの: 拾えるのは push された commit だけ (push の前の commit は、worktree が在るので今の経路で拾える)。rebase の後の sha になる (2 と同じ照合が要る)。
     reflog を残さない設定の repo では使えない。古い側が新しい側の祖先でない push の範囲の読み方を決める (1275 の「案 2 を採る場合に決めること」が挙げている)。
     読む reflog と窓の部品を `ci_pushed_tip_check.py` と共有するか、2 か所に持つかを決める
4. **そのままにする**: 受け入れた形は変えず、commit の出力へ sha の行を出す書き方 (log へ落とした後、終わりの数行を出す) を規約に足す
   - 失うもの: 書き方を忘れた commit は、今までどおり促されない。忘れたことにも気づけない

推奨は 3 を先に確かめること。見つける材料が、worktree の有無・commit の出力の扱い・Bash の分け方のどれにも左右されない。
1 は、commit と統合を 1 本の Bash で打つ形を拾えず、部品の上限も引き継ぐ。2 は、出力を切ると拾えない。
3 は作っていないので、採る前に、別のセッションの push を除く条件 (上の候補) が、記録の残っている push で自分の commit だけを残すかを確かめる。

### 決めたこと (2027-01-02。issue 1275 を実装するセッションが選んだ)

案 3 を、読むものを替えて採る。push の記録 (reflog の「update by push」の行) は読まず、ref から辿れる commit を読む。数えた値は下の「決めるために数えたこと」にある。

- **読むもの**: repo ごとに、branch と remote-tracking の ref から辿れる commit (`git log --branches --remotes`)
  - worktree が消えても、載った commit は remote-tracking の ref から辿れる。commit と統合を 1 本の Bash で打った形も同じ
  - reflog を残さない設定の repo でも読める。push の出力・push の時刻の窓・force push の範囲の読み方に頼らない
- **いつ読むか**: 前の終わり (Stop) より後に結果の返った `git commit` の呼び出しがある終わりだけ。
  見るのは、前の終わり (の 120 秒前) より後に作られた commit。committer の時刻で絞るので、rebase で作り直された commit も入る
  - 前の終わりの時刻は、transcript の終わりの行 (`stop_hook_summary`。この hook が走った終わり) から取る。行が無ければ (最初の終わり)、セッションの最初の呼び出しから見る
  - 印のファイルを使わずに範囲を決めるため。印は古い半分が捨てられる (`session_marks` の上限)。
    範囲を決めないと、印が捨てられた後の終わりで、そのセッションの載った commit が全部並ぶ
- **自分の commit と読む条件** (両方)
  1. author の時刻が、このセッションの `git commit` の呼び出しの窓 (打ってから結果が返るまで。前後 2 秒) に入る。rebase・cherry-pick・amend は author の時刻を変えない
  2. 根拠がある。件名が、このセッションの commit のコマンドのどれかの字面にある (引用符とバックスラッシュを除き、空白をそろえて、語の区切りで比べる)。
     または、変えたパスの全部が、その author の時刻を窓に含む呼び出しか、前の終わりより後の commit の呼び出しの字面にある
     - パスの根拠を見る範囲を狭くするのは、長いセッションのコマンドには多くのパスが出るため (別のセッションが同じファイルを変えた commit に当たる)
- **同じ commit を 2 回並べない**: 候補を、author の時刻が同じ commit と、中身の鍵 (件名と差分の行) で比べる。同じなら並べない
  - 比べる相手は、報告済みの印の commit と、同じ終わりでふつうの経路 (出力の sha の行・reflog) が見つけた commit
  - 並べなかった候補には印を書かない。次の終わりからは、作られた時刻で範囲の外になる
  - rebase の前の commit は、その turn まで worktree から辿れていたので、object が repo に残っている
  - 鍵が違えば並べる (amend で中身か件名を変えた・rebase で衝突を解いた)。今も、amend した commit は、worktree が在れば新しい commit として並ぶ
- **続きの turn・種類の判定・後回し (1275)**: ふつうの経路が見つけた commit と同じ扱い
- **サブエージェントの commit**: 今と同じに数えない。author の時刻が自分の呼び出しの窓に入っても、根拠が要る
- **部品**: `ci_pushed_tip_check.py` とは共有しない (あちらは push の先端を、こちらは commit を読む。読むものが違う)

拾えない形 (docstring の「検出しないもの」に書く):

- 載らずに消えた commit (push していない detached の worktree を消した・捨てた)
- 根拠の無い打ち方。文をファイルで渡し、変えたパスもコマンドに書かない (`git commit -F <ファイル>` だけ・`-a`・dir の pathspec)
- author の時刻を変える打ち方 (`--reset-author`・`--date`)
- commit の呼び出しが無い turn で作られた commit (rebase・cherry-pick だけの turn。今も数えていない)
- 前の終わりより前に作られ、そのときは見つけられなかった commit が、作り直されずに後で載ったとき (dir を変数で指して打ち、rebase なしで載せた)
- 失敗で終わった Bash の commit (今と同じ。上の「近くにある別の取りこぼし」)

別のセッションの commit を拾う形 (受け入れる): その commit の author の時刻が、自分の呼び出しの窓に入る。
そのうえで、件名が自分のコマンドにあるか、変えたファイルが全部、自分のその時のコマンドにある。fork したセッションは、写した呼び出しの窓と字面を持つので、元のセッションがその後に作り直した commit を拾う
(fork の後に commit を打った終わりでだけ)。

### 決めるために数えたこと (2027-01-02。1275 を実装するセッション)

対象は、2026-12-01 より後に更新された dotfiles のセッションの記録。fork が写した呼び出しは 1 回に数えた。スクリプトは `tmp/` の使い捨てで、数え方は各項に書く。

- 今は見つけられない形の量。`git commit` を含み失敗しなかった呼び出しは 1340 回 (heredoc の中の字面は除いた)。worktree の中が 860 回
  - そのうち、出力に sha の行が無いのは 723 回。次の終わりまでに worktree を消していたのは 111 回 (同じ Bash の中で 33 回・後の Bash で 78 回)
  - 案 1 (commit の直後に控える) は、同じ Bash の中の 33 回を拾えない
- 自分の commit と読む条件。出力に sha の行があって commit が分かる 262 本で確かめた
  - author の時刻は、262 本とも commit の呼び出しの窓に入った (257 本はその呼び出しの窓。5 本は amend で、元の呼び出しの窓)
  - 根拠を、セッションの commit のコマンドの全部で見ると、259 本にあった (内訳は、件名とパスの両方 217・件名 4・パス 38)。
    無い 3 本は、文をファイルで渡し、パスも書いていない打ち方
  - 件名をそのまま探すと 208 本しか当たらない (`-m` の中の `\"`・2 行にまたがる件名)。引用符とバックスラッシュを除き、空白をそろえて比べる
- 時刻の窓だけで読むと混ざる commit。窓に入るのに根拠の無い commit は 46 本 (実装 32・md 4・数えない種類 10)。
  窓が 744 秒の 1 回 (commit の後ろに `make test` を続けた) には、別の作業の commit が 4 本入っていた。ほかの 42 本が誰の commit かは確かめていない
- 決めた形を、過去の終わりごとに当てた。対象は、この hook の終わりの行がある 24 セッション (2026-12-02〜2027-01-02)
  - 足した経路が走る終わりは 844 回。時刻の条件に入る候補は 734 本
  - 根拠があったのは 671 本。628 本が並べる候補で (実装 300・md 90・数えない種類 238)、43 本は出力の sha の行で分かる commit の写し (author の時刻と件名が同じ)
  - 並べる候補のうち 254 本 (実装 171) は、author の時刻が前の終わりより前の呼び出しの窓に入る (前の turn で作り、後の turn で rebase して載せた)。
    前の終わりで reflog から報告済みなら、鍵で落とす分。この当て方では、reflog で見つけていたかは分からない (worktree がもう無い)
  - 根拠が無かったのは 63 本 (実装 32)。うち 4 本は、パスの根拠をセッションの全部のコマンドで見れば当たった (自分の commit を落としている分)
  - 件名とパスの両方を狭い範囲で見ると、落とす分は 12 本だった。どれも自分の commit で、件名は前の呼び出しの字面にあった (文をファイルで渡して作り直した)。
    件名は全部のコマンドで見ることにした
- 鍵が rebase の前後で同じになるか。出力の sha の行で分かる commit のうち、ref から辿れなくなったものを見た。
  同じ author の時刻と件名の commit を ref から辿れる組は 51 組
  - 48 組は鍵が同じ。3 組は違い、どれも、出力の後に中身を変えた commit だった (`git range-diff` で、前後の差分の行が違うことを確かめた)
  - 差分の行を並べ替えて作る鍵と、並びのままの鍵で、結果は同じだった。並べ替える方を採る (前後の行が変わって差分の切れ目がずれても、同じになる)
- 足す呼び出しの所要。記録の大きい 4 本 (148〜177 MB。commit の呼び出し 96〜149 回・dir 69〜98) で測った。
  今も毎回掛かる記録の読み込みが 0.67〜0.78 秒。足す分は、repo の解決が 0.21〜0.40 秒、辿れる commit の一覧が 0.01〜0.10 秒 (走るのは、commit の呼び出しがあった turn の終わりだけ)
- 終わりの行は、2.1.334〜2.1.358 の記録の全部の終わりにあり、どの行にもこの hook の名前があった (24 セッション)

受け入れ条件 (決めた形に合わせて直した):

- [ ] worktree で、出力を log に落として commit し、その worktree を統合して消した後に Stop hook を起こすと、その commit が block の文に並ぶ
- [ ] 同じ形で、commit と統合を 1 本の Bash で打ったときも並ぶ
- [ ] 同じ commit を 2 回並べない。テストは次の形を持つ
  - 前の終わりで報告した commit を、後の turn で rebase して載せた (sha が変わる)
  - 同じ終わりで、出力の sha の行と、rebase の後の commit の両方が見つかる
  - 報告した commit を amend で変えて載せたら、もう 1 回並ぶ
- [ ] 別のセッションの commit を数えない。author の時刻が自分の呼び出しの窓に入っても、根拠の無い commit は並ばない
- [ ] 前の終わりより前に作られた commit は、足した経路では見ない (印が無くても並ばない)
- [ ] サブエージェントが作った commit の扱いを変えない (今も数えていない)。docstring に書く
- [ ] hook の冒頭の「数える commit」「検出しないもの」を、直した後の範囲に合わせる
- [ ] 足したテストごとに、判定を外すと落ちることを確かめる (足した経路・時刻の窓・根拠・鍵・前の終わりの範囲)

### 確かめていないこと

- `-q` を付けた commit と、出力を log に落とした commit の、最近の割合 → 数えた (上の「決めるために数えたこと」)。
  worktree の中の 860 回のうち、723 回に sha の行が無い
- commit と `bin/land` を 1 本の Bash で打つ形と、2 本に分ける形の割合 → 数えた (見つけられない 111 回のうち、同じ Bash が 33 回)
- 案 3 の、別のセッションの push を除く条件が、実際の記録でどれだけ正しく分けるか → 読むものを替えた。替えた形の条件は数えた (同じ節)。
  並べる候補に別のセッションの commit が混ざっていないかは、1 本ずつは確かめていない
- 背景で起こした Bash の commit に、PostToolUse がいつ走るか (起動の時点なら、案 1 は commit の前に走る)。サブエージェントの Bash に PostToolUse が掛かるか、そのときの session の ID が親と同じか
  (同じなら、案 1 はサブエージェントの commit も控え、今の範囲と食い違う)
- dotfiles のほかの repo (worktree を道具で消す運用の repo) で、同じ形がどれだけ起きているか

## 関連ファイル

- `_claude/hooks/lib/commit_followup_check.py` (`read_transcript`・`reflog_commits`・`main`・冒頭の「検出しないもの」)
- `_claude/hooks/lib/ci_pushed_tip_check.py` (`push_windows`・`own_shas`・`pushed_tips`。push の記録を読む部品)
- `_claude/hooks/lib/fresh_commit.py` (commit の直後に、できた commit を拾う部品)
- `_claude/hooks/lib/session_marks.py` (セッションごとの印)
- `bin/land` (統合の後に worktree を消す。`land: pushed` の行)
- `tests/claude/test_commit_followup_check.sh`

## 進捗

- [x] 対応方針を選ぶ (2027-01-02。案 3 を、読むものを ref から辿れる commit に替えて採った。上の「決めたこと」)
- [ ] 設計の反証レビュー
- [ ] 実装とテスト

### 反証レビュー (2027-01-02。本文を入れる前。sonnet の読み取りだけのサブエージェント 1 体に、本文は誤りだという前提で、hook のコードと issue 1275 の本文に照らしてもらった)

指摘は 11 件 (P1 が 2・P2 が 5・P3 が 4)。11 件とも、コードと issue の本文で確かめて反映した。却下は無い。

- P1: 推奨していた案 1 は、commit と統合を 1 本の Bash で打つ形を拾えない。案の一覧から、出力と worktree のどちらにも頼らない経路 (push の記録) が抜けていた → 案 3 を足し、推奨を案 1 から案 3 に替えた
- P2: 案 1 の部品の上限 (120 秒・HEAD の 1 本・20000 バイト・失敗した Bash への配線)。「別のセッションの commit を数えない」が満たせない場面。
  「出力に sha の行がある commit は、worktree が消えた後でも止まる」の言い過ぎ (引けるので種類で分ける。止まるとは限らない) と、失敗で終わった Bash の commit を捨てること。
  段の数 (codex が許可されたマシンでは 4 つ)。1275 の「どちらもしないなら docstring に書く」の抜け
- P3: 「まれな例外」と書いていた (冒頭の説明も、reflog の経路を足した commit も「まれ」とは言っていない)。1275 の案内の引き方。前例 (1133・1134・353) の抜け。ブランチ付きの worktree の reflog
- 反証できなかったもの: 2 つの経路と dir が無いときの動き。land が worktree を消すと HEAD の reflog も消えること。冒頭の「検出しないもの」の引用。248 件中 191 件。`land: pushed` の行と、それで push を見分けること。
  1271・1275 の引き方。並行セッションの値の写し。同じ提案の issue (open・pending・done) で却下・保留になったものが無いこと
- レビューが確かめていないもの: 「実測」の 26 本 (18 + 8)・2 本が無いこと・`tail` の 3 本 (hook と transcript を回していない)。これは、起票したセッションが回した結果
