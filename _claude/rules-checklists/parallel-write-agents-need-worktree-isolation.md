# 書き込み権限のエージェントを 2 体以上並行させるなら、必ず worktree を分ける — 発動したときに読む節

> [`../rules/parallel-write-agents-need-worktree-isolation.md`](../rules/parallel-write-agents-need-worktree-isolation.md) のチェックリスト。発動点は rule 側の「やること」節が持ち、常時読み込まれる。
> この文書は起動時には読まれない (常時読み込みの指示ファイル合計を上限 150k 字に収めるため、2026-12-02 に rule から切り出した。dotfiles issue 1130)。

## やること

```bash
# repo root からの絶対パスで作る（cwd がサブディレクトリだと repo 内部に worktree ができる）
root="$(git rev-parse --show-toplevel)"
git worktree add --detach "$root/../wt-taskA" <base-commit>
git worktree add --detach "$root/../wt-taskB" <base-commit>
```

- **その repo に worktree を作るコマンドがあれば、上の手組みでなくそちらを使う** (例: my-products の `bin/wt create`)。
  上の `wt-taskA` のような固定名を別の作業で使い回すと、path から場所が決まるビルドキャッシュ (Xcode の DerivedData 等) が
  前回の成果物を掴み、「足した直後の型が無い」のような偽の compile error になる。手で作るなら毎回新しい名前にする

- 各エージェントに `-C <worktree>` で作業根を渡す
- **新しい worktree で build / test する前に、gitignore された依存解決ファイル (lock / resolved / pin) を正本と揃える**。
  worktree には生成されないので最初の build が依存を解決し直し、branch 参照は tip を拾う。`git status` に出ないため
  「正本と別 revision で検証した」ことに気づけない (検証結果を書くときは依存の revision も正本と同じか見る)
- **sandbox で走る実装者 (ネットワーク / cache 書き込みが無い) に検証を任せるなら、worktree の依存取得とプリビルドは
  起動前に orchestrator が済ませる**。済ませないと「テスト未実行」のまま実装だけが返る
- 統合は cherry-pick / patch で行い、**衝突は人間（main agent）が解決する**
- 🚨 **worktree の成果は「commit してから」cherry-pick で戻す**。`cp` でファイルを上書きすると、
  **その間に他マシン / 他セッションが同じファイルへ入れた変更を知らせずに消す**。
  **`cp` を選ばせる根本は「worktree で commit して
  いないこと」** なので、統合の直前に必ず commit する (WIP の commit でよい。後でまとめられる)
- 終わったら `git worktree remove` (`--force` は hook が止める。汚れていれば git が拒否する)（CLAUDE.md「worktree を残さない」。`--detach` なので消すブランチは無い）

共有ファイル（テストヘルパー、生成物、設定 YAML）が衝突しうるなら、**先に 1 体で共有部分を
確定させて commit し、その上で並行させる**と衝突が構造的に減る。
