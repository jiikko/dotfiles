# 1183 (bug): ratelimit の `/usage` の解析が CLI 2.1.346 の行の書式に合わず、5h と週の枠を落とす

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-12〜）

起票日: 2026-12-12

## 概要

`src/ratelimit/usage/usage.go` の `Parse` (正規表現 `lineRe`) は `Current …: N% used · resets <月> <日> at <時刻>` の形だけを読む。
Claude Code 2.1.346 の `claude -p /usage` は、session と週 (all models) の行の `used ·` と `resets` の間に経過の区切り
(`3h 5m of 5h ·` / `day 3 of 7 ·`) を挟むので、この 2 行が合わずに落ちる。区切りの無い `Current week (Fable)` の行だけが合い、
`Parse` は 1 枠でも取れれば成功として返す。

statusline の記録 (`~/.cache/glog/claude-rate-limits.json`) が新しい間はそちらを読むので起きない。このマシンの対話セッションが
15 分 (`statuslineMaxAge`) 推論せず、共有の snapshot (`claude-usage-shared.json`) も 5 分 (`SharedFresh`) より古いと、
`FetchShared` が予備の `claude -p /usage` を起こし、5h と 7d の欠けた snapshot を共有のキャッシュに書く。glogx の手で取り直す経路 (`force`) は
statusline の記録が新しくても予備を起こす。書かれた snapshot は、次に取り直すまで (5 分) 全部の読み手に返る。

## 詳細

### 観測 (2026-12-12)

- 07:28 に `ratelimit -json` が Claude の枠を `7d(Fable) 0%` の 1 つだけ返し、`ratelimit -source claude -check` は rc=3 (判定不能) だった。
  このときの `~/.cache/glog/claude-usage-shared.json` (fetchedAt 07:28:35、Version 2.1.346) の snapshot も `7d(Fable)` の 1 枠だけだった
  - 操作していた対話セッションは 05:10 ごろから止まっていたので、statusline の記録は 15 分より古かったと読める
    (記録の observedAt は 07:35 に上書きされ、07:28 の時点の値は残っていない。未確認)
  - 07:28 のプロンプトでは hook の警告が出なかったが、この不具合のせいとは言えない。hook が読む `ratelimit-claude.json` は、
    その前の取得 (05:10 ごろ) から 30 分 (`maxStale`) を超えていたはずで、それだけで判定不能 (rc=3) になる
- 07:34 に対話セッションが推論した後は、statusline の記録から `5h 86%`・`7d 23%` が返った
- 07:35 に `claude -p "/usage" --model haiku --output-format stream-json --verbose` を 1 回打った (claude 2.1.346)。result の枠の行は次の 3 行:

  ```
  Current session: 88% used · 3h 5m of 5h · resets Dec 12 at 9:30am (Asia/Tokyo)
  Current week (all models): 23% used · day 3 of 7 · resets Dec 16 at 6pm (Asia/Tokyo)
  Current week (Fable): 0% used · resets Dec 16 at 6pm (Asia/Tokyo)
  ```

  `lineRe` (`used\s+.\s+resets`) を同じ式の python の re で当てると、1 行目と 2 行目は合わず、3 行目だけが合う
- 同じ出力の assistant 行の `usage_report.rate_limits.limits` には、3 つの枠が構造のまま入っている: `kind` (`session` / `weekly_all` /
  `weekly_scoped`)、`percent`、`resets_at` (ISO 8601、UTC)、`weekly_scoped` の `scope.model.display_name` (`Fable`)。
  今の実装はこの値を null かどうかの判定 (627 の `errNoLimits`) にしか使っていない
- 2.1.346 より前の書式は 425 に記録がある (`Current session: 23% used · resets …`)。どのバージョンで変わったかは確かめていない
- テストの fixture (`src/ratelimit/usage/usage_test.go`・`shared_test.go`・`codex_test.go`・`src/pro-con/dispatcher/usage_test.go`) は、どれも区切りの無い前の書式なので緑のまま通る

### 起きること (発火条件: 概要の条件で予備の `claude -p /usage` が走り、欠けた snapshot を読み手が受け取ったとき)

エラーにもならずに欠ける (compile error・テストでは止まらない)。

| 読み手 | 起きること |
|---|---|
| `ratelimit -check` と hook `_claude/hooks/ratelimit-warn.sh` | 欠けた snapshot が `ratelimit-claude.json` に書かれた後は rc=3 (判定不能)。hook は判定不能では何も言わない (hook の冒頭の決定)。5h が閾値の 80% を超えていても警告が出ない。書かれる前は、30 分 (`maxStale`) 以内の古い値で答える |
| `ratelimit` の表示 | Claude の枠が `7d(Fable)` だけになる |
| pro-con の dispatcher (`src/pro-con/dispatcher/usage.go`) | `usageOf` が `5h` も `7d` も無いので誤り (「使用率の枠が無い」) を返す。`capacity` は 30 分 (`usageStale`) 以内に読めた値があればそれで絞り、無ければ「枠を読めない (上限のまま)」と出して `--limit` のまま起動する |
| glogx の利用枠の画面 (`src/glogx/internal/ratelimitview/ratelimit_dashboard.go`) | Claude の枠は `5h` / `7d` のラベルだけを描く (`render.go` の `defaultOrder`) ので、Claude の枠は描かれない。codex の枠も無ければ「表示できる利用枠がありません」になる |

### なぜ止まらなかったか

- `Parse` は `lineRe` に合わない `Current …` の行を知らせずに読み飛ばし、1 枠でも合えば成功にする
- 予備の経路で取った部分だけの snapshot が、共有のキャッシュ (`claude-usage-shared.json`) にそのまま書かれる

## 対応方針 (案。決めていない)

1. `usage_report.rate_limits.limits` を主に読む。`kind` からラベルへ写す (`session` → `5h`、`weekly_all` → `7d`、`weekly_scoped` → `7d(<display_name>)`)。
   `resets_at` は ISO 8601 なので、年の補完 (`parseResetTime`) も要らない。result の文の解析は、`usage_report` を持たない古い CLI のための予備に下げる
   - 決めること: `limits` が null でなく空のとき (今の fixture にある形) と、文の解析の結果が食い違うときにどちらを採るか。
     `resets_at` が null の枠は、`Window.Unused` (枠はあるが消費が始まっていない) として持ち、「枠が無い」と分ける
2. 文の解析を残すなら、`Current ` で始まる行のうち読めなかった行を数え、読めない行があれば snapshot を成功にしない (その行を添えて誤りにする)
   - 🚨 一律にはできない: resets の無い行 (消費が始まっていない枠) は今も読めずに欠ける形で受けていて、pro-con の `usageOf` はそれを 0% として扱う前提で書かれている
     (`usageOf` の注記)。誤りにするのは「resets を持つのに読めなかった行」に絞るか、1 の構造の値で `resets_at` が null の枠を明示する
   - 判定不能にすること自体は、今の `-check` の作り (`src/ratelimit/main.go` の `maxStale` の注記) と揃う。変えるのは「欠けたことを知らせない」点
   - 誤りにしても、すぐ判定不能になるとは限らない: `ratelimit` (`-cached` を含む) と pro-con は、取得の誤りの間も最大 30 分は前に読めた値を使う。
     直したときに、既に書かれた欠けた snapshot (`claude-usage-shared.json`・`ratelimit-claude.json`) をどう扱うか (捨てる・期限まで返す) も決める
3. テスト: 2.1.346 の 3 行と `usage_report` の JSON を fixture に置き、5h と 7d が取れることを固定する。今の `lineRe` に戻すと赤くなることを確かめる

## 関連ファイル

- `src/ratelimit/usage/usage.go` (`Parse`・`lineRe`・`ParseStream`・`parseStream`・`labelFor`)
- `src/ratelimit/usage/statusline.go` (`statuslineMaxAge`)・`src/ratelimit/usage/shared.go` (`FetchShared`)
- `src/ratelimit/main.go` (`-check` の rc・`maxStale`)
- `src/pro-con/dispatcher/usage.go` (`usageOf`)
- `_claude/hooks/ratelimit-warn.sh`
- 関連 issue: 627 (429 で枠が取れない形。statusline の記録を主にした)・425 (前の書式の記録)

## 進捗

- 2026-12-12 起票。codex (gpt-6-luna) の反証レビューは中心の主張 (`lineRe` が 2 行を落とし、`Parse` が 1 枠で成功する) を反証できなかった。
  指摘 5 件 (P2 4・P3 1) はコードで確かめて全部反映した: 予備に落ちる条件 (共有の snapshot の 5 分・`force`)、hook の判定不能の出どころ
  (`maxStale`)、pro-con の `capacity` の扱い、案 2 の後も古い値が最大 30 分返ること、glogx は Claude の枠を描かないこと
- [x] 対応方針を決める (1 か 2 か両方か) → 両方。構造 (`usage_report.rate_limits.limits`) を主に読み、構造が使えないときだけ文を読む
- [x] fixture を足して直す (2.1.346 の実物の文と構造を fixture にした。`result2_1_346`・`streamWithLimits`)
- [x] 直した解析を今の `lineRe` に戻すと、足したテストが落ちることを確かめる (変異 oldre)

### 決めたこと (2026-12-12)

- 構造の枠は種類 (`kind`) でラベルを決める: scope の無い session → 5h、scope の無い weekly_all → 7d、weekly_scoped → `7d(<モデル名>)`。
  知らない種類・scope 付きの session / weekly_all は判定の枠に数えない
- 構造に判定の枠 (5h・7d) が 1 つでもあれば構造を土台にする。構造から読めた値は文で置き換えない (5 周目の P2-A: 文の結果を丸ごと採ると、構造の 5h が消えた)
- 文で補うのは、構造に無い判定の枠と、形 (型・鍵) が読めない判定の枠だけ。同じラベルの文の行から取る。構造に在って値が欠けた枠 (null・負・時刻なし) は補わない
  (文も同じ値から作られる。文の値で埋めると欠けた値を推測で埋める)
- 鍵 (`percent`・`resets_at`) が無いのは値の null ではなく形のずれ (鍵の改名) として補う。鍵の照合は大文字小文字を区別しない (encoding/json の decode に合わせる)
- 判定の枠が構造に無い (古い CLI・知らない種類だけ) ときは文だけを読む (`Parse`)
- 誤りにするのは次のときだけ。-check は 5h だけで判定する
  - 構造の 5h の値が欠けた (使用率が無い・負・時刻が読めない・使用率があるのにリセット時刻が無い)・2 つある
  - 構造の 5h の形が読めず、文からも 5h を取れない
  - 構造に 5h が無く (種類の改名など)、文の 5h の行が読めない
  - 判定の枠を構造からも文からも 1 つも取れない
- 7d が読めない・2 つあるときは 7d を落として返す。pro-con の usageOf は欠けた枠を Missing として出し、読める側で絞る (誤りにすると 5h まで失い、30 分後から絞らずに起動する)
- 構造にも文にも 5h が無ければ、5h の無い snapshot を返す (-check は判定不能。窓の始まっていない 5h をサーバが省くのかは未確認)
- 使用率が 0 でリセット時刻が null の枠は Unused。使用率が 100 を超えたら 100 として読む
- 要素は 1 つずつ decode する。型のずれた 1 要素で構造全体を捨てない。後の行の空の limits で前の行の limits を消さない
- モデル別の枠は、読めない行・名前の無い行 (scope が surface を持つ行)・同じラベルの 2 行目を捨てる
- 文の解析: 5h・7d の行は、消費が始まっていない形 (使用率 0 で resets が無い。Unused として扱う) のほかは、読めなければ誤り (`<1%`・小数を含む)。
  モデル別・超過枠の行は読み飛ばす。補いの経路は行ごとに読み (`parseRows`)、補う枠と関係の無い行が読めなくても補いを失敗させない
- 既に共有の snapshot に載った欠けた値は消さない: 5 分 (SharedFresh) と last-good の 30 分 (`maxStale`) で入れ替わる。消す仕組みを足すほどの差は無い
- 未確認: 5h の窓が始まっていないとき、構造が session を「使用率 0・時刻 null」で出すのか、要素ごと省くのか、使用率を null で出すのか (どれも観測していない)。
  省くなら -check は直す前と同じく判定不能 (rc=3)、null なら 5h が読めない誤りになる。観測したら `windowsFromLimits` の扱いを決め直す

### 検証

- 2.1.346 の実物 (`claude -p /usage --output-format stream-json --verbose`) で、構造の 3 枠を読めることを fixture で固定した
- 変異 (`mutate-verify`。どれも想定したテストが落ちた): 旧 `lineRe` / 構造を読まない / 読めない行を数えない / 1 枠で成功 / Unused にしない /
  必須の検査 / null の時刻 / 重複 / 知らない種類 / 範囲 / 時刻 / 区切りの resets / 大文字の Resets / Atoi /
  文に必須の枠が揃うかの検査 / 必須の誤りで文へ落ちる / モデル別の行で全体を失敗 / 100 に丸めない / 使用率の無い行を数える / モデル別の重複
- 反証レビュー (opus、読み取りのみ): 1 周目 8 件 (P2 2・P3 6) は全部確かめて直した。2 周目 5 件 (P2 3・P3 2) も全部直した
  (N1: 構造を捨てて文へ落ちると 5h が欠ける / N2: モデル別の枠 1 つで全体を捨てる / N3: 超過枠の行で全体が失敗 / N4: 100 超で構造を捨てる / N5: テストの漏れ)
- 3 周目 7 件 (P2 3・P3 4)、4 周目 6 件 (P2 2・P3 4)、5 周目 5 件 (P2 2・P3 3)、6 周目 4 件 (P2 1・P3 3)、7 周目 3 件 (P3 3)。P2 は全部直した。
  直した箇所はどれも `mutate-verify` で実装を壊し、足したテストが落ちることを確かめた (3 周目以降 6・8・5・6・3・2 本)
- 記録だけにした指摘 (どれも今の CLI 2.1.346 は出さない形。出たら直す):
  - 文の `Current session (X)` のような scope 付きの session の行を、`labelFor` が 5h にする。構造に 5h が無いか形が読めないとき、その行の値を 5h として補いうる。
    文に 5h の行が 2 本あると、補いでどちらを採るかが行の種類で決まり、`Parse` (誤り) と食い違う (4 周目 P3-3・7 周目 N-3)。直すなら `labelFor` で scope 付きの行を別のラベルにする
  - `"scope":{}`・`[]` の session は scope 付きと読まれ、判定の枠に数えない (5 周目)
  - 同じ鍵を大文字小文字違いで 2 つ持つ要素 (`{"percent":50,"Percent":null}`) は、値の欠けとして誤りになる (7 周目。作った入力でしか起きない)
- 残課題 (未着手): 捨てた枠の理由が snapshot に残らない (4 周目 P3-4)。usage パッケージに logger も欄も無いので、残すには Snapshot に欄を足し、読み手 (`-check`・pro-con) まで直す別の変更になる
