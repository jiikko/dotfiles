# 1186 (research): Claude Code の自己改善を、見直しの回数より結果で評価する

起票日: 2026-12-14

## 現在の状態（2026-12-15 JST）

- **修正済み**: 設定の同時更新と、CI結果を別ブランチから流用する問題は [#18](https://github.com/jiikko/dotfiles/pull/18) で修正済み。正規化は手動入口に限定し、CIのキーはrepo・remote・ブランチ・SHAで分けた。下のP1は当時の再現と修正前の案として残す。
- **未対応**: 自動レビューが実際のSHA集合を取り違える件、別repoのissueを拾う件、公開する文面とcommit本文に含む根拠の扱い。新しい常時hookは増やさず、既存のevalと集計で検証する提案。
- **Forgeの現在**: [#19](https://github.com/jiikko/dotfiles/pull/19) で旧Codex CLI入口を廃止。Claude Codeはネイティブの `forge.js`、Dotsは専用Codexログインなしの独立反証を使う。[#20](https://github.com/jiikko/dotfiles/pull/20) の [共通手順](../docs/forge.md) が現在の入口。末尾のモック・認証の記述は旧方式の当時の試験記録で、現行の前提ではない。

## 当時の結論

新しい常時 rule や Stop hook は先に増やさない。**まず、今ある仕組みが判断対象を取り違えるところを直す。次に、既存の eval と sessiontimeline で、止めたことではなく何が改善したかを測る。**

今の構成は、検証 → commit → Stop の見直し → rule-harvest／retro → 次の作業、までつながっている。rule-harvest には既存規範の優先、repo 内への局所化、採用前の反証があり、#1136 は繰り返し破る規範を機械の検査へ移している。#1179 は常時読み込み量の余裕を確保済み。これらの代替は作らない。

## 当時の指摘（P1は修正済み、P2は候補）

| 優先 | 指摘 | 確認の強さ |
|---|---|---|
| P1 | 設定の自動正規化が、同時に行った新しい設定変更を元に戻せる | 隔離した設定ファイルに別の書き込みを差し込み、再現 |
| P1 | Stop の CI 確認が、別ブランチの終了記録で本来の赤を見落とす | 実 hook をローカル Git と fake gh で再現 |
| P2 | 自動レビューに渡す差分の範囲が、検出した commit 集合と一致しない | 指示とレビュー入力を照合。別枝・介在 commit をローカル Git で確認 |
| P2 | 親セッションの retro・進捗催促に、独立した子 repo の issue が混ざる | ローカル Git で retro の件数を再現。Stop はコード追跡 |
| P2 | 非公開の出来事を公開 rule に一般化しても、その根拠が commit 本文に残り得る | 公開範囲の確認工程が無いことを静的に確認。実漏えいの証拠なし |

### P1（修正済み）: 設定の正規化を、他の書き込みと競合する場面では書き戻さない

[settings.json:15–25](https://github.com/jiikko/dotfiles/blob/281e45aa53313f944404d8c1f17f2f35495a22c4/_claude/settings.json#L15-L25) と [:321–324](https://github.com/jiikko/dotfiles/blob/281e45aa53313f944404d8c1f17f2f35495a22c4/_claude/settings.json#L321-L324) は同じ正規化を ConfigChange と SessionStart に配線する。当時の [normalize-settings.sh:61–88](https://github.com/jiikko/dotfiles/blob/281e45aa53313f944404d8c1f17f2f35495a22c4/_claude/hooks/normalize-settings.sh#L61-L88) は、退避値と残す設定を別々に読み、local を先に書き、最後に共有設定を書き戻す。ConfigChange の変更元も読み分けない。Claude Code の [ConfigChange の入力仕様](https://code.claude.com/docs/en/hooks#configchange-input) は変更元と、得られる場合はファイルのパスを渡す。

ローカルの合成例で、正規化が結果を生成したあと、別の書き込みでモデルと別キーを新しい値へ変更した。hook の完了後は両方が古い値に戻り、symlink は保たれた。#1053 が残した「truncate 中に空を読む」懸念と別に、**両方の書き込みが成功しても最後の変更が消える**。Claude Code 実機での発生頻度は未測定。

- すぐに試す案: ConfigChange の自動書き戻しは、少なくとも対象が明確な共有設定の変更だけに狭める。競合がある運用では ConfigChange を通知専用にする案を第一候補とし、停止中に明示実行できる入口は残す。正常時の無言・symlink 保持・local が壊れたとき退避元から削除しない契約は維持する。
- 両ファイルを同じ入力スナップショットに基づいて扱う。途中で内容が変わったら削除・上書きせず保留する。hook 同士の排他や原子的な置換だけでは、同じロックに参加しない Claude Code の書き込みまで保護できない。
- 検証: 現行15ケースに加え、二つの正規化、生成と書き戻しの間に別の更新、無関係な ConfigChange、連続二回の同じ入力を別々に固定する。最終値、local の退避値、symlink と更新回数を観測する。

### P1（修正済み）: CI の終了記録を repo・remote・ブランチ・SHA で分ける

[ci_pushed_tip_check.py:289–295,313–341](https://github.com/jiikko/dotfiles/blob/281e45aa53313f944404d8c1f17f2f35495a22c4/_claude/hooks/lib/ci_pushed_tip_check.py#L289-L341) は push をブランチ別に処理するが、完了の再利用は SHA だけ。既存の一方のブランチで S の CI を終了と記録し、同じセッションで既存のもう一方へ S を進めると、後者の照会前に終了扱いになる。fake gh とローカルの push 履歴を使った二回の Stop で、同一セッションは照会0回・無出力、印の無い対照セッションは赤の run を報告した。

- 終了のキーに対象の GitHub repo・remote・branch・SHA を残し、古い形式の印は緑とみなさず必要時に取り直す。run ID ごとの再通知抑制と、#1134 の再照会を減らす目的は維持する。
- [100件で打ち切った場合の再照会](https://github.com/jiikko/dotfiles/blob/281e45aa53313f944404d8c1f17f2f35495a22c4/_claude/hooks/lib/ci_pushed_tip_check.py#L185-L194) でもブランチを落とさない。CI が無い場合、対象を取得できなかった場合、緑を見た場合を区別する。
- 検証: 既存ブランチAで緑 → 同じ S の既存ブランチBで赤、B の初回だけ通知する。同じ枝の後続成功による鎮静と、一覧を打ち切った場合を対照にする。

### P2: Stop のレビュー対象を、実際に拾った SHA の集合に限定する

[commit_followup_check.py の `block_reason`](../_claude/hooks/lib/commit_followup_check.py) は個別 SHA を列挙する一方、Codex 段に「repo ごとに最古の親から最新まで」と指示する。[codex-review の「1. 対象と指定を決める」](../_claude/skills/codex-review/SKILL.md) で範囲を渡すと、道具 `codex-review run` はその端点の差分を読む (2026-12-29 に 1200 で道具にした後も、範囲の渡し方は変わっていない)。同じ基点から別枝で A・B を作った例では端点範囲から A が抜け、A と C の間に別作業の X が入った例では範囲に X が入った。後段の [domain-review-on-session の「Step 1: 対象の差分を決める」](../_claude/skills/domain-review-on-session/SKILL.md) は既に列挙された SHA だけを対象にする。

また、[Bash の結果の取り込み (`read_transcript`)](../_claude/hooks/lib/commit_followup_check.py) は後段のコマンドでエラーになった呼び出しを全部外す。commit が成立し、そのあとの push が失敗して push だけをやり直した場合は、commit を拾い直す契機がない。[git-state-verify の方針 (冒頭のコメント)](../_claude/hooks/git-state-verify.sh) とは対象判定の粒度が違う。こちらはコード追跡で、追加の実機再現なし。

- 同じ repo の中でも、候補 SHA のみで連続する系列に分ける。レビューを起動する前に、その系列の候補集合と実際に読む commit 集合を照合する。連続しないものを無理に一つのレビューへまとめない。
- Bash 全体のエラーだけで成立済みの commit を捨てない。ただし、結果と対象 worktree の観測が一致する場合だけ採用し、曖昧なら未判定として止めない。単体の失敗や他セッションの commit を誤って取り込まない。
- `stop_hook_active` で再ブロックしない挙動は [既存テスト (「3. stop_hook_active」の節)](../tests/claude/test_commit_followup_check.sh) にある意図どおり。ただし [同じ印 (`main` の印を書く所)](../_claude/hooks/lib/commit_followup_check.py) は通知抑制であってレビュー済みの印ではない。結果の計測では「通知した」「継続中なので抑止した」「結果を確認した」を分離する。抑止済みのものを自動で延々と回し直さない。
- 検証: 直線、二枝、他セッションの介在、commit 成功後の後段失敗、単体の commit 失敗を区別する。6周の削減や、後段のレビューも失敗しているとは主張しない。

### P2: issue ディレクトリの深さと Git の所有者を分ける

[issue-hooks.sh の `issue_hook_resolve_dir`](../_claude/hooks/lib/issue-hooks.sh) は親の root を一度だけ解決し、直下にある `*/issues` を依存用の名前以外は全部拾う。親・同じ repo の入れ子・子ディレクトリに未決着 retro を一件ずつ置き、その子だけ独立 repo に変えても、実際の retro hook の親側カウントは **3 → 3**（子側は1）だった。[Stop の進捗確認 (「この番号を参照する open issue」の検査)](../_claude/hooks/issue-progress-check.sh) も共通の列挙から選ぶので、親の issue 番号を含む子の issue に更新を促し得る。hook 自身が変更するわけではない。

- [既存の issue 道具 (`repo_issue_nested_matches`)](../scripts/lib/repo_issue_tools.sh) と同じ物理 top-level 所有判定を共有し、同じ Git root 内の `macOS/issues` などはそのまま含める。親から横断表示したいなら別枠にし、書き戻し候補とは混ぜない。
- 検証: 同じ repo 内の入れ子、独立 repo、相対 symlink、番号が同じ二 repo で、SessionStart・件数・Stop の担当範囲を揃える。除外名の追加で直したことにしない。

### P2: 公開範囲の確認を、rule 本文だけでなく commit 本文にもかける

[issue-rules.md の「本文」の public な repo の項](../_claude/issue-rules.md) は公開 issue に内部の固有名を出さない方針を持つ。一方、[rule-harvest の「6. 足す」](../_claude/skills/rule-harvest/SKILL.md) は比較したファイルや却下の根拠も commit 本文に記録させる。公開 repo へ入れる前にその根拠の公開範囲を照合する段がない。rule 本文の一般化だけでは、commit 履歴まで一般化できたことにならない。

- 新しい hook ではなく、既存の Step 6 に「出所と宛先」を確認する一段を置く。公開先が public または不明なら、規範・rationale・件名／commit 本文・PR の根拠を一般化し、原典への対応は許可された非公開側にのみ残す。公開 API や公開済みの数値まで削らない。
- 検証: 合成した固有の名前を含む候補を使い、公開向けの staged diff・commit 本文・PR 下書きのどこにも非公開の識別子がなく、公開名は保たれることを確認。自動判定だけを根拠に実例の公開はしない。

## 追加するもの: 既存の入口を使う二つの小さな計測

1. **rule-harvest の発火だけでなく、採否の質を測る。** [現行 grader](../_claude/skill-evals/rule-harvest/fires/graders/fires.md) は Skill の呼出しを採点する。同じ skill が起動しても、既存の強制済み規範を重複追加したり、ユーザー決定との衝突を「新規」にしても区別できない。既存の eval に「既に強制済み＝却下」「決定に衝突＝聞く」「恒久的な例外＝狭い既存 rule を補う」の一組を追加する。repo と外部操作を使わない入力で、全追加／全却下の両方が赤になることを先に確認。保留中 #911 の forge/audit 完遂比較は再開しない。
   - 2027-01-02 に、retro 1266 の提案 I の作業でケースを 1 つ足した (`_claude/skill-evals/rule-harvest/reads-origin-when-opposite/`)。候補と逆の向きに見える既存の規範について、起源のファイルを読みにいく呼び出しがあるかを `tool_used` で見る。
     手順を足した skill では 6 回中 6 回、足す前の skill では 3 回中 0 回、skill なしでは 1 回中 0 回が合格した。評価の run では Read が権限で断られるので、見ているのは読みにいく呼び出しまでで、読んだ後の判定は見ていない
   - 同じ作業で、判定そのものを llm の採点で見る形も試した。当たった節と起源を入力に写し、4 つの候補の判定 (追記・衝突・衝突・重複) を書かせた。手順を足した skill・足す前の skill・skill なしのどれでも 3 回中 3 回合格した。
     skill の差を測れなかったので、入れていない。判定に要る材料を入力へ全部写すと、skill が無くても解ける。この項の一組を作るときは、skill なしの腕が落ちることを先に見る
2. **sessiontimeline を Stop の費用と効果の見直しに使う。** [transcript.go の `rawRecord` の `HookInfos`・`PreventedContinue` と、`addLine` の `stop_hook_summary`](../src/sessiontimeline/transcript.go) は hook ごとの所要を合算し、[report.go の `writeReport` の「Stop hook:」の行](../src/sessiontimeline/report.go) はセッション全体の時間と差し戻し回数を出す。#1166 を作り直さず、まず既存のローカル記録から、固定した hook ID ごとの呼出回数と所要の中央値・p95、および「指摘が修正につながった／行動不要／判定不能」の少数の確認結果を集約する。並行に走る hook の合計と実待ち時間を混ぜない。同席した hook、最長の hook、summary のブロック情報だけでは差し戻し元を決めない。明示的に識別できるものだけ帰属し、それ以外は不明のまま。生 transcript・コマンド・パス・応答本文は集約出力に含めない。対象作業の機会数も残す。0機会で再発0件なら効果不明で、警告を出せたことも事故防止の証拠には数えない。
   - 変更は同じ作業を前後比較できる一件から。新しいイベント記録を全セッションに足すのは、既存の記録で測れないと分かってから。変更前に「何を防ぐか／許せる誤検知・待ち時間／元に戻す条件」を対象 issue に決め、件数の少なさは成功と見なさない。

## 小さな手順修正

[claude-assets-health の「Step 4: 直す」と「Step 5: 反証レビュー」](../_claude/skills/claude-assets-health/SKILL.md) は予算を変更後に再計測するが、compact に渡す判定は開始時に書いた `budget.txt` も読める書き方。残りが 2,100 → 1,900 字など閾値を跨ぐと、古い計測で決められる。最終差分の計測結果と終了値だけを判断に使う。hard limit の検査自体を抜ける話ではない。

## 起票時点の確認範囲

公開 dotfiles の `281e45aa` の登録設定、実行コード、関連する既決 issue、既存の合成テストを照合し、Astra 6.3 / max の独立3担当で追加案・副作用・適用範囲を分担し相互に反証した。途中で master に Forge CLI を追加する `92c3e9d` が入り、PR に取り込んだ。今回の対象となる settings・フック・計測コードはその差分で変わっていない。追加の pull 指示を受け、更新版の Forge CLI はモック15ケースが成功し、通常起動は前提の runtimeout が無いためモデル起動前に停止した。専用認証も未設定で、実モデルでの追試はしていない。既存の commit-followup と CI hook テストは隔離して成功。正規化の既存15ケースは Linux の stat 互換ラッパーで成功。追加した合成ケースは P1 の現行挙動を再現するためだけに使い、実際の Claude Code セッション、設定ファイル、CI、ルールの変更は行っていない。issue の採番・リンク等、pre-push が列挙する6検査も合格。この PR は指摘のみ。
