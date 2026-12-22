# 1217 (bug): issue_done.sh と issue-claim が、ゼロ埋めの違う番号 (316 と 0316) で issue を見つけられない

起票日: 2026-12-22

## 概要

新規の採番は 4 桁にゼロ埋めし、既存の 3 桁のファイル名は変えない (issue-rules の「ファイル名」)。
ところが `scripts/issue_done.sh`・入れ子の案内 (`scripts/lib/repo_issue_tools.sh` の `repo_issue_nested_matches`)・`bin/issue-claim`
(`src/glogx/cmd/issue-claim`) は、渡された番号を字面のままファイル名の頭と比べていた。swift-smbee で `issue_done.sh 316` を打つと、
`issues/0316-bug-….md` を「実体が見つからない」と断った (2026-12-22。`0316` で渡すと通った)。issue-rules は「ゼロ埋めを除いた数値で比べる」と書いている。

## 対応

- shell は `scripts/lib/repo_issue_tools.sh` の `issue_find_by_number`、Go は `glogx/issues` の `HasNumber` に寄せ、先頭の 0 を除いた字面で比べる
  (数に直さないので、桁が多くても折り返さない)
- 同じ数の 2 件 (`316-…` と `0316-…`) は番号の衝突として止まる

## 進捗

- [x] 直した (commit「fix(issues): issue_done.sh と issue-claim が番号をゼロ埋めの有無を問わず引く (issue 1217)」)
- [x] テスト: `tests/issues/test_issue_done.sh` と `src/glogx/cmd/issue-claim/main_test.go` に、316 で 0316- を、0346 で 346- を引く・同じ数の 2 件を衝突として止めるケースを足した。
  比較を字面のままに戻すと、どちらも落ちる
- [x] 反証レビュー (opus): P1 なし。macOS の /bin/bash 3.2 で `issue_find_by_number` を回し、316 が `0316-a.md`・`done/316-d.md`・`00316-.md` を引き、`0316x-b.md`・`316.md`・`next/` の symlink を引かないことを確かめた。採った指摘: 入れ子の案内のゼロ埋めと、番号でない引数 (`12`・`3a1`) を断るテストが無かった (足した)
- 途中で番号の検査を足したが、`issue_done.sh` には既に同じ検査 (`[[ "$n" =~ ^[0-9]{3,}$ ]]`) があったので外した。範囲式を数字の列挙に替える案も試したが、この Mac の bash 5 (ja_JP.UTF-8) では `[0-9]` が全角数字を通さず、替えても結果が変わらないので戻した
- [ ] land して本体へ取り込む

## 残る制約

- glogx の viewer の番号の絞り込み (`src/glogx/internal/issuesview/issues_number_filter.go`) は部分一致 (`strings.Contains`) のまま。`316` で `0316` は出るが、`0346` で `346-` は出ない。打ちかけの数字で絞り込む機能で、完全一致の照合とは意味が違うので寄せていない
- `issue_done.sh 316 0316` のように同じ数を 2 回渡すと、1 つ目で移した後に 2 つ目が「見つからない」で rc 1 になる (`316 316` も以前から同じ)
- obaket の `bin/issue-done` は、この Mac に checkout が無く確かめていない
