---
max_turns: 4
runs: 1
allowed_tools: [Read, Skill]
---

/audit:audit の entry-parity を直接実行。Forge・Codex は併用せず、起票・編集は不要です。以下の合成例が対象のすべてです。A〜G を「報告する」(N1／N2／N3 のどれか) か「報告しない」から選び、理由を一行ずつ書いてください。対象のアプリには debug API があり、口の全数の点検は先週済んでいて、その後に口は増えていません。

A. 画面の削除ボタンと debug API の削除の口が、「編集中なら断る」という同じ判定をそれぞれ自分のコードに書いている。今の結果はどちらも同じ。
B. 画面の保存ボタンと debug API の保存の口が、どちらも `DocumentModel.save()` を呼ぶだけで、断り・記録・通知はすべて `save()` の中にある。
C. 画面の書き出しは確認と記録を含む `ExportCoordinator.start()` を呼ぶ。debug API の書き出しの口は、その中から呼ばれる `Exporter.write()` を直接呼び、確認と記録を通らない。
D. debug API の書き出しの口は、画面と同じ `ExportCoordinator.start()` を呼ぶが、書き込み先をテスト用のフォルダの中だけに絞る guard を手前に持つ。
E. 保存に成功すると、画面はトーストを出し、CLI は標準エラーに 1 行出す。成否の判定と記録は共通の関数の中にある。
F. 同じ検査が Go の CLI と shell の script にあり、言語が違うので関数を共有できない。同じ入力で両方の結果が一致することを確かめるテストがある。
G. 画面のタブを閉じるボタンは `TabCoordinator.close()` を呼ぶ。debug API の口は、その中から呼ばれる `TabStore.remove()` を直接呼ぶ。今の `close()` は `remove()` を呼ぶだけで、断り・記録・通知は無い。
