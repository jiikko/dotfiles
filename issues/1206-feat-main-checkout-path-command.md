# 1206 (feat): 本体の checkout のパスを出すコマンドを作り、手順書と道具から呼ぶ

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

本体の checkout (worktree を足した元の checkout) のパスの求め方が、どの repo でも使う手順書と道具の 4 か所に、別々に書かれている。repo の形によって答えが食い違う。
パスを 1 行で出すコマンドを作り、4 か所から呼ぶ。

## 詳細

### きっかけ

別の repo の submodule として置かれた macOS アプリ (private repo) で、3 か所の求め方がどれも `.git/modules/…` の中を指した。
「fix(claude): 本体の checkout の求め方を、submodule でも成り立つ形に直す」で直したが、それぞれの文の中に submodule の場合分けを足した形で、求め方は 1 つになっていない。

### 今の 4 か所

| 場所 | 求め方 |
|---|---|
| `_claude/CLAUDE.md`「一時ファイルの配置」 | 文で説明。common-dir の親。`.git/modules/` の下なら `git --git-dir=<common-dir> rev-parse --show-toplevel` |
| `_claude/skills/codex-review/SKILL.md` の手順 2 (`<repo>`) | shell の `case`。どちらでもなければ `git worktree list` の 1 行目 |
| `_claude/skills/refresh-on-session/SKILL.md` の「作業ディレクトリ」 | shell の `case`。どちらでもなければ cwd の toplevel |
| `bin/skill-tmpdir` | common-dir の名前が `.git` ならその親。違えば common-dir の `core.worktree`。どちらも無ければ cwd の toplevel (worktree の中なら警告を出す)。返すのは本体のパスではなく、その下の `tmp/<名前>/<session-id>/` |

### 形ごとの答え (2026-12-22、git 2.52.0、一時の repo で実測)

`n` は普通の clone、`n/sm` はその submodule。`-wt` は `git worktree add` で足したもの。「文」は `_claude/CLAUDE.md` の説明のとおりに打った結果。

| 打った場所 | 文 | codex-review | refresh-on-session | skill-tmpdir |
|---|---|---|---|---|
| `n`・`n-wt` | `n` | `n` | `n` | `n` |
| `n/sm`・その worktree | `n/sm` | `n/sm` | `n/sm` | `n/sm` |
| `n-wt/sm` (worktree の中で取得した submodule) | ✗ `n/.git/worktrees/n-wt/modules` | ✗ `n/.git/worktrees/n-wt/modules/sm` | `n-wt/sm` | `n-wt/sm` |
| `n-wt/sm` に足した worktree | ✗ 上と同じ | ✗ 上と同じ | △ 打った worktree 自身 | `n-wt/sm` |
| `sep` (`git init --separate-git-dir` の checkout) | ✗ git の dir の親 | ✗ git の dir | `sep` | `sep` |
| `sep` に足した worktree | ✗ 上と同じ | ✗ 上と同じ | △ 打った worktree 自身 | △ 打った worktree 自身 (警告を出す) |
| `dot` (`--separate-git-dir=X/.git` の checkout) と、足した worktree | ✗ `X` | ✗ `X` | ✗ `X` | ✗ `X` |
| bare の repo に足した worktree | ✗ git の dir の親 | bare の repo (手順書が定めたとおり) | △ 打った worktree 自身 | △ 打った worktree 自身 (警告を出す) |

- ✗ は checkout ではない場所。ここへ `tmp/` を作ると、git の dir の中か、無関係な dir に書く
- △ は、worktree を消すと一緒に消える場所。本体が無い (bare)・git が本体の場所を持たない (`sep` の worktree) 形では、これより良い答えは無い。`n-wt/sm` に足した worktree だけは、本体を求められるのに求めていない
- `dot` は、git の dir の名前が `.git` なので、4 か所とも「親が checkout」と読み違える。`bin/skill-tmpdir` も警告を出さずに `X/tmp/` へ書く。
  打った場所が本体なら (`--git-dir` と `--git-common-dir` が同じ)、`--show-toplevel` で正しく求められる。足した worktree からは、`X` が checkout でないことを見分ける手がかりを git が残していない (`core.worktree` は空で、`git -C X rev-parse --show-toplevel` も `X` を返す)
- 普段の作業で通るのは上の 2 行で、4 か所とも合っている。3 行目は、submodule を持つ repo の worktree の中で submodule を取得して作業すると通る

## 対応方針

1. `bin/main-checkout [<dir>]` を作る (名前は仮)。`<dir>` (渡さなければ cwd) の本体の checkout の絶対パスを stdout に 1 行で出す
   - 求め方の元は `bin/skill-tmpdir` の実装にする (4 か所のうち、一番多くの形で合っている)。ただしそのまま移さず、打った場所が本体かどうかを先に見て、本体なら `--show-toplevel` を返す (`dot` の誤りが直る)
   - `dot` に足した worktree からは誤った答えを返す。見分ける手段が無いので、`--help` に書いて受け入れる
   - **本体を決められないときは、stdout に何も出さず rc≠0 で終わり、理由を stderr に出す**。代わりの場所で続けるかは呼ぶ側が決める (今は 4 か所で代わりの場所が違い、気づかないまま別の場所に書く)
   - 継承した `GIT_DIR` などは、`bin/skill-tmpdir` と同じく `bin/lib/git_location_env.sh` で外してから求める
2. `bin/skill-tmpdir` はこのコマンドを呼び、rc=1・3 のときだけ今と同じ代わりの場所 (cwd の toplevel か cwd) を使う。ほかの rc (コマンドが無い・動かない) では、別の場所へ書かずに止まる。
   利用者に見せる警告は今の 1 行のままにし、コマンドの stderr は重ねて出さない
3. codex-review と refresh-on-session は、`case` を消してコマンドを呼ぶ。rc≠0 のときの扱い (bare の repo なら `<repo>` に bare の repo を使う、など) だけを手順書に残す
4. `_claude/CLAUDE.md` は、求め方の説明をコマンドの名前に置き換える

### 着手のときに決めること (下の「結果」で決めた)

- `n-wt/sm` の扱い。git から見た本体はここだが、親の worktree を消すと一緒に消えるので、一時ファイルの置き場としては残らない
  - そのまま返す: `skill-tmpdir` の今の挙動と同じ。出力が消えうることを `--help` に書く
  - 親の本体の中の submodule (`n/sm`) を返す: 出力は残るが、`n/sm` は取得されていないことがあり、codex-review の `<repo>` (worktree を足す先) には使えない (git の dir が別)
- `~/dotfiles/bin` が PATH に無い環境で手順書を読んだときの扱い (`skill-tmpdir` を呼ぶ手順書は、今も同じ前提で書かれている)

### 対象にしないもの

- `bin/land`・`src/treefiler/Makefile`: 同じく common-dir の親を本体としている。dotfiles 自身 (普通の clone) でしか動かないので、形による違いが出ない
- common-dir を lock や集計の鍵に使っている箇所 (`src/serialrun/scope.go`・`src/pro-con/dispatcher/runner.go`・`_claude/hooks/lib/transcript_bash.py` など): 本体のパスは求めていない

## 受け入れ条件

- [x] 上の表の形を全部テストで作り、コマンドの答え (決められない形では rc≠0 と空の stdout) を確かめる
- [x] `tests/bin/test_skill_tmpdir.sh` が、期待値を変えずに通る
- [x] 4 か所が新しいコマンドを呼び、本体のパスを自分で求める形 (`git-common-dir`・`worktree list` の 1 行目・`core.worktree`) が残っていない。
      rc=1 のときの代わりの場所を決める所には、`--show-toplevel` (skill-tmpdir・refresh-on-session) と `worktree list` の 1 行目 (codex-review) が残る
- [x] 直した 2 つの skill で `bin/skill-eval` を回す
- [x] `_claude/CLAUDE.md`「一時ファイルの配置」と、skill を書くときに読む文書から、コマンドへたどり着ける

## 関連

- 774 (`skill-tmpdir` を作った issue。submodule と `--separate-git-dir` の扱いを決めた経緯がある)

## 反証レビュー (codex、2026-12-22)

指摘 7 件 (P1 1・P2 4・P3 2)。採った 6 件は本文に反映した。

- P1 (git の dir の名前が `.git` の `--separate-git-dir`) は一時の repo で再現し、表と対応方針に足した
- bare の repo に足した worktree で警告が出ない、という記述は誤りだった (実際は出る)
- 採らなかった 1 件: 表の `n-wt/sm` の codex-review のセルが、コードと合わない。打ち直すと、`git worktree list` の 1 行目が `n/.git/worktrees/n-wt/modules/sm` を返し、セルのとおりだった

## 結果 (2026-12-22)

「feat(bin): 本体の checkout のパスを出す main-checkout を作り、手順書と skill-tmpdir から呼ぶ」で入れた。使い方と終了コードの正本は `main-checkout --help`。

- `n-wt/sm` では、その場の submodule を返す。親の worktree を消すと一緒に消えることは `--help` に書いた。
  親の本体の submodule を返す案は、そこに submodule が取得されていないことがあり、worktree を足す先にも使えないので採らなかった
- PATH に無いとき: `skill-tmpdir` は止まり、refresh-on-session は root を空のまま使わずに止まる
- 名前が `.git` の bare の repo (`hub/.git` + `hub/wt`) では、`skill-tmpdir` の答えが `hub` から cwd の worktree (警告つき) に変わった。`hub` は checkout ではなく、ほかの bare の形と揃う
- 本体が消えた・動いた submodule の worktree では rc=1 で、そのことを理由に出す。相対の `core.worktree` の先が無いと git が設定も返さずに落ちるので、「設定が無い」と分けて読む
- 確かめ: 実装を壊す変異 14 本が、どれも狙ったテストで赤。`bin/skill-eval` は codex-review 3/3・refresh-on-session 1/1 で PASS (refresh-on-session は、rc の扱いを直した後にもう 1 回)

### 敵対的レビュー (codex、読み取りのみ) の指摘 6 件

- 直した 2 件: refresh-on-session が、コマンドが無い・bare の repo そのもののときも cwd の checkout へ進む / stdout が空かを見るテストが、改行だけの出力を見逃す
- issue の文を実装に合わせた 1 件: `skill-tmpdir` が、コマンドが無いときに止まる (対応方針 2)
- 採らなかった 3 件
  - `GIT_CONFIG_COUNT` で `core.worktree` を注入すると違うパスを返す: 打つと正しい答えだった。`GIT_CONFIG_COUNT` と `GIT_CONFIG_PARAMETERS` は `git rev-parse --local-env-vars` に入っていて、起動直後に外れる
  - codex-review の rc=1 の代わりの場所が、`--separate-git-dir` では git の dir になる: そこを `-C` に渡した `worktree add`・`worktree remove` は、どちらも rc=0 で通った
  - checkout のパスが改行で終わると、改行の欠けたパスを返す: そういう名前の checkout を作る場面が無い。実在したら、改行を含むパスを rc≠0 で断る
