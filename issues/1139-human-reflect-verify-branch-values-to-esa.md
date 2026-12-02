# 1139 (human): verify-branch の repo の値を esa の記事に貼る

起票日: 2026-12-02
期限: 2026-12-16

## 概要

ubiregi-server の repo の skill を、global の `verify-branch`（1138）が読む「repo の値」だけに薄くした。手元のファイルは書き換えたが、正本の esa の記事は元の全文のまま。

人が要る理由: esa の CLI は esa へ書き込めない。記事の本文は esa の画面で貼る。

## 手順

1. ubiregi-server の checkout で、`tmp/ubiregi-server-import-skill-to-esa/` の下の `README.md` を開く。貼るファイルと、貼る記事の URL が表にある
2. 表の記事の本文を、表のファイルの中身で全部置き換える
3. ubiregi-server の checkout で `esa sync ubiregi-server` を打ち、その記事の差分が 0 になったことを見る

- 期待と違うとき: 差分が残ったら、手元と esa のどちらが新しいかを差分で確かめてから揃える
- 🚨 貼り終えるまで `esa sync ubiregi-server --apply` を打たない。打つと、esa の元の全文が手元に書き戻され、薄くした分が消える
- 貼るファイルが消えていたら（tmp の掃除など）、手元の skill のファイルをそのまま貼る

## 関連

- 1138（retro）
