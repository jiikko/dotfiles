# 1192 (feat): cleanup-tmp-dir の worktree の数え方を 1 つのコマンドにする

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-19〜）

起票日: 2026-12-19

## 概要

skill `cleanup-tmp-dir` の「worktree の数え方と分け方」は手順を文章で持ち、走らせるたびに同じ bash を書き起こす。
issue 1119 (2026-12-02) で同じ指摘 (毎回 40 行ほどの bash を書く) を挙げ、ユーザーは「作らない。要るようになったら、この issue の詳細の節を出典に新しい issue を起こす」と決めた。
数え方は 2b143b257 (2026-11-12) で skill に入り、976091fbd (11-27) で通しで回した結果を足し、1119 (12-02) は「毎回」書くと記録している。2026-12-19 にも書き起こした (約 60 行) ので、少なくとも 3 回目以降になる。その条件に当たるとして起こす。作るかは改めてユーザーが決める。

## 詳細

### 2026-12-19 に書き起こしたもの

skill の手順をそのまま写した bash で、次を 1 件 1 行の TSV に出した。

- 根 (`~/src`・`~/dotfiles`) の下の repo を `find -maxdepth 6 -name .git -type d -prune` で挙げ、repo ごとに `submodule foreach --quiet --recursive` で submodule の checkout も足す (stderr の `fatal` を見て列挙が止まっていないかを確かめる)
- 各 checkout の `worktree list --porcelain` の先頭以外を拾い、同じ path を 2 回数えない (submodule の main と親の両方から見える)
- 1 件ごとに: 未コミットの変更 (`status --porcelain` の行数)・参照の無くなる commit (`rev-list --count HEAD --not --branches --remotes`)・途中の操作 (git-dir の下の `rebase-merge` など 6 種)・lock・`index` の mtime・中で動くプロセス (`lsof -d cwd -Fpcn` を 1 回取り、path と一致するか path + `/` で始まるもの)・`du -sh`
- skill の規則どおりに候補・別に聞く・実体の無い登録・残す (理由つき) に分ける
- 別に、根の下の `.git` ファイルで `gitdir:` が `/worktrees/` を含み実体の無いもの (登録の無い残骸) を探す

30 repo・54 checkout で、候補 3・実体の無い登録 1・残す 18 だった。

### 書き起こしで起きやすい誤り (道具にすると一度で済む)

- zsh で glob を書くと、無マッチが NOMATCH でコマンドごと落ちる (skill は `bash -c` を指示している)
- `submodule foreach --recursive` は入れ子の 1 つで失敗すると後ろを列挙しない
- プロセスの照合を前方一致だけにすると、名前の続く隣の worktree を巻き込む
- `gitdir:` が相対 path のとき、`.git` ファイルの dir から解決しないと在るものを残骸に数える

## 対応方針 (案)

- tmpclean にサブコマンド (`tmpclean worktrees -json`) を足し、上の数え方と分け方を返す。消すのは今までどおり repo の道具 (`bin/wt remove` / `git worktree remove`) に任せ、承認も skill が取る (tmpclean は数えるだけ)
- skill の「worktree の数え方と分け方」は、判定の規則の正本を道具の側に移し、skill には呼び方と読み方を残す
- 受け入れ条件: 上の「起きやすい誤り」の 4 つを、それぞれ fixture の repo で落ちる形にしたテストで固定する。1119 の 3 が求めた「列挙した repo と submodule の数・失敗した枝・走査が完了して 0 件と未完了の区別」を出力に出す
- 似た道具との分担: umbrella の `bin/wt` の `list` / `stale` が DIRTY・UNIQUE・7 日の候補の判定を持つ (1 repo ずつ・`wt create` で作った worktree だけ。SKILL.md も `bin/wt list` を参照している)。tmpclean に足すと判定が 2 か所に分かれるので、`bin/wt` の判定を呼ぶか、規則を 1 か所に寄せるかを着手時に決める
- 作らない場合の代わり: 書き起こした bash を skill の付録に置く案は採らない (判定の規則が skill の文章と付録の 2 か所になる)

## 関連

- issue 1119 (done): 同じ指摘と「作らない」の決定。この issue はその再提起の条件に当たる
- skill `cleanup-tmp-dir` の「worktree の数え方と分け方」

## 進捗

- [ ] 作るかをユーザーが決める
- [ ] 作るなら実装・テスト・skill の書き換え
