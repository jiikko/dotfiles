# 1187 (bug): bin/land が、検査の記録の無い origin の上に issues の md だけを足した commit を止める

起票日: 2026-12-17

## 概要

bin/land の検査の照合 (1146) は、自分の commit の差が issues/ の md だけでも、取り込んだ origin の木がこのマシンで検査されていなければ止まり、`--untested` に頼らせる。本文は反証レビューの後に書く。
