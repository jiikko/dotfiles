# 1199 (bug): test_tmux.sh が全体の run でだけ terminal-features の検査で黙って落ちる

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`tests/tmux/test_tmux.sh` が `make test` の全体の run でだけ、terminal-features の検査で理由を出さずに落ちる (2026-12-20 に `make test` 11 回のうち 3 回)。
原因はテストの書き方ではなく、テストが起こした tmux のサーバが落ちていたこと。tmux 3.7b は、**zoom 中の window に作った floating pane が消えると
サーバごと落ちる**。テストの split が起こす toast (after-split-window の hook) が、テストの zoom の後に floating pane を作っていた。
同じ形は普段使いのサーバでも起きえた (直す前の toast と agent panel は zoom を見ずに floating pane を作っていた)。

## 詳細

### 黙って落ちる形

`tf_count` が `show -s terminal-features 2>/dev/null | grep -c .` で件数を数えていた。サーバが居ないと show が失敗し、`grep -c` が 0 件で rc=1 を返し、
`set -euo pipefail` の下でコマンド置換の代入 (`tf_before=$(tf_count)`) ごと抜ける。直後の「読めない」の文に届かず、stderr に何も出ない。

### 観測 (2026-12-20)

- 失敗の記録 (`~/.cache/dotfiles-test-fails/log.tsv`) と `make test` のログ: 18:40 (load 26)・20:17 (load 213) に失敗。どちらも直前の段 (reload で root の C-f が外れる) は通っていた
- 検査を直して (show と reload の rc・stderr とサーバの状態を出す) `make test` を 3 回回すと、3 回目で落ち、`conf の reload (1 回目) が rc=1: server exited unexpectedly`。
  `list-sessions` は `no server running`、socket のファイルは残っていた (正常な終了ではない)
- `~/Library/Logs/DiagnosticReports/tmux-*.ips` が 3 回の失敗と同じ時刻 (18:39・20:17・21:34) にある。親は launchd (= daemon になったサーバ)・寿命 約 3 秒。
  スタックは `layout_destroy_cell` / `layout_close_pane` ← `server_destroy_pane` (pane の出力が EOF) の SIGSEGV・SIGABRT
  (malloc: pointer being freed was not allocated)。並べて回した負荷 (test_tmux.sh を 8 本 × 4 周、全部緑) の 21:04 にも 5 件あり、
  こちらは `window_unzoom` ← `window_remove_ref` (後片付けの kill で window を消すとき) で落ちていた。テストの判定より後に落ちたので緑だった
- `docs/macos-health-check.md` の「`tmux-*.ips` (寿命 約 3 秒・親は launchd)…どこが立てたサーバかは未特定」は、この形 (テストのサーバ) と合う

### 最小の再現 (conf を読まない隔離したサーバ。tmux 3.7b)

`new-session` → `split-window -d` の後に、順を変えて `new-pane -d -x 30 -y 3 -X 100 -Y 40` (floating pane) を作る:

| 順 | 結果 |
|---|---|
| floating pane を作る → 抜ける | 生きている |
| floating pane を作る → zoom → 抜ける / kill-pane | 生きている |
| zoom → floating pane を作る → 抜ける | **落ちる** (4 回中 4 回) |
| zoom → floating pane を作る → kill-pane | **落ちる** (2/2) |
| zoom → floating pane を作る → unzoom → 抜ける | **落ちる** (2/2) |
| zoom → floating pane を作る → 別の session を作ってから元の session を kill | 生きている (2/2) |

zoom 中に作った floating pane だけが、消えるときにサーバを落とす。

### テストで起きていた順

`split-window -d` が after-split-window の hook で `run-shell -b tmux-toast` を起こす。toast は非同期で、オプションを読み、幅を測ってから
`new-pane` で floating pane (2 秒で抜ける) を作る。テストは split の後に `show-options` を 2 回呼んでから `resize-pane -Z` で zoom し、
その後は zoom したまま進む。負荷で toast が遅れて zoom の後に作ると、2 秒後にその pane が抜けてサーバが落ちる。落ちる時刻が後の段
(reload・terminal-features) に重なると、そこで止まる。

この順は推定で、toast の pane を作った時刻は記録していない。推定の根拠は次の 3 つ:
最小の再現 (zoom の後に作った floating pane だけが落ちる)・3 回の失敗とクラッシュレポートの時刻の一致 (21:34 は診断を出した run の中で、
`server exited unexpectedly` と同じ時刻)・lib の判定を外す変異で test_float_new_pane.sh がサーバの落ちる形を再現したこと。
クラッシュレポートには socket の名前が無いので、レポートから落ちたサーバを名指しすることはできない。

### 普段使いのサーバへの影響 (直す前)

- toast: zoom 中の window で、別の pane が抜ける (pane-exited の hook) と toast が floating pane を作り、2 秒後に抜けて落ちる
- agent panel (`scripts/tmux_agent_panel.sh`): zoom 中の window へ切り替えると panel を作り、次の切り替えで kill-pane して落ちる
- 普段使いのサーバで実際に落ちたかは確かめていない (今日のクラッシュレポートはどれもテストのサーバの寿命 約 3 秒の形)
- 直した後も残る経路: tmux の既定のキー (`prefix *` など。issue 377 に記録) で、zoom 中に手で floating pane を作る形。lib を通らないので防げない
- 上流: tmux の CHANGES では 3.7c で「floating pane を作る前に unzoom する (クラッシュの回避)」、3.8 で「zoom 中の pane を消すときのクラッシュ」が
  直っている。Homebrew には 3.8a がある (2026-12-20 の `brew info tmux`)。手元は 3.7b

## 対応方針

1. 検査を、読めないときに理由 (show・reload の rc と stderr、サーバの状態) を出して落ちる形にする
2. floating pane を作る入口を lib (`scripts/lib/tmux_float_geometry.sh`) の `tt_float_new_pane` 1 つに寄せ、zoom 中の window には作らない。
   判定と作成は `if-shell -F '#{window_zoomed_flag}' '' "new-pane …"` で 1 回の tmux の呼び出しにする (分けると間の zoom で同じ形になる)。
   引数は tmux の二重引用符の語に escape する (`\` `"` `$` `~`。`~` は先頭にあるとホームのパスに展開される。改行は二重引用符の中ならそのまま届く)。
   if-shell -F は、条件を評価した後に選んだコマンドを同じ client の command queue の直後に入れて続けて実行する。別の client の zoom が
   間に入らないことは tmux のソースで確かめていない (分けるより窓が狭いことまでは言える)
   - toast は zoom 中なら出さない (装飾の通知なので)
   - panel は作らずに on の状態を残し rc=0 で返す。zoom を解いても、次の follow (window の切り替え・session の切り替え・attach) までは出ない
3. tmux を 3.7c 以上に上げたら最小の再現を回し、落ちなくなっていれば判定を外す (lib のコメントに手順を書いた)。上げるかは別に決める
   (`brew upgrade tmux` の後、普段使いのサーバは kill-server で起こし直すまで古いまま)
4. lib の外で new-pane を呼ぶ形は test_float_new_pane.sh の静的な検査が落とす

採らなかった案: テストの conf で toast を止める (テストは緑になるが、普段使いのサーバが落ちる形が残り、検出する手段も消える)。

## 関連ファイル

- `tests/tmux/test_tmux.sh` (terminal-features の検査)
- `scripts/lib/tmux_float_geometry.sh` (`tt_float_new_pane`)・`bin/tmux-toast`・`scripts/tmux_agent_panel.sh`
- `tests/tmux/test_float_new_pane.sh` (隔離したサーバ)・`tests/tmux/test_tmux_toast.sh`・`tests/tmux/test_agent_panel.sh` (stub)
- `docs/macos-health-check.md` (tmux のクラッシュの記述)

## 進捗

- [x] 本文の反証レビュー (codex luna-max。push を先にする指示があったので、本文を commit してから回した。訂正はこの後の commit):
  - P1 直す前の状態を現在形で書いていた (toast と panel が zoom を見ずに作る) → 過去形にし、影響の節に「(直す前)」を付けた
  - P2 テストの順の因果はコードだけでは確定しない・テストは zoom を 1 回だけ (unzoom しない) → 推定と根拠 3 つ、レポートから落ちたサーバを名指しできないことを書いた
  - P2 lib を通らない経路 (tmux の既定のキーで手で作る) と、上流の修正 (3.7c・3.8) → 「直した後も残る経路」「上流」を書いた
  - P2 if-shell -F の「間に zoom が入らない」は言い過ぎ・escape が先頭の `~` と改行を扱わない → 言い回しを弱め、escape に `~` を足した (実測で、先頭の `~` はホームのパスに展開されていた)。改行は tmux 3.7b では二重引用符の中でそのまま届いた (改行の escape を外す変異が緑のまま通り、escape は要らなかった。テストの引数には改行を残した)
  - P3 panel は window の切り替えだけでなく session の切り替え・attach の follow でも作り直す → 本文を直した
- [x] 実装 (fix(tmux): zoom 中の window に floating pane を作らず、tmux 3.7b のサーバが落ちる形を断つ)
- [x] テストと変異。変異 6 本は全部が狙ったケースで赤:
  - lib の判定の条件を常に偽にする → test_float_new_pane.sh の「zoom 中の window」(サーバが落ちることもテストが再現した)
  - `$` の escape を外す → 「引数が変わった」(`$HOME` が展開された)
  - 空の配列の展開を `"${target[@]}"` に戻す → 「対象を渡さない形 (/bin/bash の set -u)」(unbound variable)
  - toast の `[ -n "$pane_id" ] || exit 0` を外す → test_tmux_toast.sh「zoom 中: 作っていない pane の id を記録した」
  - panel の `[ -n "$pid" ] || return 0` を外す → test_agent_panel.sh「toggle on (zoom 中)」
  - test_tmux.sh で terminal-features を読む前にサーバを止める → 「terminal-features を読めない (reload の前): show -s が rc=1」(黙って抜けない)
- 並べて回した負荷: 直す前の test_tmux.sh を 8 本 × 4 周 (32 回) で全部緑。落ちたのは後片付けの後で、判定には出なかった
- [x] 続きの直し (fix(tmux): tt_float_new_pane の escape に先頭の ~ と改行を足し、lib の外の new-pane を検査で止める / refactor(tmux): 要らなかった改行の escape を外す) への変異 3 本:
  - `~` の escape を外す → 「引数が変わった」と「/bin/bash で引数が変わった」(先頭の `~root` が展開された)
  - 改行の escape を外す → 緑のまま (改行は二重引用符の中でそのまま届く。escape を外した)
  - toast の作成を `tmux new-pane` の直接の呼び出しに戻す → 「lib の外で new-pane を呼んでいる」
- [ ] make test: 直した木の 1 回目は test_tmux.sh を含めて tmux のテストは緑、lint の 2 つ (sleep の印・コメントの issue 番号) が赤 → 直した
