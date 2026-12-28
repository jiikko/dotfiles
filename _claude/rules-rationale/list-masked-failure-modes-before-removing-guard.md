# 冗長な防御を外すときは、それが「マスク」していた failure mode を先に列挙する — なぜ・実例

ルール本文: `~/dotfiles/_claude/rules/list-masked-failure-modes-before-removing-guard.md`（`~/.claude/rules/` に link され、毎セッション起動時に読まれる）。
この文書は起動時には読まれない。ルールの根拠・起源・実例を保存し、ルールを疑う・改訂する・却下するときに読む。

## なぜ (obaket issue 544、2026-08-26 の実測)

upload の宛先重複を `stat` で事前確認する preflight があった。SMB では wire 自身が
`FILE_CREATE` で同じことを強制するので、**preflight は重複**していた。「冗長だから外す」の
判断自体は正しかった。

見落としたのは、preflight が同時に **「adapter が `options.overwrite` を wire へ流し忘れても
同名 upload を止める」マスク**でもあったこと。外した結果:

- `SMBAdapter.uploadFileStreaming` の **引数 1 個だけ**が silent overwrite (= データ消失) を
  防ぐ状態になった
- しかもその引数は **落としてもコンパイルが通る**。呼び出し側 (`WriteOptions.overwrite`) と
  ライブラリ側 (`SMBClientSession.upload(overwrite:)`) の **両方の既定値が危険側の `true`**
- 敵対的レビューは `overwrite: options.overwrite` → `overwrite: true` の **1 トークン変異**で
  **CI が完全に green のままデータが消える**ことを実証した

**自己レビューでは最後まで出なかった観点**で、独立した 3 観点のレビューのうち **2 本が到達**した
(= 一人では見えにくいが、視点を変えれば見えるタイプの穴)。

## 発動点を「置換」へ広げた起源 (obaket 695, 2026-09-02)

eager proxy を lazy wrapper に置き換えたとき、旧実装の `onTermination { consumer.cancel() }` を引き継がず、
push 型 source の producer Task が生き残った。「外す」と自覚していなかった (置換のつもり) ので本ルールが発動せず、
変異 4 本 all red の後に敵対レビューが出した。

## 「統合・移設で comment を書き換えるとき」を足した起源 (obaket 831 / retro 984, 2026-09-27)

4 target の copy を正本 1 つに統合したとき、codex が comment を要約して書き直し、3 ファイルで「なぜそうしないか」が消えた
(「共有 stub を『書けるが何も起きない』形に拡張しない (God 化する)」「`executorPreference` を渡すのは Core の決定論 harness だけ」
「この default は production module のコンパイル時の強制を弱めない」)。lint もテストも緑で、削除側と並べた diff の精読でしか見つからなかった。

## 本文から移した実例 (2026-09-28 の prompt-audit。本文は規範だけにするため)

- retro 376
- retro 413: 4 つ外れて > 全テストは緑のまま。見つけたのは敵対レビュー 3 周
- obaket 875 / retro 974: 設計レビュー 2 周では出ず、実装後の敵対レビューで出た
- 実測 2026-09-04 av1ify: 旧関数と一緒に消えた KSH_ARRAYS の注意書きと同じ罠を、新実装で敵対レビューに P1 として指摘された

## 本文から移した実例 (2026-10-30。常時読み込みの字数を減らすため、rule の本文の括弧書きから移した)

- obaket retro 1106: validate を build の差し替えより前へ移しかけ、不正になった設定の旧 build が cache に残る形になった

## 本文から移した実例 (2026-11-08。常時読み込みの字数を減らすため、本文の括弧書きから移した)

- esa-cli issue 014: sync の排他の鍵をパスの文字列から実パスに置き換えたら、リンクを指し直された同じ文字列の 2 本が取れた

## 「同じ種類の張り直しを 2 回やったら作り替える」を足した起源 (obaket retro 1516, 2026-11-14)

obaket issue 1514 で、HTTP の transport と Storage の client 3 つを、5 つの段階 (1a・1b・2・3・4) に分けて SwiftPM の target へ移した。
target を足すたびに、パスや名前で対象を決めている検査 (gate の走査の根・SwiftLint の `included`・層の境界の scanner・SwiftLint の fixture のパス・
rule の paths) を列挙して張り直した。レビューで見つかった漏れは、段階 1a が scanner (新しい target を走査しない)、1b が文書の test target の一覧、
3 と 4 が SwiftLint の fixture のパス (どちらも新しいサービスのパスが無い)。張り直しの形ごとに分けると次のとおり:

- 名前の規約で拾う形にしたもの (段階 2 で、SwiftLint の `included` と scanner を `Obaket<Service>API` で拾う形に変えた): 段階 3・4 で漏れの指摘なし。
  ただし変えた時点で、scanner の glob と禁止 import の正規表現が 1 文字ずれていて、レビューで見つかった (規約で拾う形は、規約に合わない名前を
  エラーを出さずに外す。本文には入れていない。入れるなら「拾った対象を期待と照合する検査を付ける」の形になる)
- 足し忘れると落ちる形のもの (走査の根の一覧。分類の無い dir があると gate 4 本が落ちる): 漏れなし
- 列挙のまま残したもの (fixture のパス・文書の一覧): 段階 3 と 4 の 2 回とも fixture が漏れた

`Package.swift`・Xcode の scheme・TSan の対象・`.dupscan.json` も段階ごとに手で足す列挙のまま残っている (足し忘れたときに落ちるかは確かめていない)。

列挙は毎回やり直す作業なので、回数に比例して漏れる。規約で拾う形にすると列挙そのものが要らなくなり、足し忘れると落ちる形にすると
漏れが検査の赤として出る。本文の「次もあるなら」は、最後の 1 回と分かっているときに作り替えを求めないための条件。

## 検査を黙らせるのも防御を外す操作 (2026-11-18, dropbox-player retro 228)

main を ESM へ移した後、常に exit 1 になった module-boundary の lint を、前提を直さずに warning モード (違反を出しても exit 0) へ落とした。
戻す条件も期限も無く約 6 か月そのままで、その間は `make lint` のたびに誤検知 (起票時点で 224 件) を出し、本物の違反でも CI が落ちない状態だった。

## 本文から移した実例 (2026-11-20。claude-md-compact で、常時読み込みの本文の括弧書きから移した)

- 移設・改名・可視性の変更が名前・パッケージ・可視性に掛かった検査を外す項: retro 815
- 同じ種類の検査の張り直しが 2 回続いたら作り替える項: obaket retro 1516
- テストを module の境界を越えて移す項: vlc-multi-video-player retro 561
- 常に失敗する検査を黙らせる項: dropbox-player retro 228 (前提のずれで warning にした lint が 6 か月そのままだった)

## 判定の述語を狭めるのも、鍵の置き換えと同じ (2026-11-28, dotfiles retro 1121)

dotfiles issue 1110 で、codex-fanout の利用上限の判定の events 側を「events のどこかの error / turn.failed の行に上限の語」から
「最後の文に上限の語」へ狭めた (上限の文の後に別の原因が続く run を上限と読まないため)。旧い述語では上限になり新しい述語ではならない形
(具体的な error の後に、汎用の文だけの turn.failed) を着手前に挙げず、敵対的レビューで 2 周続けて「回帰」として出た。
最後は未実測の仮説 (codex は最後の error の文を turn.failed に写す) に立つと決め、`src/codexevents/errortext.go` の冒頭に再提起の条件を書いた。
着手前に旧新の差を並べていれば、仮説に立つかの判断を 1 周目のレビューの前にできた。

## 鍵を値として受け取る側も読み手に数える (2026-12-16, dropbox-player retro 251)

dropbox-player issue 249 で、読み込みの監視の持ち主の鍵をスロット番号から player 要素へ置き換えた。列挙したのは監視の側 (タイマー・記録) だけで、
同じ番号を引数で受け取る link のタイムアウトの取り消し (`onTimeout({ slotIndex })`) を数えていなかった。前はタイマーが始めたときの slot を握っていたので
番号は正しかったが、player に付けた後は「今居る位置の番号」になり、swap の後に別のロードを取り消す退行を入れた。敵対的レビューの 2 周目で見つかった。

## 回数の上限を見る検査は、数える行の一部を移すと緩む (2026-12-23, swift-smbee retro 0329)

swift-smbee issue 0326 で、`SMBClientSession` の upload 3 つに共通する前後の処理を `performUpload` へ抽出した。
`SMBClientSessionIncarnationShapeTests` は、メンバーごとに `liveSession` を読む回数を数え、2 回以上なら落とす。操作の途中で再接続が済むと、
2 回目の読み取りは新しい接続を返し、古い handle をそこへ送ってしまうため。
最初の 1 回を `performUpload` へ移すと upload の回数は 0 回になり、守っていた形 (本体の中でもう 1 回読む) を書いても 1 回なので通った。
テストは全部成功したままで、抽出の後の反証レビューが見つけた。`performUpload(` の呼び出しも 1 回と数える形に直し、もう 1 回読む行を入れると落ちることを確かめた (`48bdf62`)。

## 検査を前にも足すと、手前で終わっていた経路も検査を通る (2026-12-28, swift-smbee retro 0352)

swift-smbee issue 0351 で、`smbcli put` は、サーバへ接続する前にも送る元を開いて確かめるようになった。元からある検査は送る処理の中に残した。
前は接続の失敗か「飛ばす」で終わっていた打ち方も検査を通るので、終了コードが 3・4・5 (接続の失敗など) や 0 (飛ばす) から 1・2 に変わった。
名前付きパイプでは、開く所で書き手を待つようになった。「飛ばす」場合に待つことは着手のときに気づいていたが、1 つの打ち方の話として残し、
同じ理由で変わる経路を挙げなかった。接続に失敗する場合も待つと分かったのは push の後で、開く前に種類を見て断る形へ直した。
待ちの最悪値と、待つ間に持っているものの挙げ方は、`survey-receiver-guards-before-passing-new-values.md` の「新しい待ち」の項にある。

同じ作業で、元からある項 (失敗の経路で走らなくなる処理) の例も出た。手元の一覧の読み取りを `mkdir` の前へ動かすと、失敗したときに `mkdir` の行が出なくなり、
Linux の error だけでは、どのディレクトリで失敗したのか分からなくなった。error に場所を足した。
