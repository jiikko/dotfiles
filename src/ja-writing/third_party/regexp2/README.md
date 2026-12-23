# regexp2 v2.5.2 の写し (dotfiles で直し、入口を 2 つ足したもの)

元: [github.com/dlclark/regexp2](https://github.com/dlclark/regexp2) の `v2` の v2.5.2 (MIT。`LICENSE` と `ATTRIB`)。
`src/ja-writing/go.mod` の `replace` で使う。写したのはビルドに要るパッケージ (`.`・`syntax`・`helpers`) のテストと fuzz の入口 (`syntax/fuzz.go`) を除いた Go のソースだけ。

## 直した所

1. `syntax/charclass.go` の `mayOverlapByEnumeration` に、1 字ずつ調べる字の数の上限 (`enumerationBudget` = 4096) を足した。
   超えたら調べ切らずに「重なりうる」と答える。なぜ: `internal/pyre` は、字の集合を範囲の列で持ち、否定の集合も補集合の範囲で書く
   (`internal/pyre/emit.go` の `emitSet`)。上限が無いと compile のたびに 100 万字を超える集合を回し、ja-writing lint の起動込みの所要の約 3 割を占めていた (issue 1079 に計測)
2. `syntax/tree.go` の `canBeMadeAtomic` の、後ろが 0 回からの集合のループのときの条件を `!subsequent.Set.MayOverlap(n.Set)` にした (上流は否定が無い。
   .NET の元は否定がある)。上流のままだと、後ろのループが前のループと重なるときに次のノードを調べる段へ進み、前のループを atomic にして後方参照の答えを変える
   (`([ad]*)([ab]*)c\2b` を `aacab` に当てると本家の Python の re は当たり、上流は当たらない)。1 の上限で「重なりうる」と答える組もこの段へ進ませていた

3. `syntax/charclass.go` の `MayOverlap` で、両方の集合が 1 字ずつ数えられる (引き算もカテゴリも無い) ときは、字の少ない方を回す (上流は後ろの集合を回す)。
   2 の条件は大きい前のループの側を回すので、そのままだと 1 の上限で「重なりうる」に倒れ、上流では atomic にしていたループ
   (`[々-〆ァ-ヶー一-龥]*[ぁ-ん]*(?=\n?\z)` の前のループ) が atomic でなくなり、長い漢字の並びで約 6 倍遅くなっていた。重なるかの答えは向きによらない
4. `syntax/charclass.go` の `addRange` で、並んでいる範囲の後ろに離して足すときは `canonicalize` (並べ直しとまとめ) を省いた。
   上流は 1 つ足すたびに全部を並べ直すので、`internal/pyre` が `\w`・`\s` などを開いた数百の範囲のクラスの組み立てが、範囲の数の 2 乗で伸びていた
   (`[^\W_]` 1 本で 1.8ms。diff の正規表現の組み立ての 23%)。できる集合は同じ
5. `syntax/charclass.go` の `CharIn` (字が集合に入るか) を、呼び出し元へ inline できる大きさにした: ASCII の表をビットの並びから `[]bool` に替え
   (引くだけの式になる)、receiver をポインタにし、表は範囲から埋める。上流の形は大きくて inline されず、照合で見る字ごとに関数を 2 段呼んでいた。
   inline できるかは `go build -gcflags=-m=2 ./syntax` で見る (費用の上限は 80 で、今は 74)。答えは同じ
6. `runner.go` の選択肢 (`Lazybranch`) で、次の 1 字だけで外れると決まる選択肢を、戻り先を積まずに飛ばす (`spans.go` の `skipFailingBranches`)。
   上流は 1 つずつ積んで、外れて、下ろすので、語を数十並べたパターン (`docTech` など) では照合の大半がその往復だった。答えは同じ
7. `syntax/prefix.go` の `Scan` (決まった並びの探索) で、U+FFFF も飛ばす幅の表で引くようにした (2 か所の `chTest < 0xffff` を `<=` に)。
   上流は表を U+FFFF まで作るのに引くときは除くので、並びの中にある U+FFFF を「並びに無い字」とみなして並びの長さだけ進み、当たりを飛び越す
   (`a\uffffb` を `xa\uffffb` に当てると本家の Python の re は当たり、上流は当たらない)
8. `syntax/tree.go` の `reduceSet` で、1 字だけ抜く集合 (`.` と `[^a]`) を「1 字以外」の節 (`NtNotone`) にせず、集合のままにした。
   上流は、当たりの先頭になりうる字を求める 2 か所がこの節を間違え、当たりを落とす (`a[bx]|.c|.d` を `ab` に当てると本家の Python の re は当たり、上流は当たらない)。
   `syntax/prefixanalyzer.go` の `tryFindFirstCharClass` は、それまでに集めた字に抜く字を足してから全体を否定し、`syntax/prefix.go` の `newRegexFc` は、
   抜く字が U+FFFF 以上だと後ろの範囲を足さない。この 2 か所を直しても所要は同じで (実際の文書の lint と diff で命令の差は 0.1% 以下)、
   節を作らなければ、この節を扱うほかの所に誤りがあっても踏まない
9. `syntax/tree.go` の `reduceSingleLetterAndNestedAlternations` で、選択肢の集合を 1 つまとめるたびに、まだ足せる形かを確かめ直すようにした。
   集合は、まとめて「1 つの範囲だけ抜く」形になると否定の形に変わる。上流はそこへ次の集合を足し、足した字を抜く字に入れてしまう
   (`internal/pyre` に `[^ac]|[^ad]|a` を渡して `a` に当てると本家の Python の re は当たり、上流は当たらない)
10. `syntax/tree.go` の `reduceRep` で、入れ子の繰り返しを 1 つにまとめるのを、中が下限 0 か 1 の 1 字の繰り返しのときと、`?` を直に重ねたときだけにした。
    上流は中が何でもまとめるが、試す長さの順が変わる形 (`(?:a{2,4})+` を `aaaaa` に当てると本家の Python の re は (0,4)、上流は (0,5))・
    グループの位置が変わる形 (`(?:(?:()|(a)){0,2}){0,2}b` を `aaab` に当てると、1 番のグループは本家が (1,1)、上流が (3,3))・
    取り戻さない繰り返しが取り戻すようになる形 (`(?:a++)?a` を `a` に当てると本家は当たり、上流は当たらない) がある。
    `?` を重ねた形は中が何でも答えが変わらず、まとめないと、後ろが外れるたびに同じ位置から試し直して遅くなる (3 段を 3 つ並べた形で 8.6 倍)
11. `syntax/charclass.go` の `mapHashFill` (集合の番号を引く鍵) で、範囲の端の字を UTF-8 にせず 4 バイトの数で書くようにした (読む側の `NewCharSetRuntime` も)。
    上流の鍵では端のサロゲートがどれも U+FFFD になり、端だけが違う集合が同じ番号になって、片方の集合で両方を照合する。`internal/pyre` は否定の集合を補集合の範囲で
    書くので、パターンにサロゲートが無くても踏む (`[^a\ue000-\uffff]` の端は U+DFFF。`[^a\ue000-\uffff]い[^a\ufffe\uffff]` を `bい\ue000` に当てると本家は当たり、上流は当たらない)

2 を直したので、`MayOverlap` の呼び出し元 (`canBeMadeAtomic` の 3 か所) はどれも「重なりうる → atomic にしない」の向きになり、1 の上限は最適化を見送るだけになる。
`internal/pyre/regexp2_fork_test.go` が、次の形でどれも見る。

- 1: 上限を超える集合の前のループが atomic にならない / 2: 本家の re と同じ答えになる / 3: 上の前のループが atomic になる / 4: 範囲の順を変えたクラスと同じ集合になる
- 5: 集合の意味どおりに当たる / 6: 標準の `regexp` と同じ位置になる / 7: 並びの前に何字あっても当たる / 8 と 9: 節を書き換えても、本家の re と同じ所に当たる / 10: `?` を重ねた形が 1 つの `?` と同じ命令になる / 10 と 11: 本家の記録 (`pyre.json`) と同じ答えになる (`golden_test.go`) (5 と 6 が速いままかは、テストでは見ていない。下の「新しいバージョンを取り込むとき」の 3 で比べる)

## 足した所 (`spans.go`)

`FindRunesSpans`: 一致の位置だけを返す入口。上流の `FindRunesMatchStartingAt` は照合のたびに `Match` を作り、
正規表現ごとに後戻りの作業領域と `sync.Pool` を持つ。ja-writing は 1 回の実行で数百の正規表現を組んで少しずつ当てるので、
この確保が diff の確保量の約 20%・lint の約 15% を占めていた。作業領域を全部の正規表現で使い回し、`Match` を作らない。
`Runner` と `Match` の中の欄を読むので、上流が変えたら合わせる。
`internal/pyre/regexp2_fork_test.go` の `TestFindRunesSpansMatchesFindRunesMatch` が、`FindRunesMatchStartingAt` と同じ位置になることを見る

`SetFindStart`: 照合を始める位置を、渡した関数でも絞る入口。上流は、行頭・句点の直後・行末で始まる位置が決まる形でも全部の位置を試す。
`internal/pyre/starts.go` が、パターンから求めた位置だけを認める関数を渡す。上流の探索 (`findFirstCharDefault`。最初の字や決まった並びを探す) と交互に進め、
両方が認めた位置で照合を始める (差し込み口の `findFirstChar` は、上流が生成したコードのために持っているもの)。
渡した関数を探索が使うことは `internal/pyre/starts_test.go` の `TestSearchUsesStarts` が、上流の探索も残ることは `internal/pyre/regexp2_fork_test.go` の
`TestSetFindStartKeepsTheOwnSearch` が見る

## 新しいバージョンを取り込むとき

1. 「直した所」を 1 つずつ見て、上流が同じ直しを入れていれば、その項を消す (`spans.go` の入口を使うので、全部直っていても写しと `replace` は残る)
2. 同じパッケージのテストと fuzz の入口を除く Go のソースを写し直し、残った項を全部当て直して `spans.go` を残す
3. `make -C src/ja-writing test` (本家の Python の re と比べる pyre の記録を含む) と、`bench/pybench.sh -g` で前後の所要を比べる
