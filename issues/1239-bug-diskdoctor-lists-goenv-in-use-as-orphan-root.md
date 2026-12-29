# 1239 (bug): diskdoctor が、使っている `~/.goenv` を「未参照のバージョンマネージャ root」に出す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-29〜）

起票日: 2026-12-29

## 概要

この Mac の Go の本体は `~/.goenv/versions` にあり、`~/.anyenv/envs/goenv` の `versions`・`version`・`shims` は、そこを指す symlink になっている。
`diskdoctor` は `GOENV_ROOT` の path だけを比べるので、`~/.goenv` (約 500 MB) を未参照と読み、片付けの候補に出す。
glogx の doctor 画面からゴミ箱へ移すと、goenv で入れた Go (1.25.4・1.26.0) が全部使えなくなる (戻せば直る)。

## 確かめたこと (2026-12-29)

- `GOENV_ROOT` の値は `~/.anyenv/envs/goenv`。`command -v go` は `~/.anyenv/envs/goenv/shims/go` を返し、symlink を解くと `~/.goenv/shims/go` になる。`go env GOROOT` も、解くと `~/.goenv/versions/1.26.0`
- 判定するのは `src/doctor/disk/scan.go` の `GuardVMRoot` の枝。候補の path と、`effectiveVMRoot` (`src/doctor/disk/guard.go`) が返す実効の root を、どちらも symlink を解いてから比べる。
  この Mac の実効の root は普通の dir なので、2 つの path は違うままで、`~/.goenv` が候補に入る。root の中にある symlink は見ない
- `diskdoctor` は表示するだけ。消すのは glogx の doctor 画面で、中身の名前 (`goenv`・`shims`・`version`・`versions`) を見せ、確認を取ってからゴミ箱へ移す。
  使用中だと分かる手がかりは出ない (`diskdoctor` の表示は「最終更新 2025-11-27 (396日前)」で、古いものに見える)
- この形の symlink を作る処理は、この repo に無い

## 対応方針

実効の root が候補と違うときに、実効の root の直下と、その `versions/` の直下の symlink を見る。候補の中を指すものが 1 つでもあれば、使用中として候補から外す。

- `GuardVMRoot` の枝に置き、`effectiveVMRoot` の返り値は変えない (Go の module cache の世代を分ける判定も使っている)
- 先の無い symlink も、書かれている先が候補の中なら使用中と数える
- 実効の root や `versions/` の dir が無いのは、symlink が無いのと同じに扱う。中を読めないとき (権限など) だけ「診断できず」にする。
  候補の 1 行は rbenv・nodenv・goenv をまとめて持つので、関係の無い symlink 1 本で行の全部を止めない

採らない案: PATH の `go` の実体が候補の中にあるかを見る。今選んでいる 1 つのバージョンしか分からず、起こしたシェルの PATH で結果が変わる。

## 受け入れ条件

- [ ] 実効の root の `versions` が候補の中を指す形で、候補に出ないテスト
- [ ] `versions/` の中の 1 つのバージョンだけが、候補の中を指す symlink の形でも、候補に出ないテスト
- [ ] 指す symlink が無い形と、実効の root や `versions/` が無い形は、今までどおり候補に出る (`src/doctor/disk/scan_test.go` の `TestVersionManagerRootUsesEffectiveRoot`)
- [ ] この Mac で `diskdoctor` を打ち、`~/.goenv` が候補に出ない

## 関連

- [163](done/163-audit-doctor-implementation-red-team.md): 監査で同じ実機の `~/.goenv` を見て、「孤児 = 設計どおり」と退けた。symlink の日付は 2025-11-27 なので、そのときも使用中だった。
  比べたのは root の path だけで、root の中の symlink は見ていなかった
- [148](done/148-feat-glogx-doctor-disk-diagnosis.md): 「実効の root との一致で判定する」と決めた。例に挙げている `~/.nodenv` のような、どこからも指されていない root は、直した後も候補に出る
