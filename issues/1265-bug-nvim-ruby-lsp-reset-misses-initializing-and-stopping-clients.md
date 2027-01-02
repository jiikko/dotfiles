# 1265 (bug): :RubyLspReset が、初期化の途中のクライアントと、止まりかけのクライアントを取りこぼす

起票日: 2027-01-02

## 概要

Ruby の LSP を選び直すコマンド (`:RubyLspReset`。本体は `nvim/lua/dotfiles/lsp.lua` の `M.ruby_reset`) は、Ruby のクライアントを止め、
止まったことを確かめてから選び直す。クライアントが次の 2 つの状態のときに、その確認をすり抜ける。

| 場面 | 結果 |
|---|---|
| 1. サーバが initialize に答える前に選び直し、担当のサーバが変わる | 2 つのサーバが同じバッファに attach したまま残る (rubocop の診断が二重に出る) |
| 2. ruby_lsp のクライアントが 2 秒で止まり切らず、選び直しの後の担当も同じ root の ruby_lsp になる | 選び直しの後、どちらのサーバも attach しない |

どちらも、1262 (起動確認の終了を待たない形にした変更) の反証レビューの 3 周目が見つけた。1262 の変更の前の実装でも同じ結果になるので、1262 では直していない。
起きる頻度は分かっていない (本物のサーバが初期化と停止にかける時間を測っていない。下の各「起きる条件」)。

## 詳細

### 1. 初期化の途中のクライアント

- 再現した並び (偽のサーバ。initialize の応答に 1.5 秒かかる): プローブが rc=1 で solargraph が起きる → 0.4 秒後 (初期化の途中) に `M.ruby_reset()` → 今度のプローブは rc=0 → ruby_lsp も attach する。
  バッファには solargraph と ruby_lsp の両方が attach したまま残った (2027-01-02。nvim 0.12.5 の `--clean --headless`。1262 の変更の前の実装と後の実装で 1 回ずつ、同じ結果。レビューは v0.12.0 でも同じ結果を見ている)
- 理由: `vim.lsp.get_clients({ name = … })` は、initialize の応答を受ける前のクライアントを返さない (runtime の `lsp.lua` の `lsp.get_clients`。絞り込みに `filter._uninitialized or client.initialized` がある)。
  `vim.lsp.enable(name, false)` は、その関数で止める相手を決める。`M.ruby_reset` が止まったかを数える処理 (`running`) も同じ関数を使う。
  初期化の途中のクライアントは止められず、数にも入らないので、選び直しは待たずに進み、初期化が済んだ solargraph がそのまま attach する
- 起きる条件: サーバが起きてから initialize に答えるまでの間に選び直し、かつ選び直しで担当が変わること。本物の solargraph・ruby-lsp が initialize に答えるまでの時間は測っていない。
  335 の記録には「初回だけ composed bundle の構築で数分」とある。その数分が initialize に答える前に入るなら、ruby_lsp を初めて起こす project では窓が長い (未実測)
- 二重 attach は、`M.ruby_reset` の直上のコメントが「先に止めてから選び直す」理由として挙げている状態そのもの

### 2. 2 秒で止まり切らないクライアント

- 再現した並び (偽のサーバ。shutdown の応答に 3 秒かかる): ruby_lsp が attach 済み → `M.ruby_reset()` → 2 秒待っても止まらず、`false` を返す → 新しいサーバは起きない →
  止まりかけのクライアントが約 1 秒後に終了し、バッファにはどちらのサーバも残らない (2027-01-02。nvim 0.12.5 の `--clean --headless`。1262 の変更の前の実装と後の実装で 1 回ずつ、同じ結果)
- 理由: ruby_lsp の設定の `reuse_client` (nvim-lspconfig の `lsp/ruby_lsp.lua`) は、名前と root が同じかだけを見て、クライアントが止まりかけかを見ない。
  選び直しの後の `vim.lsp.start` は、新しいサーバを起こさずに、止まりかけのクライアントへバッファを attach する。
  `reuse_client` を包んで記録すると、選び直しの後の呼び出しは `true` を返し、そのときのクライアントは `client:is_stopped()` が真だった
  (2027-01-02。nvim 0.12.5 では変更の前後の実装で、v0.12.0 では変更後の実装で確かめ、どれも同じ)。設定に `reuse_client` が無いときに nvim が使う判定 (runtime の `lsp.lua` の `reuse_client_default`) は、`client:is_stopped()` のクライアントを使い回さない。
  `nvim/lua/dotfiles/lsp.lua` は ruby_lsp の `reuse_client` を上書きしていない (上書きしているのは gopls だけ)
- 止まりかけのクライアントが使い回されるのは、止まりかけているのが ruby_lsp で、選び直しの後の担当も同じ root の ruby_lsp のときだけ。
  nvim-lspconfig の solargraph の設定には `reuse_client` が無いので、solargraph には `reuse_client_default` が使われ、新しいサーバが起きる。担当が替わるときは名前が合わず、やはり新しく起きる。
  止まりかけが solargraph で、選び直しの後の担当が ruby_lsp なら、古い solargraph が終わるまで 2 つが attach した状態になる (コードの読み。起こしていない)
- コマンドは、2 秒で止まらなかったときに「二重 attach していたら :e で開き直してください」と知らせる (337 の 4 で決めた形)。再現した並び (ruby_lsp から ruby_lsp) での実際の状態は 0 個で、知らせの文と合わない。`:e` で attach し直す点は同じ
- 起きる条件: ruby_lsp の shutdown が 2 秒より長くかかり、選び直しの後も同じ root の担当が ruby_lsp であること。ruby-lsp 0.26.11 の停止は、`nvim/lua/dotfiles/lsp.lua` の `M.ruby_lsp_fallback_reason` の直上のコメントにある実測 (2026-09-09) では exit=1 で自分から終わっている。所要は記録していない

## 対応方針 (案。どれも未検証)

- 1: 選び直しのときだけ、初期化の途中のクライアントも数えて止める。`vim.lsp.get_clients` の `_uninitialized` は公開されていない絞り込みなので、使うなら nvim のバージョンごとに確かめる検査を足す。
  ほかの案: サーバの設定の `on_init` で、その root の担当が今も自分かを確かめ、違えば自分を止める (初期化が済んだ時点で判定を引き直す)。
  選び直しの直後は、判定がまだ出ていないことがある (`M.ruby_server_cache[root]` が待ちの配列)。その間は、結果を待ってから決める形が要る。
  止めた後の担当がまた同じサーバなら場面 2 に入るので、2 の直しが前提になる
- 2: ruby_lsp の `reuse_client` を上書きし、止まりかけのクライアント (`client:is_stopped()`) を使い回さない (`reuse_client_default` と同じ条件を足す)。
  新しいサーバは、古いサーバが終わる前に起きる。同じ project で 2 つの ruby-lsp が短い間重なって困ることが無いかは、確かめていない。
  nvim-lspconfig の `reuse_client` は、判定のついでに `config.cmd_cwd = config.root_dir` も書く。上書きするなら、この代入を残す
  ほかの案: 止まらなかったときは選び直さずに終える (判定を捨てない・有効に戻すだけにする) か、知らせの文を実際の状態 (どちらも attach していないことがある) に合わせる。
  クライアントの設定の `exit_timeout` を 2 秒より短くする案もある: `vim.lsp.enable(name, false)` は `client:stop(client.exit_timeout)` を呼び (nvim 0.12.5 と v0.12.0)、値があれば、その時間の後に強制で止める。
  今は設定していないので、強制では止めない (未検証)
- どちらも、直す前に本物のサーバで起こす (初期化の時間・停止の時間を測る)。偽のサーバでしか起きないなら、頻度を書いて閉じる

## 関連ファイル

- `nvim/lua/dotfiles/lsp.lua` の `M.ruby_reset` と、`:RubyLspReset` の定義
- `tests/nvim/lsp_ruby_server_select_check.lua` (選び直しの検査。止める順と、止まったかの数え方を見ている)
- `docs/nvim-ruby-lsp.md` の「選択を見る / 選び直す」
- 1262 (見つけた反証レビューの記録は、その「反証レビューの結果」の ①-3)
- 337 の 4 (選び直しの形を決めた: 停止を上限 2 秒で待ち、止まらなければ `false` を返して `:e` を案内する)・335 (ruby-lsp の起動にかかる時間の記録)

## 進捗

- 2027-01-02: 起票。1262 の反証レビュー (3 周目) の指摘 3・4 を移した
- 2027-01-02: 1262 は done。この issue の 2 件は 1262 では直していない (継続)
- 2027-01-02: 本文の反証レビュー (opus。1262 とまとめて)。P1 なし・P2 3 件・P3 4 件がこの issue の分で、どれも実物で裏を取って反映した (採らなかった指摘は無い)。
  直したもの: 場面 2 が起きる条件 (ruby_lsp から ruby_lsp のときだけ) / 頻度は分かっていないこと / `on_init` の案の前提 / `exit_timeout` の案 / 337 の決定の参照 / 確かめた組み合わせ / `cmd_cwd` の代入
