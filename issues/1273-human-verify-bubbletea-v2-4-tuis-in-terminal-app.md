# 1273 (human): bubbletea v2.4.2 に上げた TUI を Terminal.app で触り、表示・キー・スクロールの体感を確かめる

起票日: 2027-01-02
期限: 2027-01-09

## 概要

1263 で、glogx・treefiler・mac-lan-manager・schedkeys の bubbletea を v2.0.8 から v2.4.2 に上げた。隔離した tmux の中の画面・キー・端末へ送る量は機械で比べた。
Terminal.app が実際に描く速さ (体感) と、tmux を挟まずに Terminal.app で直接起こしたときの表示・キーは確かめられていないので、人が触って確かめる。

## 人が要る理由

- 体感 (引っかかるか): 機械で取れたのは、tmux が外側の端末へ送るバイト数まで。Terminal.app がその量を描く時間は tmux の外にあって取れない。
  1069 では、1 行送りが約 199KB のときに「もっさりする」と報告があり、約 4〜6KB まで減らした状態を触って「スムーズになった」と返事をもらった。
  間の量 (約 54KB など) を触った返事は無いので、どの量から引っかかるかは分かっていない
- tmux の外の Terminal.app: 起動と終了のときに端末へ送る列が変わった (キーボード拡張の列と、終了のときの問い合わせ DA1)。tmux の中では tmux が答えるので、
  Terminal.app 自身の答え方は、Terminal.app の window で直接起こさないと分からない。GUI の window を機械で操作して確かめる手は、この repo では使わない

## 手順

### 0. 新しいビルドで動いているかを先に見る

glogx・treefiler・mac-lan-manager の launcher は、pull の後の最初の起動では前のバイナリで動き、裏で作り直す。新しいビルドになるのは、作り直しが終わった後の起動から。
schedkeys は起動のときにその場で作り直す。次の 4 つを 1 回ずつ起こして閉じる:

- glogx (prefix `g`)・treefiler (prefix `f`)・入力の予約 (prefix `m`。schedkeys)
- シェルで `mac-lan-manager`。glogx の `L` は glogx のバイナリに組み込まれた画面なので、`L` を開いても `src/mac-lan-manager/` のバイナリは作り直されない。
  `L` の画面のバージョンは、下の glogx の行で見る

その後に次を打つ (4 行とも `v2.4.2` と出れば新しいビルド):

```sh
for t in glogx treefiler mac-lan-manager schedkeys; do
  printf '%s: ' "$t"; go version -m ~/dotfiles/src/$t/$t | awk '$2 == "charm.land/bubbletea/v2" { print $3 }'
done
```

`v2.0.8` のままなら、少し待ってもう 1 回打つ (作り直しが終わっていない)。変わらなければ `~/dotfiles/src/<ツール>/.autobuild.log` を見る
(schedkeys はこの記録を作らない。その場で作り直すので、進み具合と失敗は起こした画面の stderr に出る)。

### 1. tmux の中 (いつもの使い方)

| 操作 | 期待 |
|---|---|
| glogx (prefix `g` か `C-g`): 一覧で `j` / `k` を押しっぱなしにする | 上げる前と同じか軽い (キーの反応は速くなっているはず) |
| glogx: 日本語の多い commit の diff と、issues viewer (`i`) の本文を `j` / `k`・`C-d` / `C-u` で送る | 引っかからない。表示が崩れない (行の右端の枠が欠けるのは、ZWJ でつないだ絵文字・肌色つきの絵文字・ハングルの字母を含む行だけ。1263 の「幅」) |
| glogx: log を `j` で 20 commit ほど進める | 引っかからない |
| treefiler (prefix `f`): 移動・プレビュー (`p`)・検索とヘルプを開いて閉じる | 引っかからない。表示が崩れない |
| mac-lan-manager (glogx の `L`。単体はシェルで `mac-lan-manager`): 一覧の移動と開閉 | 表示が崩れない |
| 入力の予約 (prefix `m`): メニューと一覧 | 表示が崩れない |
| シェルの pane で `glogx` を直接起こし (popup でない全幅)、日本語の diff を `j` で送る | 引っかかるかを見る。端末へ送る量がいちばん増えた使い方 (1 行送りで 0.3〜2.5KB → 7〜26KB) |

### 2. tmux の外 (Terminal.app の新しい window で、tmux に入らずに)

普段この形で使わないなら、飛ばしてよい。

| 操作 | 期待 |
|---|---|
| `glogx` を起こし、画面が出たらすぐ `q` だけを打つ (起こしてから 1 秒以内) | プロンプトがすぐ戻る (0.5 秒ほど待たされるなら、Terminal.app が DA1 に答えていない)。bubbletea が DA1 を送って返事を待つのは、端末への最後の問い合わせ (起動のときに送る) から 1 秒以内に終わるときだけなので、ほかのキーを打ってからの `q` では確かめられない (1263 の「終了時の返事待ち」) |
| もう 1 回 `glogx` を起こし、一覧で `j` / `k`・`C-d` を打ち、`d` で diff を開いて `Esc` で一覧へ戻り、最後に `q` で終わる | 表示とキーが tmux の中と同じ (一覧の上の `Esc` は glogx を終わらせるので、`Esc` は diff を開いた状態で打つ。一覧の上で打つと glogx が終わり、次の `C-d` がシェルに届く) |
| 終わった後、そのまま文字と矢印キーを打つ | 打ったとおりに出る (`^[[…u` のような列が混ざるなら、キーボード拡張が解除されていない) |
| `treefiler` でも同じ 3 つ (`Esc` はファイルを開いたタイルの上で打つ。木の上の `Esc` は終了) | 同じ |

## 期待と違ったら

- この issue に、ツール・操作・見えたこと (引っかかる / 崩れる / 待たされる) を書く
- 使えない重さ・崩れなら 1263 を open に戻す。戻す手は、1263 の「統合した中身」の commit 2 (7 module の go.mod / go.sum) と commit 3 (framebench) の revert
  (2 つは組で戻す。commit 3 は、v2.4.2 の側の ultraviolet にだけある関数を使う)。commit 5 (v2.4.2 に合わせた文書とコメント) も戻す。
  これで v2.0.8 に戻る。slack-bbs の移動は別の commit なので、そのまま残せる
- 全幅の pane のスクロールだけが重いなら、1263 の表の 3 つ目 (直した ultraviolet で統合する) が残っている

## 進捗

- [ ] 0〜2 を確かめる (人)
