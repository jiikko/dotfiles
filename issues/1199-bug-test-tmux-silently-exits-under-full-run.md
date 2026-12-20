# 1199 (bug): test_tmux.sh が全体の run でだけ terminal-features の検査で黙って落ちる

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

`tests/tmux/test_tmux.sh` が `make test` の全体の run でだけ、terminal-features の検査で理由を出さずに落ちる (2026-12-20 に `make test` 11 回のうち 3 回)。
原因はテストの書き方ではなく、テストが起こした tmux のサーバが落ちていたこと。tmux 3.7b は、**zoom 中の window に作った floating pane が消えると
サーバごと落ちる**。テストの split が起こす toast (after-split-window の hook) が、テストの zoom の後に floating pane を作っていた。
同じ形は普段使いのサーバでも起きうる (toast と agent panel が zoom を見ずに floating pane を作る)。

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
`new-pane` で floating pane (2 秒で抜ける) を作る。テストは split の直後に `resize-pane -Z` で zoom・unzoom する。負荷で toast が遅れて zoom の間に作ると、
2 秒後にその pane が抜けてサーバが落ちる。落ちる時刻が後の段 (reload・terminal-features) に重なると、そこで止まる。

### 普段使いのサーバへの影響

- toast: zoom 中の window で、別の pane が抜ける (pane-exited の hook) と toast が floating pane を作り、2 秒後に抜けて落ちる
- agent panel (`scripts/tmux_agent_panel.sh`): zoom 中の window へ切り替えると panel を作り、次の切り替えで kill-pane して落ちる
- 普段使いのサーバで実際に落ちたかは確かめていない (今日のクラッシュレポートはどれもテストのサーバの寿命 約 3 秒の形)

## 対応方針

1. 検査を、読めないときに理由 (show・reload の rc と stderr、サーバの状態) を出して落ちる形にする
2. floating pane を作る入口を lib (`scripts/lib/tmux_float_geometry.sh`) の `tt_float_new_pane` 1 つに寄せ、zoom 中の window には作らない。
   判定と作成は `if-shell -F '#{window_zoomed_flag}' '' "new-pane …"` で 1 回の tmux の呼び出しにする (分けると間の zoom で同じ形になる)。
   引数は tmux の二重引用符の語に escape する (`\` `"` `$`)
   - toast は zoom 中なら出さない (装飾の通知なので)
   - panel は作らずに on の状態を残し rc=0 で返す。zoom を解いても、次の window の切り替えまでは出ない
3. tmux を上げたら最小の再現を回し、落ちなくなっていれば判定を外す (lib のコメントに手順を書いた)

採らなかった案: テストの conf で toast を止める (テストは緑になるが、普段使いのサーバが落ちる形が残り、検出する手段も消える)。

## 関連ファイル

- `tests/tmux/test_tmux.sh` (terminal-features の検査)
- `scripts/lib/tmux_float_geometry.sh` (`tt_float_new_pane`)・`bin/tmux-toast`・`scripts/tmux_agent_panel.sh`
- `tests/tmux/test_float_new_pane.sh` (隔離したサーバ)・`tests/tmux/test_tmux_toast.sh`・`tests/tmux/test_agent_panel.sh` (stub)
- `docs/macos-health-check.md` (tmux のクラッシュの記述)

## 進捗

- [ ] 本文の反証レビュー (codex。push を先にする指示があったので、本文を commit してから回している。訂正は別の commit にする)
- [x] 実装 (fix(tmux): zoom 中の window に floating pane を作らず、tmux 3.7b のサーバが落ちる形を断つ)
- [x] テストと変異。変異 6 本は全部が狙ったケースで赤:
  - lib の判定の条件を常に偽にする → test_float_new_pane.sh の「zoom 中の window」(サーバが落ちることもテストが再現した)
  - `$` の escape を外す → 「引数が変わった」(`$HOME` が展開された)
  - 空の配列の展開を `"${target[@]}"` に戻す → 「対象を渡さない形 (/bin/bash の set -u)」(unbound variable)
  - toast の `[ -n "$pane_id" ] || exit 0` を外す → test_tmux_toast.sh「zoom 中: 作っていない pane の id を記録した」
  - panel の `[ -n "$pid" ] || return 0` を外す → test_agent_panel.sh「toggle on (zoom 中)」
  - test_tmux.sh で terminal-features を読む前にサーバを止める → 「terminal-features を読めない (reload の前): show -s が rc=1」(黙って抜けない)
- 並べて回した負荷: 直す前の test_tmux.sh を 8 本 × 4 周 (32 回) で全部緑。落ちたのは後片付けの後で、判定には出なかった
- [ ] make test: 直した木の 1 回目は test_tmux.sh を含めて tmux のテストは緑、lint の 2 つ (sleep の印・コメントの issue 番号) が赤 → 直した
