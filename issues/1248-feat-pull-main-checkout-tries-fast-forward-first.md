# 1248 (feat): 本体の pull は、rebase の前に早送りを試す

起票日: 2026-12-30

## 概要

`scripts/pull_main_checkout.sh` は、本体に未 commit の変更があると、取り込む差分に関係が無くても止まる。早送りで済むときは、先に早送りする。
[1246](done/1246-retro-lsof-ja-and-outside-files-2026-12-29.md) の 9 から (ユーザーの承認 2026-12-30)。

## 詳細

- スクリプトは lock の中で `git fetch` と引数なしの `git rebase` を打つ。rebase は、追跡しているファイルに未 commit の変更が 1 つでもあると始めない
- `bin/land` は push の後にこのスクリプトを呼ぶ。止まると rc=4 になり、本体の pull と worktree の削除が残る。1246 の作業では 2 回止まった。どちらも、取り込む差分は、未 commit の変更のあるファイルに触れていなかった
- 2 回とも、同じ lock を取って `git merge --ff-only origin/master` を打てば済んだ
- [370](done/370-retro-codex-drive-sandbox-and-ledger-2026-09-13.md) の反省 1 も同じ形で、「次に同じ形を踏んだら追記を再検討する」として閉じている

一時の repo で測った結果 (2026-12-30):

| 本体の状態 | `git rebase` | `git merge --ff-only @{upstream}` |
|---|---|---|
| 取り込む差分に無関係な未 commit の変更 | rc=1 | rc=0。変更は残る |
| 同じ変更がステージ済み | rc=1 | rc=0。ステージも残る |
| 取り込む差分が触るファイルに未 commit の変更 | rc=1 | rc=1。何も変わらない |
| 🚨 取り込む差分が触るファイルを、ステージせずに消してある | rc=1 | rc=0。**消したファイルが新しい中身で戻る** |
| 本体だけの commit があり、upstream も進んでいる | rc=0 | rc=128。何も変わらない |
| 本体が upstream より進んでいるだけ | rc=0。無関係な未 commit の変更があれば rc=1 | rc=0 (`Already up to date`) |
| 🚨 `git am` の途中 | rc=128 | rc=0。HEAD が動き、`git am --abort` が元へ戻さなくなる |

ステージ済みの削除と rename、衝突や `rebase` / `merge` / `cherry-pick` / `revert` / `bisect` の途中、`index.lock`、untracked の衝突では、早送りも今の形と同じく止まり、何も変わらない (2026-12-30 の反証レビュー)。

## 対応方針

- lock の中で fetch した後に、`git merge --ff-only @{upstream}` を打つ。rc が 0 でなければ、今の `git rebase` へ進む
- 🚨 `fetch && { 早送り || rebase; }` の形にする。`fetch && 早送り || rebase` だと、fetch が落ちても rebase が rc=0 で終わり、`bin/land` は pull できたと読む
- 早送りを試さずに今の `git rebase` へ進む場面を 2 つ置く: 未 commit の削除 (`git diff --name-only --diff-filter=D`) が、取り込む差分のファイルと重なる / `git am` の途中 (`rebase-apply` がある)
- 早送りが断られた理由の文は、rebase も落ちたときだけ出す (本体だけの commit があるときの早送りの失敗は、正常な分岐なので出さない)。`-c advice.diverging=false` を付ける。付けないと `git merge --no-ff` を勧める文が混ざる
- `git reset --hard` と stash を使わないのは今のまま
- upstream が force push で巻き戻されたとき、今の rebase は消えた commit を本体からも落とすが、早送りは残す。master に force push はしない前提で受け入れ、冒頭に 1 行書く
- 冒頭の説明 (rebase を使う理由) と、`.claude/rules/worktree-per-session.md` の説明 (「upstream へ rebase する」) も直す

## 受け入れ条件

- [ ] 無関係な未 commit の変更があっても、rc=0 で進み、変更が残る (`tests/scripts/test_pull_main_checkout.sh` に足す)
- [ ] 取り込む差分が触るファイルに未 commit の変更 (削除を含む) があれば、rc≠0 で、HEAD と変更がそのまま残る
- [ ] 本体だけの commit があり、upstream も進んでいれば、今と同じく rebase する
- [ ] fetch が落ちたら rc≠0 (今のテストには、このケースが無い)
- [ ] 同じ checkout で別の `git fetch` が走っていても止まらない。🚨 今のテストの 3 は、最新になった本体で始まるので、早送りを入れると rebase を 1 度も通らずに緑になる。
  毎回、本体だけの commit があり upstream も進んだ状態から始める形に直す。予備の経路を `git pull --rebase` に戻したものが赤くなることを確かめる (反証レビューの測定では、この状態から始めると 11/20 で止まり、今のテストと同じ形では 0/20)。
  upstream は、fetch の輪を回す前に進めておく。輪の間に進めると、fetch どうしの `cannot lock ref` で今の形でも止まる

## 対象にしないもの

- `make pull`・`bin/mp` (素の `git rebase`) と glogx の pull (`git pull --rebase`)。人が結果を見ながら打つ入口で、止まっても後段が残らない

## 関連

- [1216](done/1216-bug-pull-main-checkout-fetch-head-race.md): `pull --rebase` をやめて、fetch と rebase に分けた。早送りも remote-tracking の ref を読むので、直した競合は戻らない (分岐した状態から 20 回で 0 回。反証レビュー)。このスクリプトの lock を通らない pull との同時実行は、試していない

## 進捗

- 未着手 (2027-01-01 の時点で、`scripts/pull_main_checkout.sh` は fetch の後に `git rebase` だけを打つ)
- 2027-01-01: また同じ形で止まった。textlint を上げた統合 (`bin/land`) の段 6 が rc=1 で止まり、land は rc=4 で worktree を残した。
  未 commit の変更は `_claude/settings.json` だけで (別のセッションで保存した `/model` の選択)、取り込む 5 ファイルに触れていなかった。
  同じ lock を取った `git merge --ff-only @{upstream}` で追従した。設定のファイルの中身と更新時刻は、前後で同じだった
