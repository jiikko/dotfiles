# tuikit

glogx の issues viewer から切り出した端末 UI 部品集 (一覧 → 詳細の遷移・演出・幅計算)。**描画フレームワークに依存しない** (bubbletea v1/v2 どちらでも使える。`caret` と `termsync` だけ例外)。使い方・遷移パターン・不変条件の正本は README.md。

## パッケージの地図

README.md の「パッケージ」表が正本 (各パッケージの中身と使いどころ)。要約:

- `termwidth` — 表示幅の単一情報源。行を幅で切る・揃えるときは必ずここを通す
- `widthenv` — 幅モデルが支持しない環境変数の検出
- `termcaps` — 外側の端末 (tmux の中ならクライアント) の機能の問い合わせと、同期出力が使えるかの判定
- `termcolor` — tmux の中で 24bit の色を書き出してよいかの判定 (bubbletea の色の判定の補い)
- `sgr` — 基本の ANSI 色・装飾
- `anim` — 開閉演出 (`Transition`)・進捗 (`Elapsed`)・数行スクロールの glide 演出
- `spinner` — 回る印の字形とコマの選び方 (`Frame` / `At`。tick の回し方は各画面)
- `tickchain` — 描き直しの tick を 1 本に束ね、今の tick より早く要るときだけ張り直す (周期が状態で変わる画面の tick)
- `layout` — 画面合成 (`ComposeDrawer` / `CoverFromRight` / `Panel` / `Overlay` / `Scrollbar` 等)
- `confirm` — y/N 確認ダイアログ
- `lineedit` — 1 行入力欄 (readline 風編集キー)
- `caret` — 入力欄キャレットの端末カーソル (bubbletea を import する。もう 1 つは `termsync`)
- `termsync` — 外側の端末が同期出力を持たないとき、bubbletea に同期出力を使わせない Program の設定 (bubbletea を import する)
- `editor` — 実ファイルを $VISUAL/$EDITOR/nvim で開くコマンド
- `foreground` — 端末の前面の確かめ・取り戻しと、端末を子へ渡す `Exec` (`tea.ExecProcess` の代わり)
- `toast` — 右下に数秒出る通知スタック
- `markdown` — markdown 本文を幅で整形するレンダラ
- `highlight` — diff / コードのシンタックスハイライト
- `gutter` — 本文の左の行番号の溝 (nvim の number)
- `hintfit` — 最下行のキーの案内を幅に収める (入らない項目を落とし、抜ける手段は残す)
- `listnav` — 一覧・本文のカーソル移動・スクロール窓の計算
- `framebench` — フレームをレンダラ込みで測る計測の道具 (部品ではない。ultraviolet を import する)
- `cmd/termwidth` — シェルから表示幅を測るコマンド (`bin/termwidth`。部品ではない)

## 消費者

- glogx (issues viewer 本体)・pro-con・schedkeys・ratelimit・treefiler・mac-lan-manager・slack-bbs が replace で取り込む (`grep -l 'github.com/jiikko/dotfiles/src/tuikit =>' src/*/go.mod`。ブロック形式の `replace ( … )` も拾うため `replace` を前置しない)
- restartable は replace を使わず擬似バージョンで固定する (`go install …@<版>` で入れられるようにするため。
  `src/restartable/README.md`)。tuikit の変更は、restartable の go.mod のバージョンを上げるまで届かない
- schedkeys は `caret` / `lineedit` / `listnav` / `sgr` / `termwidth` を使い、`toast` だけは別実装 (理由は schedkeys の `toast.go` の冒頭)
- 🚨 tuikit を import するパッケージのテストは TestMain で `widthenv.ExitIfUnsupported()` を呼ぶ (`tests/scripts/test_widthenv_guarded.sh` が見る)

## 部品を足す・語彙や見た目の決まりを変えたら

- **`docs/glogx-ui-guide.md` (TUI ガイド) を同じ変更で直す**。キーの語彙 (§2・§7)・確認の案内 (§4)・通知 (§9)・
  「どの見た目をどの部品で出すか」の地図 (§9) の正本はあちらで、ここと README は API の正本。部品だけ足すと、
  次に画面を作る人がガイドを読んでもその部品に辿り着けない (ガイドのチェックは §10)

## ビルド・テスト

- `make -C src/tuikit lint` / `test` / `demo` (vhs で gif 再撮影)
- `examples/listdetail`, `examples/toast` — `go run ./examples/...` で実速度のデモを触れる

## 詳しくは

- README.md 全体 (遷移のパターン各種のコード例・使う側の約束・不変条件を守る仕組みの表・デモの撮り方)
