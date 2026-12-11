# 1182 (bug): codex-review の切り替え先の行が effort の検査で落ち、master の make test が赤い

起票日: 2026-12-11

## 概要

`tests/claude/test_codex_drive_effort_consistency.sh` が master (e707ab679 以降) で落ちる。`make test` を回す全セッションに当たる赤。

## 詳細

- 落ちる行: `_claude/skills/codex-review/SKILL.md` の「…敵対的レビューでは、`-m gpt-6.2-sol -e high` の独立した反証を 1 本足すかを決め…」の行
- 検査 (`EXTERNAL_MDS` の節) は `-m gpt-*` を含む行ごとに、`-m <モデル> ` と `model_reasoning_effort="<effort>"` の組が基準の組か切り替え先 (`codex exec` を含まない行だけ) であることを求める。
  この行は effort を `-e high` (codex-run のオプションの形) で書いているので、組を照合できずに落ちる
- 失敗の出力: `FAIL: _claude/skills/codex-review/SKILL.md の -m gpt-* の行が基準の組 (gpt-6-luna / max) でない (codex exec を含まない行だけ切り替え先も可)`
- e707ab679 (codex-review: 深掘りの検出 1 周と、前の周への反証 1〜2 周でレビューする) で入った行。issue 1181 の作業の `make test` で見つけた (1181 の差分はこのファイルに触れていない)

## 対応方針

次のどちらかにする。どちらを採るかは、codex-run の `-e` の形を文書で使ってよいかで決める。
- 文書の行を検査の形 (`-m gpt-6.2-sol -c model_reasoning_effort="high"`) に揃える
- 検査が codex-run の `-e <effort>` の形も組として読むようにする (他の skill にも `-e` の形があるなら、こちら)

## 関連ファイル

- `_claude/skills/codex-review/SKILL.md`
- `tests/claude/test_codex_drive_effort_consistency.sh`

## 進捗

- [x] 検査が codex-run の引数の形 (`-m <model> -e <effort>`) も組として読むようにした (codex exec を含まない行だけ)。
  文書を `-c model_reasoning_effort=` の形に揃える案は採らなかった: codex-review は codex-run を通して codex を起こし、codex-run が受けるのは `-e` なので、
  文書を変えると codex-run の使い方と食い違う (`bin/codex-run` の usage「切り替え先の sol-high は -m と -e を両方渡す」)。`-e` の形は文書の中でこの 1 行だけだった
- 変異で red を確かめたもの: 切り替え先の effort を崩す (`-e low`) / 基準のモデルに切り替え先の effort (`-m gpt-6-luna -e high`) / effort の後に字を足す (`-e highx`) / codex exec の行に `-e` の形を書く
