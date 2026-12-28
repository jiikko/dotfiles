# 1184 (feat): codex (luna) を使う機会を増やす (codex-review の反証を 5 段に・opus のレビューを luna に・commit の後の自動レビュー)

起票日: 2026-12-13

## 概要

codex の枠が余っている (2026-12-13 の `ratelimit -source codex`: 5h 0% / weekly 2%、残り 6 日 13 時間)。luna を使う機会を増やす (ユーザー要望 2026-12-13)。

## 決めたこと (ユーザー決定 2026-12-13)

- codex-review の反証を、観点の違う 5 周にして毎回全部回す (R2 指摘の精度 / R3 見落とし / R4 回帰と仕様 / R5 状態・順序・環境 / R6 使い捨ての worktree での実験)。
  2026-12-10 の「反証 1〜2 周・3 周で打ち切り」を置き換えた。「同じ観点の run を並べない」は保つ
- このマシン (koji の開発機) では、codex はユーザーの指示があるときだけ使う (2026-12-02 の全面禁止を緩めた)
- luna の使用回数を増やして出力の品質を上げられる所があれば、ほかにも当てる
- codex-drive: 実装の競作 [2p] を外し、[D3] を luna の 3 周 + 集約、[3.6] を常に敵対的・直した後は収束まで (収束しなければユーザーへ) にした (同じ日の追加の決定。経緯は issue 369)

## 設計

- **codex が許可されている環境の定義を 1 か所にする**: `bin/codex-allowed` が rc=0 を返すマシン (`CLAUDE_CODEX` が空か `on` で codex が入っている。環境変数が無ければ settings.local.json を読む。知らない値は使わない側に倒す)。指示があるときだけ使うマシンは
  `~/.claude/settings.local.json` の env に置く (マシンごとの設定。dotfiles の settings.json には書かない)。正本は `_claude/CLAUDE.md`「レビュー方針」
- **Stop hook commit-followup-check**: 実装の commit なら、最初の段で codex-review を背景で起こす (`_claude/hooks/lib/commit_followup_check.py` の `codex_allowed`)。
  最初に置くのは、6 周の長い run を先に走らせ、その間に見直し・振り返り・rule-harvest を進めるため。md だけの commit では起こさない
- **R6 (実験の周)**: codex-run は read-only と review だけを扱うので、使い捨ての worktree (`<work>/exp`) で `codex exec -s workspace-write` を直接起こす。
  書いたものは `exp.patch` に残し、手順 6 で捨てる commit を作ってから worktree を外す (`git worktree prune` は repo 全体に効くので使わない)
- **台帳**: 周ごとの結果を `ledger.md` に合わせ、次の周に貼る (前の周の本文だけを貼ると、それより前の周の却下の根拠が落ちる)
  - → 2026-12-13 に変更: Claude (opus) が 6 周ぶんの本文を読む量を減らすため、Claude は周の出力を合わせない。各周は前の周までの出力をパスで読み、R6 の後の集約の run が台帳を作り、Claude は台帳と ID の欠けの機械の照合だけを見る (commit「台帳の書き写しをやめ、各周が前の周の出力を読み、集約の run が台帳を作る形にする」。codex-review の手順 4〜5、`templates/round-output.md`・`templates/ledger-merge.md`)
- **ほかに luna を当てた所**: rule-harvest の 5 観点の反証レビュー (観点ごとに `codex-run ro`)、skill を改修した後の 3 回の整合チェック (観点ごとに `codex-run ro`)

## 関連ファイル

- `_claude/skills/codex-review/SKILL.md` (手順 4〜6)
- `_claude/hooks/lib/commit_followup_check.py` / `tests/claude/test_commit_followup_check.sh`
- `_claude/CLAUDE.md`「レビュー方針」 / `_claude/skills/rule-harvest/SKILL.md` の 5 節 / `_claude/skills/codex-lead/SKILL.md` (周の数の参照)

## 進捗

- [x] Stop hook に codex-review の段 (wip(commit-followup-check): 実装の commit の最初の段で codex-review を背景で起こす)。
  `on-request` の判定を外す変異で、`CLAUDE_CODEX=on-request では codex-review の段を出さない` が落ちることを mutate-verify で確認 (rc=0)
- [x] このマシンの `~/.claude/settings.local.json` に `CLAUDE_CODEX=on-request` (repo の外。他の鍵は変えていないことを jq で比べた)
- [x] codex-review の 5 段の反証・rule-harvest・CLAUDE.md の判定 (wip(codex-review): 反証を観点の違う 5 周にし、rule-harvest と整合チェックも luna に回す)
- [x] 進め方に h ドメインの抽出・i 巨大化・j 性能・k 写しのメソッドを足し、R3〜R6 に割り当てた (2026-12-13 ユーザー要望。wip(codex-review): 反証レビューの指摘を直し、設計・性能・写しのメソッドの観点を足す)
- [x] skill-eval・整合チェック 3 回・反証レビュー (このマシンでは codex を指示なしで使わないので opus のサブエージェント)。
  観点を変えた 3 本 (skill の中の整合 / skill の外との整合 / 使う人の目で頭から辿る) と、直した差分への 4 本目を直列で回した (下の節)。
  `bin/skill-eval codex-review rule-harvest codex-lead codex-drive` は 4 つとも PASS (score=1。cross-review は eval のケースが無い)。worktree の `make test` は rc=0
- [x] land の後、本体の checkout で `codex-allowed -v` が「不許可: CLAUDE_CODEX='on-request' (~/.claude/settings.local.json)」を返す
  (このセッションは設定より前に起動したので環境変数を持たないが、ファイルから読んで不許可になる。2026-12-13)

## 残すもの (未実測)

- codex が許可されているマシンで、hook から codex-review の 6 周を通しで回したことはまだ無い (このマシンは on-request)。初めて回すときに次を見る:
  R6 の workspace-write が `/tmp` の下の `<tmp>` に書けるか / R6 の 2400 秒と `run_in_background` の Bash の上限 (2 本目の要確認 a) /
  luna の指摘の質が opus の 4 本と比べてどうか (issue 1163)

## 反証レビュー 1 本目 (opus。skill の中の整合・R6 のコマンド列・hook の判定) の結果

指摘 12 件・要確認 7 件。全部を同じ commit (wip(codex-review): 反証レビューの指摘を直し、…) で直した。却下はなし。

- 直した: R6 の「却下 (実験)」が採否の規則 (再現しないだけで却下しない) と矛盾 → 「再現せず (実験。入力 N 本)」にし、状態を変えない /
  R6 の変異に「変異の前に緑で走るか」が無い (sandbox の書き込みの拒否による赤を、変異の検出と数える) → 先に変異なしで走らせる /
  exp.patch に写した未コミット変更が混ざる → codex の前に write-tree で控えて差を取る / 未追跡だけの差分で git apply が落ちる → 空なら飛ばし、cpio で dir ごと写す /
  hook の codex 段と続く段が同じ tree を読み書きする → 読み取り用の worktree (`<work>/src`) を切って codex-run -C で読ませる /
  hook の文が 1 回で終わるように読める → 周の通知ごとに次の周を起こし、R6 まで終えてから報告すると書く /
  判定が hook と CLAUDE.md で別の値の集合 (0 / false) → 「空か on だけが許可」に揃え、知らない値は warn して使わない側に倒す (空白も strip) /
  テストの穴 (0・false・空白・番号の組み合わせ) → 1b に足した / ルール節と codex-lead の「コードを変更させない」と R6 の矛盾 → 例外を書いた /
  枠切れの後も次の周を起こす → 起こさない / 台帳に未確認リスクが無い・R6 が「指摘」を実験しない → 足した / gap の run が反証を通らない → 要確認で載せる /
  冒頭の説明 3 か所の追記漏れ
- 要確認を直した: `git -C <work>/exp` が本体の checkout に当たる経路 → toplevel を確かめてから add / `git worktree prune` が repo 全体に効く →
  使わず、捨てる commit を作ってから `worktree remove` / submodule の参照 → `--ignore-submodules` / chain の重複起動 → 走っていれば起こさない /
  複数の commit・任意の範囲 → repo ごとに「最も古い commit の親..最も新しい commit」を worktree で読む / codex が無いマシン → hook が PATH を見る・skill は疎通確認を 1 本
- 要確認だった「settings.local.json の env が hook に届くか」は、2 本目のレビューの指摘 1 で、届かない経路 (値を足す前に起動した session) が確定した。下の節で直した
- 変異 (mutate-verify。どれも rc=0 で狙った検査が落ちた): `on-request` の判定を外す / `shutil.which` の検査を外す / `strip()` を外す / 知らない値を許可の側に倒す

## 反証レビュー 2 本目 (opus。skill の外との整合) の結果

指摘 7 件・要確認 8 件。直したのは指摘 7 件と要確認 4 件 (b・c・d・f)、記録だけが 3 件 (a・e・g)、却下 1 件 (h)
(wip(codex-allowed): codex が許可されているかの判定を 1 つのコマンドに寄せ、2 本目のレビューの指摘を直す)。

- 指摘 1 (P1): 値を足す前に起動した session は `CLAUDE_CODEX` を持たず、空 = 許可と読んで、このマシンの on-request の決定を破る
  → 判定を `bin/codex-allowed` 1 つに寄せ、環境変数が無ければ `settings.local.json` の env を読む。hook と CLAUDE.md はこのコマンドを呼ぶ。
  このセッション (設定より前に起動) で `codex-allowed -v` が「不許可: CLAUDE_CODEX='on-request' (~/.claude/settings.local.json)」を返すことを確かめた。
  設定ファイルを読む経路を外す変異で、テストが落ちることを mutate-verify で確認 (rc=0)
- 指摘 2: `bin/land` が作業の worktree を消すと `git -C <repo> worktree remove` が落ち、登録が残る → `<repo>` を本体の checkout に固定し、外せたときだけ `<work>` を消す
- 指摘 3・4: R6 が sandbox の制約 (キャッシュへの書き込みの拒否・依存の準備・一時ファイルの置き場・kill の作法・残ったプロセス) を引き継いでいない → 足した。
  テストが sandbox で走らない repo では、変異を Claude 側の `mutate-verify` で当てる
- 指摘 5: cross-review の 4b と 4c が同じ `<work>` を使うと衝突する → 別の `<work>` を作る
- 指摘 6: rule-harvest の codex-run に上限・置き場・疎通確認が無く、枠の超過で聞かずにサブエージェントへ戻す → 揃えた
- 指摘 7: codex-drive の表に R6 の例外が無い → 足した
- 要確認 b (`approvals_reviewer = "auto_review"` で sandbox の外に出る可能性) → R6 に `-c approval_policy="never"` を付けた / c (R6 の枠切れを文言で探す) → log の最後の行で見る /
  d (tmp/ を ignore しない repo で、レビューの置き場を exp に写す) → pathspec で外した / f (diff の外部ドライバ) → `--no-ext-diff --no-textconv`
- 記録だけ (未実測): a `run_in_background` の Bash が 15 分で止まるという記述 (codex-drive の parallel-launch.md・codex-fanout の冒頭) と、
  R1〜R6 の 2400 秒の上限の組。R1〜R5 は 12-10 からこの形で回っている。止まる場面が出たら detach の形に直す
  → 2026-12-28 に測った: claude 2.1.358 (対話のセッション) では、`run_in_background` の 16 分の `sleep` が止められずに終わった。codex-drive と codex-fanout の記述をこの結果に合わせた
  (2026-12-13 から codex-drive の [D3] の周も同じ起こし方になった) /
  e codex が exp の中に入れ子の repo を作ると `worktree remove` が止まる (登録が残る。手順 6 は外せなければ `<work>` を消さずに報告する) /
  g luna が「自作の検査・ゲートの敵対的レビューは上位モデル」に入るか (issue 1163 で未実測)
- 却下: h「memory の索引の行が古い」→ 索引 (`MEMORY.md` の 6 行目) は 12-13 の内容に直っていた。レビューが読んだ時点の写しが古かったとみられる

## 反証レビュー 3 本目 (opus。使う人の目で 3 つの場面 (hook から・範囲の敵対的・未コミット変更) を頭から辿る) の結果

指摘 6 件・要確認 6 件。指摘 6 件と要確認 5 件 (a・b・c・d・f) を直し、e は黙って通る形だけを直した。却下はなし
(wip(codex-review): 3 本目のレビューの指摘を直す)。

- 指摘 1・2: `<repo>` を本体に固定した結果、`HEAD` や未コミット変更の基点が本体の HEAD に解決され、worktree で作業したときに別の差分・別の木を読む /
  未コミット変更のとき `<repo>` と `<対象の tree>` を控える段が無い → 手順 2 で、モードによらず `<対象の tree>`・`<repo>`・対象の tree で解決した sha の 3 つを控える
- 指摘 3: commit が対象でも R6 が未コミット変更を写す行を走らせる → 未コミット変更のときだけのブロックに分け、apply が失敗したら R6 を飛ばす
- 指摘 4: キャッシュの置き場 `<work>/exp.cache` が worktree の外で $TMPDIR の外 → `<work>/exp.tmp` の下へ。`GOFLAGS=-mod=mod` と依存の取得も書いた
  (workspace-write が $TMPDIR に書けるかは、codex のバージョンで未実測)
- 指摘 5: rule-harvest の判定が `CLAUDE_CODEX` を指したまま (codex-allowed を迂回する) → `codex-allowed` を指す
- 指摘 6: R6 の枠切れの読み方が無い → `codex-fanout` の `usage_limit_line` と同じ規則 (rc≠124・最後の `ERROR:` の塊が全部上限の行) を書いた
- 要確認 a (worktree が統合された後の対象の tree) → hook の文と手順 2 に「無ければ本体の checkout」/ b (repo ごとの起こし方・指摘を直した commit での連鎖) →
  repo ごとに 1 本ずつ直列、指摘を直しただけの commit では起こさない / c (無人の session で枠・疎通確認が通らない) → 段を飛ばして理由を報告 /
  d (gap の run の起こし方) → R1 と同じ起こし方を書いた / f (依存の準備) → Go のコマンドを書いた
- e (toplevel の比較が合わないと黙って通る) → 合わないときに echo を出し、R6 を飛ばすか `<work>` を残したと報告する形にした。
  このマシンでは `~/dotfiles` は symlink ではないので起きない (レビューが `readlink -f` で確かめた)

## 反証レビュー 4 本目 (opus。直した差分 (2 本目・3 本目の直し) にもう 1 周) の結果

指摘 4 件・要確認 7 件。指摘 4 件と要確認 6 件 (a・b・c・d・f・g) を直した。e は記録だけ (wip(codex-review): 直した差分への最後のレビューの指摘を直す)。

- 指摘 1・2 (P1): 3 本目で R6 の `TMPDIR` を `<work>/exp.tmp` にした結果、パスが 108 字になり、UNIX ソケットの上限 (macOS の sun_path は 104 字) を超えた。
  tmux の socket や `net.Listen("unix")` を使うテストが環境のせいで落ち、「確定 (実験)」の誤検出になる。さらにその dir は repo の中にあり、「repo の外」を前提にするテスト
  (`tests/bin/test_skill_tmpdir.sh` など) も赤くなる → `mktemp -d /tmp/cr6.XXXXXX` を `<tmp>` として控え、TMPDIR・キャッシュをその下へ置き、手順 6 で消す
- 指摘 3: 枠か疎通確認が通らないとき、hook の文は「飛ばす」、skill の冒頭は「聞く」 → skill の冒頭に「hook から来たときは聞かずに起こすのをやめて報告」を足した
- 指摘 4: 「統合されて無ければ」が逆の意味にも読める → 「統合されて既に消えていれば」
- 要確認 a: 依存の取得 (`go mod download`) が exp.base の後にあり、go.sum の変更が exp.patch に混ざりうる → exp.base の前へ移した /
  b: `env` が object でない設定 (`[]` など) を、許可として読んでいた → 警告して不許可。テスト s31e を足し、検査を外す変異で落ちることを確認 (mutate-verify rc=0) /
  c: `--help` に rc=2 が無い → 足した / d: 手順 6 の echo が rm の失敗も「外せていない」と言う → if で分けた /
  f: 設計の節が `git worktree prune` のまま → 直した / g: submodule では common-dir の親が checkout でない → 手順 2 に名指しした
- 記録だけ: e「指摘を直しただけの commit では codex-review を起こさない」と `adversarial-review-own-safeguards.md` §7 (直した差分にもう 1 周)。
  codex-review を起こさないだけで、§7 のレビューは妨げない (この issue でも 4 本目を opus で回した)

- 2026-12-21: 反証 5 周を毎回回す決定は、issue 1200 で「並列の検出 → 裏取りと実験の 1 周 → 集約」に置き換えた
