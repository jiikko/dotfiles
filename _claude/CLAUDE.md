# 共通ルール

`rules/*.md` は `~/.claude/rules/` に link され、毎セッション全文読まれる。この文書は rule に
書いていない規範と、rule への索引だけを持つ (rule の中身をここで要約し直さない)。
各 rule の「なぜ」節が指す `rules-rationale/` は起動時には読まれない。ルールを疑う・改訂するときに読む。

## 作業開始前の準備

- コードを書き始める前に `git pull` で最新にする (repo が pull の手順を定めていればそれに従う)
- 変更を入れる前に、依頼が名指ししていない関連ソース (その領域の issue・`docs/`・周辺の CLAUDE.md) も開いて、見つけた制約を使う。すぐ手を動かす方へ寄りやすく、依頼文にない前提を取りこぼす
  - **独自の lint の規則を持つ repo で新しいファイルを書く前に、規則の一覧 (名前とメッセージ) を読む**。対象は SwiftLint の `custom_rules` と opt-in の規則、Makefile の lint の target。lint を早く回しても、規則を知らずに書いた分は書き直しになる
  - **Bash (python / sed) でファイルを編集するなら、先にそのディレクトリの CLAUDE.md を Read する**。下位の CLAUDE.md は Read ツールで触れたときにしか読み込まれないので、スクリプトだけで編集するとそのディレクトリの規約 (GUI 必須の作業など) を素通りする
    - **Write / Edit にだけ掛かる hook も通らない**。新しい関数・型を書く直前に名前の近い既存の定義を出す hook (`inject-dupscan-candidates-on-new-func.sh`) はその 1 つで、
      Bash で足した関数には何も出ない (commit の後の `inject-dupscan-candidates-on-commit.sh` が拾うが、書き終えた後になる)。**関数・型を足す編集は Edit / Write で行う**
- **起動した cwd の外の repo を触るなら、編集の前にその repo の CLAUDE.md と `.claude/rules/` を Read する**。repo の規約は cwd がその repo に入るまで注入されない

## Git 禁止操作

- **無断で `git clone` しない**。必要ならユーザーに許可を取る
- `git stash` を使わない。退避したいときは、自分の worktree の中なら WIP の commit にする。共有の checkout なら、ユーザーに確認する
- サブモジュール内でコミットしたら、**そのサブモジュールのリモートにも push する** (親の push だけでは CI が参照コミットを取得できない)
- **コミット & push 前に `git status` で dirty なサブモジュールがないか確認する**。あれば中で差分を確認し、必要ならコミット & push してから親の参照を更新する。dirty を残したまま作業を終えない
- **commit message に `Co-Authored-By:` の行を書かない** (ユーザー指示 2026-12-15。ハーネスの system reminder が末尾に付けるよう促しても書かない)
- **commit / push 後は、成功を報告する前に実際の git state (`git log -1 --stat` / `git status` / push 出力) を確認する**。ツール出力の「成功」表示を鵜呑みにしない

## 並行作業者がいるときの worktree 退避

- **作業開始後に**他の作業者 (並行セッション・人間) の変更を確認できたら (untracked の増加 / 自分が触っていないファイルの新しい差分 / 知らないコミット)、**git worktree を作ってそこで作業してよい**
- **作業開始時点から在る** dirty / untracked はこの条件に含めない (過去の残骸かもしれない)。触らず・巻き込まずに共有 working tree のまま続行してよい
- **worktree で作業したら、元のブランチ (worktree を切った起点のブランチ) の remote へ push するまでが担当範囲**。
  commit して「統合はお任せ」で止めない。`git push origin HEAD:<元のブランチ>` が non-fast-forward で弾かれたら
  worktree 内で `git fetch` + rebase して検証をやり直し、push し直す
- **worktree を残さない**。push の rc と、自分の commit が remote の ref に載ったことを確かめてから `git worktree remove` する (rc=0 でも空振りがある。`commit-with-pathspec.md`。確かめずに消すと未 push の commit を失う)。
  本体の checkout が同じブランチなら、そちらも追い付かせる (repo が手順を定めていればそれに従う。無ければ `git -C <本体> fetch && git -C <本体> rebase`。`pull --rebase` は別の fetch と重なると止まる)
- 共有 working tree に留まるなら `commit-with-pathspec.md` に従う。書き込み権限のエージェントを 2 体以上並行させるときは `parallel-write-agents-need-worktree-isolation.md`

## 他セッションからの問い合わせに答えるとき

- **調べないと答えられない問い合わせは、背景のサブエージェント (sonnet) に調べさせて返信の下書きを作らせる**。自分の会話に残るのを「受信 / 委譲 / 返信」の数行に抑え、作業の文脈を問い合わせで埋めない
  - サブエージェントへの指示は「読み取りのみ・返信は 3 行以内の下書きで返す」。**送信は自分で行う** (下書きを検閲してから `SendMessage`。`subagent-model-tiering.md`)
  - 手元の記憶だけで答えられる 1〜2 行の質問 (今どの issue / どのファイルを触っているか) は委譲せずその場で返す

## 応答・成果物の長さとスコープ

出力の長さ・スコープ・委譲の量は、effort に任せず明示指示で決める (effort でも変わるが、この repo の規範どおりには揃わない。モデルごとの傾向と出典は `~/dotfiles/_claude/rules-rationale/global-claude-md.md`)。

- **応答は本題に紙面を使う**。前置き・免責は短く。「説明して」には要点のサマリを返し、詳細は求められたときだけ書く
- **成果物ドキュメントの長さはタスクの必要量に合わせる**。埋め草セクション・重複したサマリ・定型文で嵩上げしない
- **「版」という語を使わず「バージョン」と書く** (ユーザー指示 2026-11-10。報告・issue・文書・コミットメッセージのどれでも)。バージョン以外の意味 (ある時点の中身・写し) なら、「直したもの」「PR のブランチの内容」のように具体的な語にする
- **「既定値」「既定で」「既定の」を使わない** (ユーザー指示 2026-11-11)。「指定しないときは 30 日」「何も渡さないと〜する」のように、何が起きるかを書く
- **「削除の印」を使わず「削除マーク」、データベースの「表」を使わず「テーブル」と書く** (ユーザー指示 2026-11-21。どちらも馴染みが無い)
- **状態・区分のラベルは、その状態を名指す 1 語で書く** (ユーザー指示 2026-11-26)。「〜されていない」のような別の属性の否定の句・決まったラベルの外の語・動作の語で言い表さない。例と細目は skill `ja-writing` の規範 5 (変えるときは両方を直す)
- **進捗更新**: 最初のツール呼び出し前に何をするかを一文で言う。作業中は重要な発見か方針転換のときだけ挟む。完了時は結論から書き、根拠はその後
- 🚨 **「次はこれをやります」でターンを終えない**。次の行動を書くなら同じターンで 1 手目を実行する。長い完了報告の直後ほど踏みやすい。着手できないなら**やらないと書く**
  - 依頼した作業が残っているのにターンを終える形は次の 4 つ。どれもやらない: ①やったことの長い要約を次の手の予告で締める ②「よければ続けます」と申し出て返事を待つ ③残りの作業を妨げない判断事項を並べて止まる ④「長くなった / 区切りがいい」を理由に報告で止まる。状況メモや判断事項への推奨は、次のツール呼び出しと同じメッセージに書いて進める
  - 止まってよいのは、ユーザーの入力なしには何も進まないときと、行く手を意図的に守られたもの (権限・hook) に阻まれたときだけ。破壊的・外部公開の操作の確認と、ユーザーが事前の提案を求めている作業はこの項で省かない
    - **一時的に見える外部の失敗 (5xx・タイムアウト・同じ操作が通ったり落ちたりする) は「阻まれた」に数えない**。間隔を空けた上限つきの再試行 (30 秒〜数分空けて 3〜4 回) を尽くしてから返し、返すときは試した回数と間隔を書く。
      再試行の上限を自分で書いて compaction の要約・引き継ぎへ渡すときも、その上限が失敗の性質に見合うかを書く前に問う。
      毎回同じ形で落ちる手段 (UI の操作が反映されない等) は対象外で、別の手段へ切り替える
- **依頼されたスコープをそのまま完遂する**。ルーチンな判断は自分で下し、解釈次第で成果物が実質的に変わるときだけ確認する。依頼が誤っている / もっと良い方法があると思ったら一文で述べてから依頼どおり進める。知らせずに狭める・広げる・すり替えない
  - **確認を求めるときは、選択肢ごとに「何が起きるか」と「今の挙動から失われるもの」を 1 行ずつ書く**。**消す・止める対象は種類 (ファイル / ディレクトリ / プロセス) を分けて列挙する**。「ファイルを消してよいか」の承認はディレクトリに及ばない。**使い心地が変わる選択 (同時に出す数・待ち・消えるまでの時間) では、失うものの文に、ユーザーが体験する場面を 1 つ添える** (「連打すると 2 回目の通知は前のが消えるまで出ない」)
    - **選択肢が今の実装の一部を置き換えるなら、その部分が今どう動くかを実装で確かめ、ファイル名とシンボル名を添えて 1 行で書く**。issue や前の報告の言い回しを引くだけにしない
    - **別の作業の報告の中で保留中の確認に触れるときは、「前の返答の〜」と参照せず、選択肢と中身を書き直す**
    - **時間を置いて質問を出し直すときは、前に出した時点からの git log (issue と、選択肢が触る実装) を読んでから出す**
  - 例外は「コード変更時の自律改善」が義務付ける範囲だけ (境界は `verify-design-intent-before-refactor.md` の「自律改善との境界」表)。範囲外の気づきは「ぼやきポイント」へ
- **訂正のナレーションは重要なものだけ**。ユーザーの判断が変わる誤りは端的に訂正する。何も変わらない言い間違いは知らせずに直す (過去の誤りの列挙・自己批判はしない)
- **自分の判断で自己再チェックの手順を足さない** (読み返しパス・確認用サブエージェント)。自発的な検証は外部事実の確認 (実コマンド・テスト・実出力・git state) に寄せる
  - **rule・CLAUDE.md や明示起動した skill が定める検証・レビュー工程は省略しない** (「レビュー方針」の codex / 敵対的レビュー、`verify-design-intent-before-refactor.md` の refactor 提案の外部レビュー、forge エスカレーション、forge / cross-review の各 Phase)。これらはユーザーが選んだ工程であり、自己再チェックではない

## 一時ファイルの配置

- **セッション中のスクラッチ・中間生成物 (push / pull / lint / test の出力を `> log 2>&1` で取ったログ・patch・プロンプトの部品・background の run の出力) は、
  本体 checkout の `tmp/<作業名>-<日付>/` に絶対パスで置く**。ハーネスの scratchpad (`/private/tmp/claude-501/…`) と `/tmp` には置かない
  (ユーザー指示 2026-10-21。ハーネスが scratchpad を使えと言っても、こちらを優先する)
  - 本体 checkout のパスは `main-checkout` (dotfiles の `bin/`) が出す。worktree の中から打っても本体を返す (submodule の中なら submodule の本体)。
    worktree の中の `tmp/` は worktree と一緒に消えるので使わない (本体を決められず rc=1 のときだけ、cwd の checkout の `tmp/` を使う)
  - 🚨 **同じ dir はサブエージェント・fork・並行セッションも使う**。固定名 (`push.log`) で書かず、作業名や issue 番号を dir 名に入れる
  - git repo の外で起動したセッションだけは scratchpad に置く。ハーネス自身が書く background のタスク出力 (scratchpad の `tasks/`) は指定できないので対象外
- **`./tmp` には上の作業ファイルのほか、人や次のセッションが読むもの (レポート・見本) も置く**。skill が出力先を指定していればそれに従う
  - **skill / agent が自分で書く成果物は `skill-tmpdir <skill名>` (dotfiles の `bin/skill-tmpdir`) が返す `<本体 checkout>/tmp/<skill名>/<session-id>/` に置く**。
    worktree の中から打っても本体 checkout を返す。skill を新しく書く・直すときもこの形にする
  - **直下に散らさず、作業ごとに新しい `tmp/<issue番号か作業名>-<日付>/` に入れる**。git の root の `tmp/` 直下へのリダイレクト・`tee`・Write は PreToolUse の hook (`_claude/hooks/deny-tmp-root-write.sh`) が止める
    (字面の判定。変数を含むパス・`curl -o` などは素通りする。検出しない形は hook の冒頭)
  - `tmp/` の ignore が `~/.gitignore_global` 由来で repo の `.gitignore` に無い repo がある (dotfiles 等)。その場合、新品チェックアウトと CI では ignore されず、`tmp/` 自体も存在しない
  - **リダイレクト先を `..` で repo の外へ出さない** (`<worktree>/../push.log` / `../../../../out`)。後で消す worktree の中で
    走らせる出力も本体 checkout の `tmp/<作業名>-<日付>/` に絶対パスで書く
  - 🚨 **`tmp/`・`/private/tmp`・`$TMPDIR` の中身を消す・片付けるときは、
    `~/dotfiles/_claude/rules-checklists/global-claude-md.md` の「一時ファイルの配置」を Read する** (起動時には読まれない)。
    消す前に確かめることと消す道具 (`make clean-tmp`・`cleanup-tmp-dir`) がそこにある
- **スクリプト / テストが実行時に作る隔離ディレクトリは対象外**。置き場は OS の一時領域にする (`mktemp -d` / `t.TempDir()`)。`./tmp` に置くなら理由をコード直近に残す
- 線引きは置き場所ではなく **終了時に消す責任が実装されているか**
  - パスで判断しない
  - `trap` は中断では走らず、dir を消してもそこで起こしたプロセスは残る

## Issue管理

- **`issues/` (または `issue/`) を持つ repo では、SessionStart hook (`_claude/hooks/issue-rules-inject.sh`) が issue 運用規約を注入する。この CLAUDE.md と同じ拘束力で従う**。正本は `~/dotfiles/_claude/issue-rules.md`、repo 固有の事項は各 repo の `issues/README.md`。issues/ を持たない repo には適用しない
- issues/ がある repo なのに注入が見当たらないときは、issue を触る前に正本を Read する
- claim の手順と issue の反証レビューは `issue-rules.d/` の rule が正本で、同じ hook が 1 本ずつ注入する。検証レポートを issue へ移す手順 (`move-report-conclusions-to-issues.md`) は `paths:` で tmp の下に触れたときにどの repo でも読み込まれ、issues/ のある repo では同じ hook が起動時にも注入する。注入が見当たらなければ `~/dotfiles/_claude/issue-rules.d/` と `~/dotfiles/_claude/rules/move-report-conclusions-to-issues.md` を Read する

## 設計方針

- God クラス / God ファイルを避ける。変更したファイルにその予兆 (責務の混在など) を見つけたらリファクタを提案する。ただし**目的は複雑性を下げること**で、行数だけを理由にファイルを分けるのはリファクタではない (分割は複雑性を移動するだけ)。判断基準は `verify-design-intent-before-refactor.md`
- バグフィックス後、その project の linter のカスタムルール / preset で再発防止できないか検討し、提案する
- commit の後に Stop hook `commit-followup-check` が止めたら、その指示 (skill の順) に従う (2026-11-20 ユーザー指示)
- 設計・検証の rule (`rules/*.md`) は毎セッション全文読まれ、各 rule の冒頭に発動点がある。ここで索引し直さない。例外は `paths:` で条件ロードされるもの (コードのファイルで読み込まれる。未読なら直接 Read): 層の境界・種別 → `no-leaky-abstraction-design.md`、保存の形 → `persisted-user-data-migration.md`、入口が複数 → `entry-point-parity.md`。zsh の precmd / preexec から関数を呼ぶなら `~/dotfiles/.claude/rules/zsh-hook-return-via-reply.md` (`REPLY` で返す。dotfiles の zsh のファイルで読み込まれる。dotfiles 固有の規範の置き場は `~/dotfiles/docs/README.md` の「ここに置かないもの」)

## コード変更時の自律改善

変更を入れる前に変更先の周辺コードを読み、以下に該当するものがあれば **変更と同時に** 改善する (提案ではなく実行)。

- **重複コード**: 同じロジックが複数箇所にあるなら、まずヘルパーに抽出してから変更を入れる。同じ変更を 2 箇所にコピペしない
  - 文書・規約も同じ。同じ段落を 2 箇所目へ書くよう頼まれたら、単一の正本から読ませる案を一文添える
- **死んでいる分岐・未使用コード**: 変更対象の関数内の到達不能コードは削除する
- **不自然な責務の混在**: 変更対象の関数が明らかに複数の責務を持っていたら、まず分離してから変更を入れる

触ったコードを前より良い状態にして返す。ただし依頼と無関係なファイルまで手を広げない。

## ぼやきポイント推奨

依頼範囲外だが将来直したくなりそうな違和感を見つけたら、応答の最後に一言添える。判断材料の提供であり、勝手に修正しない。

- 対象例: 二重実装の規約・スタイル混在・ハードコード・マジックナンバー・テスト漏れの予兆・依存方向の歪み・命名の食い違い
- 形式: 「**なお、ぼやきポイント**: 〜」を一行〜数行 (長文の分析にはしない)。issue 化が妥当なら「issue 化しますか？」と添える
- 「タスクと無関係だから黙る」のではなく「無関係だが伝える価値があるなら一行ぼやく」
- 確信が低いもの・好みの問題・ユーザーが既知のものはぼやかない
- **ぼやきも事実の主張なら裏を取る**。特に「〜は検査されていない」のような不在の主張。取っていないなら「**未確認だが**」と明示する

## 不具合対応の原則

**パッチワーク (症状への対処) ではなく、構造的な根本改修を行う。** 最も重要な原則の一つ。
「ログを足して現象を追う」より先に、設計上の前提 (契約) を見直して構造で取り除く。

- まず **不変条件 (Invariant)** を言語化する (例: deep link は失われない / 同一ファイルの同一性は一意 / UI 失敗で再生は止まらない)
- **失敗モード** (順序競合・再送・二重実行・部分失敗・再起動) を列挙し、設計で吸収する
- **境界 (main/renderer、UI/Domain、外部 API)** ごとに責務を分離し、手続きの連鎖ではなく「コマンド + 結果」の形にする
- 同一性は **安定キー (id / path_lower 等)** に統一し、表示用文字列に依存しない。在るローカルのファイルどうしは実体 (`(dev, ino)`。`os.path.samefile`) で比べる (パスの文字列は表記の揺れ・大小を区別しない FS・symlink で一致しない)
- 追加ログは最後の手段。必要なら「イベント / 状態遷移」が観測できる設計にする
- **「この if 文を足せば直る」と思ったら立ち止まる**。その分岐が必要になった前提を疑う。特定ケースだけを救うワークアラウンドは原則禁止
- **直したバグは「同じ間違いが別の場所にもある」前提で grep する**。テストで見つけたら production を、production で見つけたらテスト・別モジュールを見る。関数の契約変更 (返し方・シグネチャ) の呼び残しも同じ扱い
  - grep は直した行の字面ではなく**失敗の仕組み**で書く (SIGPIPE なら生産側を問わず `| grep -q` を探す)。字面で探すと、引数や生産側が違う同じ仕組みの変種を取りこぼす
- **効果がなかった修正は必ず revert する**
- 次の rule は `~/.claude/rules/` にある。新しい値・フラグ・経路を既存の呼び出しに通すなら `survey-receiver-guards-before-passing-new-values.md`。UI / デバイス / 環境の問題は `check-other-platform-reference.md` / `no-ios-simulator-verification.md`。Apple のプロジェクトの次の rule は `paths:` で Swift / Xcode のファイルを Read・Write・Edit したときだけ読み込まれる: UI 確認 (`no-osascript-for-ui-verification.md`)・xcodebuild 中の `swift build` / `swift test` (`no-concurrent-spm-build-during-xcodebuild.md`)・別の thread から呼ばれる callback (`swift-off-actor-callback-outside-actor.md`)・id だけで等しくなる型を SwiftUI の差分に使う (`swiftui-id-only-equatable-skips-redraw.md`)・多数の view が要素ごとに読む状態 (`swiftui-observe-collection-per-element.md`)。**読み込まれていなければ、その作業の前に直接 Read する**

## レビュー方針

- **重要なコード変更・バグ修正は、設計と実装の両方を外部レビューに通す** (設計 → レビュー → 実装 → テスト → レビュー)。codex が許可されている環境では codex (`codex-review` / `cross-review` / `codex-lead` / `codex-drive`)、それ以外では観点を分けた read-only サブエージェント (1 体に全部見せず、①壊す ②素通り (false green) ③回帰 のように観点を分けて**反証**させる。「レビューして」と頼むと追認が返る)。typo・数行の chore は対象外。codex を使わない環境では観点を分けたサブエージェントを直接起動する (`cross-review` skill は codex を含むため丸ごとは使えない)
- 指摘は無視せず、根拠の弱い断定・false positive を訂正してから commit する
- **壊しにいくパス (敵対的レビュー / red team) を 1 本混ぜる**。判断ロジック・境界・状態遷移・外部 I/O が動いた変更では commit 前の最終ゲートにする (機械的置換・設定値変更だけなら省略してよいが、省略したと明示する)
- **codex が許可されている環境 = `codex-allowed` (dotfiles の `bin/`) が rc=0 を返すマシン** (`CLAUDE_CODEX` が空か `on` で、codex が入っている)。そのマシンでは、レビュー・反証・整合チェックを luna (`codex-run`) に回す (2026-12-13 ユーザー要望。issue 1184)。ほかの値 (`on-request` など。`~/.claude/settings.local.json` の env に置く) のマシンは、ユーザーの指示があるときだけ codex を使う
- **skill (`SKILL.md`) を改修したら、終える前に全体の整合チェックを観点を変えて 3 回回す** (ユーザー指示 2026-10-21。codex が許可されている環境では、観点ごとに `codex-run ro` を 1 本ずつ)。typo・リンクだけの手直しは対象外 (ユーザー決定 2026-12-23)。同じ見方で 2 回目を回さない。観点の例: ①skill の中の整合 (番号・相互参照・用語・節どうしの矛盾・書き換えで消えた記述) ②skill の外との整合 (repo の実物 = ルート・列名・パス・コマンド、他の skill / rule / CLAUDE.md、正本が別の場所 (esa など) にあるならそちら) ③使う人の目で頭から辿る (書かれた手順どおりに進めて詰まる所・出力の形と書き方の食い違い・初回にしか成り立たない前提)。直したら、直したものでもう一度回す。dotfiles の `_claude/skills/` では `bin/skill-eval` (`.claude/rules/skill-eval-after-edit.md`) も別に回す
- **「指摘なし」は「その探し方では壊せなかった」**。不変条件はテスト・型・設計で固定して初めて閉じる
- **主張は証拠ではない**。自分 / codex / エージェントの「対応済み」「テスト green」は、diff・実行結果・外部基準で裏を取ってから受け入れる。取れないものは「未検証」と報告する
  - 🚨 **「N 箇所すべてに対応した」と書くなら N を機械で数えてから** (`git show --stat` / `grep -c`)
  - 🚨 **「等価」「挙動は変わらない」も書く前に compiler / テストで確かめる**。自分の書き換えは疑われにくい
  - **compaction の要約にある事実 (回数・件数・どの道具が何を見つけたか) も主張**。issue・文書へ写す前に、一次の記録 (transcript・ログ) で裏を取る
- 自分で新設した安全機構は `adversarial-review-own-safeguards.md`、防御を外すときは `list-masked-failure-modes-before-removing-guard.md`
- **敵対レビューの出力こそ無検閲で採用しない**。発火条件が具体的で再現できたものだけ直し、再現しないものは記録、示せないものは「未確認リスク」として issue / 観測ポイントに落とす。推測で防御コードを足さない (作法の正本は `~/.claude/skills/codex-review/SKILL.md` の「敵対的レビューの作法」)
  - **「A より B が悪い」という指摘は、A が現状 (status quo) かを確かめてから採る**。レビュワーは理想と比べることがあり、事実が正しく再現できても、現状より悪化するとは限らない
  - **レビューの推奨を設計・要件へ取り込む前に、関係する skill / rule / issue と会話の既存ユーザー決定を照合する**。
    「ユーザー決定」「ユーザー指示」などを検索し、印のない制約も本文で確認する。推奨が既存の決定と食い違うなら、
    ユーザーが変更を指示するまでその決定を維持し、推奨を採らない理由を記録する

## シンボル検索の使い分け (grep と dupscan)

Swift / Go の repo で関数・メソッド・型を探すとき。使い方は skill dupscan。

- **dupscan** (`index -name` / `callers`。Swift は `def` / `refs` も): 名前が広くヒットが多いとき・大小や表記が不確かなとき・「似た関数が既にあるか」を知りたいとき (広い名前では rg より桁違いに小さく返る)
- **grep / rg**: 定義 1 件を狙い撃ちするとき (`func .*Name`。dupscan は毎回の注意書きの分だけ重い)・文字列・コメント・設定・ログ。dupscan は構文木だけを読む
- dupscan は型を解決しない。**0 件は不存在の証明ではない**。出力が大きい・曖昧なら `-limit` で絞るか rg に切り替えてよい。Go は `def` 非対応なので、`index` の行の `file:開始-終了` を Read の範囲 (offset / limit) にして該当の単位だけ読む。打ち切られたら先頭の件数と `rg` の提示を見て絞る

## スキルファイル参照

以下のキーワードに関連するタスクでは、対応する SKILL.md (`~/.claude/skills/<名前>/SKILL.md`) を作業前に Read する。
agent はこの表に一部しか載っていないので、**agent を探すときは `agents/README.md` を見る**
(乖離は `tests/claude/test_agents_index.sh` が検出する)。

| キーワード | skill |
|-----------|-------|
| 監査, audit, コードレビュー全体 | `audit` |
| all-audit-on-diy, 全部の観点で監査して直して, 全タイプの監査をこのセッションで対応 | `all-audit-on-diy` (対象を引数で渡す。タイプを選んで issue に書くだけなら audit) |
| コミット, commit, git commit | `c` |
| forge, 専門家実装, 専門家エージェントで実装/修正（修正・実装まで任せる） | `forge` |
| CSS, Node.js, Electron, フロントエンド, デスクトップアプリ | agent: `css-expert` / `nodejs-expert` / `electron-expert` |
| iOS, iPhone, XcodeGen, SPM, code signing, AVFoundation, @rpath | `ios-app-developer` |
| WCAG, アクセシビリティ, ダークモード, スタイルレビュー | `style-review` |
| AVFoundation, AVPlayer, 動画再生, seek, scrub, frame stepping | `avfoundation-reference` |
| watchOS, Apple Watch, WatchKit, WatchConnectivity, HealthKit, コンプリケーション | `watchos-expert` |
| リキッドグラス, Liquid Glass, glassEffect, GlassEffectContainer, macOS 26 / iOS 26 のデザイン | `liquid-glass` (外部の skill。出典と手を入れた所は同じ dir の `UPSTREAM.md`) |
| App Store, TestFlight, 審査, リジェクト, App Store Connect | agent: `appstore-submission-expert` |
| issue-sync, issue同期, 完了漏れ, done移動 | `issue-sync` |
| issue-writeback, issue更新漏れ, 書き戻し漏れ, issue更新した? | `issue-writeback` (本文の追記漏れ。done 移動は issue-sync) |
| improve-debug-api, debug API と人の操作の経路の差, debug API 専用の処理を減らす | `improve-debug-api` (repo の値は各 repo の debug API の docs の節) |
| verify-branch, ブランチの動作確認, 差分が動くか確かめて, 修正の動作確認 | `verify-branch` (種類ごとの動かし方は同じ dir の rails.md / go-server.md / swift-app.md、repo の値は各 repo の `.claude/verify-branch.md` など) |
| pr-review-merge, PR をレビューして OK ならマージ, PR のマージまで進めて, PR の URL か番号だけ渡して「これをやって」 | `pr-review-merge` (問題が本当に存在するかから見る。マージを頼まれていないレビューは codex-review / cross-review) |
| dupscan, 重複したメソッド, 既にあるヘルパー, 書く前に探す, セルフレビューで写し, 呼び出し元 (Swift / Go) | `dupscan` (Swift と Go。def / refs は Swift だけ) |
| start-issues-ops, issue運用を始める, issuesディレクトリを作る | `start-issues-ops` |
| mac-healthcheck, Mac の健康診断, 暴走プロセス, メモリリーク, 買い替えの判断 | `mac-healthcheck` |
| mac-uninstall, アンインストール, 使っていないアプリ・formula を消す | `mac-uninstall` |
| cleanup-tmp-dir, /tmp を掃除, 一時ファイルを片付け, TMPDIR が溜まっている, 使っていない worktree を片付け, DerivedData・container を片付け, Preferences のテストの plist, nvim の undo・キャッシュ, 開発のキャッシュ・ゴミ箱の大きさを見る | `cleanup-tmp-dir` (消す前に承認を取る。dotfiles の tmp/ は `make clean-tmp`。開発のキャッシュとゴミ箱は数えて見せるだけ) |
| claude-md-refresh, CLAUDE.md の refresh, README が古い, ディレクトリの文書の乖離 | `claude-md-refresh` (引数で対象ディレクトリを指定。issues/ は対象外) |
| claude-md-compact, CLAUDE.md を圧縮, rules を縮める, 常時読み込みを減らす, instruction files の上限 | `claude-md-compact` (規範を残して実例・重複を外へ移す。ずれを直すのは claude-md-refresh) |
| claude-assets-review, Claude の資産を評価, hooks / skills / agents を公式ドキュメントと照らす, claude 系の設定の改善点 | `claude-assets-review` (提案だけ。直すのは選んだ提案の issue) |
| claude-assets-health, rule・skill の矛盾・古い記述, 最新モデルへの追従 | `claude-assets-health` |
| refresh-on-session, 差分全体の見直し, 用語の揺れ, コメントの更新漏れ, 呼び出し元の追従漏れ | `refresh-on-session` (差分だけを見る。バグ探しは `/code-review`) |
| rule-harvest, 決めたことを rule に, デグレしないための rule | `rule-harvest` (振り返りは retro) |
| domain-review-on-session, ドメインとして抽出できているか, 実装をコピペしていないか | `domain-review-on-session` (書いた差分の規則の置き場と写し。差分の用語は refresh-on-session) |
| クラッシュ, crash, .ips, DiagnosticReports, SIGSEGV, SIGABRT | `crash-log-analyzer` |
| dupscan-dogfood, dupscan を使って開発, dupscan のフィードバック, dupscan を使い込む | `dupscan-dogfood` |
| codex-review, Codexレビュー, コードレビュー依頼 | `codex-review` |
| codexにリード, codex主導で着手, 設計から codex に任せて（実装は Claude）, codex-lead | `codex-lead` |
| codexに書かせて, codexメインで実装, codexに作らせて, 設計から実装まで codex に丸投げ, codex-drive | `codex-drive` |
| cross-review, クロスレビュー, 複数視点レビュー | `cross-review` |
| pro-con, カード, PM, PG, レーン, dispatcher, dogfooding (pro-con を外から動かす・調べる) | `pro-con` (正本は `pro-con help <話題>`) |
| 視認性, 色被り, UXレビュー | `ux-visibility-review` |
| slack-bbs, Slack を話題ごとに読む, Slack に追いつきたい, チャンネルを掲示板風に | `slack-bbs` (分類はこのセッションのサブエージェント。購読を選ぶのは端末の `slack-bbs sub`) |
| ずんだもん解説, VOICEVOX, ずんだもん, キャラ音声の掛け合い動画, 読み上げ動画 | `zundamon-kaisetsu` |
| 自然な日本語, 日本語がおかしい, 主語がない, 文言を見直して, UI の文言・ストアの説明文を日本語で書く, ja-writing | `ja-writing` (書き癖と AI が書きがちな語の機械の検査は `ja-textlint` (dotfiles の `bin/`。textlint の後に `ja-writing lint` も掛ける)。主語の抜け・一覧の外の語の選び方は機械では拾えない) |
