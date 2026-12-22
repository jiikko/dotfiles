# 1208 (feat): `ci-log -w` に、取り消された run の後の run へ移って待つ指定を足す

> 🚨 **担当中: kojiM3MBP (Claude Code)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`ci-log -w` は、待っている run が後の push に取り消されると rc=7 で終わる。待ち直すには、自分の commit を含む後の run を手で探す必要がある。
`-f` (`--follow`) を付けたときだけ、その run へ移って待ち続ける。retro 1207 の提案 (2026-12-22 にユーザーが承認)。

## 対応方針

- `-f` を付けなければ、今の動作 (rc=7 で終わる) のまま変えない
- 移る先は、取り消された run と同じ workflow・同じブランチ・同じ event で、後から作られ、取り消されておらず、指定した commit を含むもののうち、いちばん古い run。
  新しい方を選ばないのは、他の人の commit が多く混ざるほど、赤の原因が自分の変更かどうかを見分けにくくなるため
- commit を含むかは GitHub の compare の API に聞く。手元に fetch していない commit でも判定でき、手元の ref を書き換えない
- 移る先が `CI_LOG_WAIT_APPEAR` 秒のうちに現れなければ、今と同じ rc=7 で終わる。全体の上限 `CI_LOG_WAIT_TIMEOUT` は、移っても数え直さない

## 受け入れ条件

- [ ] `-f` で、取り消された後に、commit を含む後の run の結論と rc を返す
- [ ] `-f` が無いときの動作が変わらない
- [ ] commit を含まない run・別のブランチの run・取り消された run へは移らない
- [ ] gh の失敗が続いたら、緑とも取り消しとも言わずに rc=1 で終わる
- [ ] `--help`・`.claude/rules/use-ci-log-for-ci-inspection.md`・`bin/land` の案内を直す

## 関連ファイル

`bin/ci-log`・`tests/bin/test_ci_log.sh`・`bin/land`

## 進捗

- 2026-12-22: 着手
