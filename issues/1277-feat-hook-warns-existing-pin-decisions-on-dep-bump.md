# 1277 (feat): 依存を上げる差に出た module の名前で、既にある「固定する・上げない」の決定を探して知らせる

起票日: 2027-01-02

## 概要

依存を 1 つ上げると、間接の依存も一緒に上がる。一緒に上がる依存について「固定する」「上げない」「測ってから別に判断する」と決めた記録が repo にあっても、
上げる依存の名前で探すだけでは見つからない (retro 1274 の「踏んだこと」の 2 と提案 1。ユーザーの承認 2027-01-02)。
go.mod の require の差に出た module の名前で issue と文書を探し、決定の行を知らせる hook を足す。止めない。

## 詳細

### 起きたこと (1263)

- bubbletea を v2.0.8 から v2.4.2 へ上げると、go.mod の差には、間接の依存の ultraviolet と、x/ansi も出た
- 747 は ultraviolet を上げるかを「全 TUI の見た目と速さの話なので、測ってから別に判断する」と決めていた (lipgloss を v2.0.5 に固定した段取りの中)。
  `src/mac-lan-manager/README.md` も、747 を指して同じ注意を書いていた
- 作業では bubbletea の名前で 713 と `docs/glogx-bubbletea-v2.md` を読んだだけで、ultraviolet の名前では探さなかった。747 の決定を読んだのは、go.mod を上げる commit を作った後だった

### 差に出た名前で探すと、何が出たか

bubbletea を上げた commit の 1 つ前の木で数えた。探した範囲は `issues/`・`docs/`・各 dir の `README.md` と `CLAUDE.md`。
決定の語は `固定|上げない|上げるか|据え置|見送|pin` の正規表現で、行の中身に当てた (ファイルの名前は照合に入れない。go.mod のコメントは数えていない)。

| 差に出た名前 | 名前のあるファイル | 名前と同じ行に決定の語がある行 |
|---|---|---|
| bubbletea | 97 | 18 |
| x/ansi | 43 | 6 |
| ultraviolet | 21 | 3 |
| terminfo | 1 | 0 |
| bitset | 0 | 0 |

ultraviolet の 3 行のうち 2 行が読み落とした決定だった: 747 の「ultraviolet を上げるかは…」の行と、`src/mac-lan-manager/README.md` の「lipgloss は v2.0.5 に固定する…(issue 747 の段取りの 2)」の行。
残りの 1 行は、608 がバージョンを下げる案を採らなかった記録だった。名前と決定の語で絞ると、読む量は数行で済んだ。

決定の語の `pin` は `spinner` にも当たる。ファイルの名前まで照合に入れると、22 行 (bubbletea) と 8 行 (x/ansi) になる。増えた行はどれも、名前に `spinner` を持つ 1 本 (766) のものだった。

### 同じ提案・決定が既に無いか

`issues/` の全体 (done・pending・epic を含む) を、依存を上げる場面の語 (依存を上げ・依存の更新・dependabot・`go get`) と hook・知らせの語で探した。同じ提案は無い。
近いものは 603 (x/ansi のバージョンが module ごとにずれる件) と 1154 (共有の module の利用者の一覧の検査) で、どちらも module どうしのずれを見る。既にある決定を探すものではない。

## 対応方針

| 決めること | 中身 |
|---|---|
| いつ出すか | go.mod が変わった直後。PostToolUse(Bash) でコマンドに `go get`・`go mod tidy`・`go mod edit` があるときと、PostToolUse(Write\|Edit) で `go.mod` を書いたとき。コマンドが失敗で終わっても go.mod は変わりうるので (`go get … && <検査>` の検査が落ちた形)、PostToolUseFailure(Bash) にも登録する (commit の後の hook と同じ)。作業ツリーの go.mod を HEAD と比べ、require の行が足された module と、バージョンが変わった module を挙げる (直接の依存も間接の依存も) |
| 何で探すか | module の path の全体と、短い名前。短い名前は host・組織の名前・末尾の `/vN` を落としたもの (`github.com/charmbracelet/x/ansi` → `x/ansi`、`charm.land/bubbletea/v2` → `bubbletea`) |
| どこを探すか | `issues/` の全体 (open・pending・waiting・done・epic)・`docs/`・各 dir の `README.md` と `CLAUDE.md`・go.mod のコメント |
| 何を出すか | 名前の近くに決定の語がある行を、ファイルの名前と行の中身で出す。module ごとに行数の上限を置き、超えた分は件数だけ出す。決定の語が近くに無い module は出さない |
| 止めるか | 止めない。additionalContext で知らせるだけにし、どんな失敗でも無音で rc=0 にする。同じ module は session に 1 回だけ出す |
| 置き方 | 探す本体は 1 つのスクリプトにして、hook はそれを呼ぶ。人も上げる前に手で打てる |

### 実装のときに決めること

- 決定の語を「同じ行」で見るか「前後の数行」で見るか。747 の決定は 1 つの項の 8 行にまたがっている
  (1 行目に「lipgloss を v2.0.5 に固定する」、2 行目に ultraviolet の名前、7 行目に「ultraviolet を上げるかは」、8 行目に「測ってから別に判断する」)。名前と同じ行で当たったのは 7 行目だけだった
- 差に出た module を要求している別の依存の名前 (`go mod graph` の逆向き) でも探すか。1263 では lipgloss は差に出ず、固定の決定は lipgloss の名前で書かれていた。
  今回は ultraviolet の名前でも当たったので、逆向きを引かなくても見つかった
- 直接上げた依存 (上の表の bubbletea の 18 行) も出すか。上げる本人が既に読んでいる記録が多く、出す量が増える
- どの go.mod を比べるか。`src/` の下に go.mod は 34 個あり、`cd src/<module> && go get`・`go -C <dir> get` の形もある。cwd の module だけを見ると外れる。作業ツリーで HEAD と違う go.mod を全部見る形 (`git diff --name-only HEAD`) が候補 (同じ module は session に 1 回だけ出すので、前に出した分は重ならない)
- 短い名前の決め方。`golang.org/x/sys` の短い名前は `x/sys` と `sys` のどちらにも読める。`sys`・`sync`・`term`・`tools` のような名前はふつうの語として本文に多く出る。path の終わりの 2 段を使う・一般の語になる名前は path の全体だけで探す、などを決める
- 決定の語の `pin` を語の境界で見る (上の `spinner` の例)
- 済んだ作業の記録と、今も生きている決定の見分け。この issue・1274・1263 が入った木で同じ数え方をすると、ultraviolet の当たりは 3 行から 9 行に増える (増えた 6 行は、どれもこの出来事の記録)。done の issue を後ろに回す・決定の行だけに印を付ける、などを決める

### 検出しない形

- 承認を求める文を書く時点。道具の呼び出しが無いので、hook は発火しない。実験の worktree で go.mod を先に上げていれば、その時点で出る
- Go 以外の依存 (この repo の `package.json` は `_claude/skills/ja-writing/textlint/` の 1 つ)
- module の名前を書かずに決めた記録 (「描画のエンジンは上げない」のような書き方)
- 字句で見つからない形の `go get` (変数・alias・スクリプトの中)。commit の後の hook (`inject-dupscan-candidates-on-commit.sh` と同じ入口) でも go.mod の差を見れば、commit の時点では拾える
- `go get … && git commit …` のように、1 本の Bash で commit まで打った形。hook が走る時点で、作業ツリーの go.mod は HEAD と同じになっている (上の項と同じく、commit の後の hook で拾える)

## 受け入れ条件

- [ ] go.mod の require の差に出た module の名前で、決定の行が出る (1263 の形の fixture: 間接の依存の名前で、「上げるかは別に判断する」の行が出る)
- [ ] 差に出ていない module の記録と、決定の語の無い言及は出ない
- [ ] 止めない (rc=0・deny なし)。repo の外・読めない go.mod・探す道具の不在、のどれでも無音
- [ ] 検出しない形をスクリプトの冒頭に書く
- [ ] 入口: スクリプトの `--help` と、依存を上げる手順を持つ文書 (`docs/glogx-bubbletea-v2.md` の「次に bubbletea を上げるときのチェックリスト」) からの 1 行

## 関連ファイル

- `_claude/settings.json` (PostToolUse の `Bash` と `Write|Edit`)
- `_claude/hooks/inject-dupscan-candidates-on-commit.sh`・`_claude/hooks/why-not-names-code-on-edit.sh` (知らせるだけの hook の前例)
- `docs/claude-mods.md` の「settings の hook との分担」(mod にするかは、ここの規約で決める)
- 1274 (この提案の出どころ。2027-01-02 に決着して done へ移した。この issue は継続)・747 (読み落とした決定)・713・1263

## 反証レビューの結果 (2027-01-02)

1279 と同じレビュー (opus の読み取りだけのサブエージェント 1 体) に通した。この issue への指摘は 4 件 (P2 が 3・P3 が 1)。どれも裏を取って反映した。却下は無い。

| 重さ | 指摘 | 反映 |
|---|---|---|
| P2 | 表の「決定の語がある行」は、bubbletea が 22 でなく 18、x/ansi が 8 でなく 6。ファイル名の `spinner` に `pin` が当たった行を数えていた | 表と本文の数を直し、`pin` を語の境界で見ることを足した |
| P2 | 設計の漏れ: 1 本の Bash で commit まで打つ形・どの go.mod を比べるか・コマンドが失敗したときの入口・短い名前の決め方 | 「いつ出すか」「実装のときに決めること」「検出しない形」に足した |
| P2 | この issue と振り返りが、次に探したときの雑音になる | 「実装のときに決めること」に足した |
| P3 | 数えた範囲に go.mod のコメントが入っていない | 断りを足した |

反証できなかった主張: ファイルの数 (97・43・21・1・0)・同じ提案と決定が既に無いこと。

## 進捗

- [x] 反証レビューと、指摘の反映 (2027-01-02)
- [ ] 実装
