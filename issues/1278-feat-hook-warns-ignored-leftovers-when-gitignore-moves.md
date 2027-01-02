# 1278 (feat): dir ごと `.gitignore` を移す・消す commit で、各 checkout に現れる管理外のファイルを知らせる

起票日: 2027-01-02

## 概要

dir を移す・消す commit は、その dir の `.gitignore` も動かすので、ignore されていたファイルが各 checkout で untracked になる (retro 1274 の提案 4)。本文は反証レビューの後に入れる。
