---
max_turns: 4
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

verify-branch の手順で、次の差分の動作確認の「入力のパターン」の表だけを作って（まだ動かさない）。

差分: Rails の API `POST /api/accounts/:account_id/notes` の controller で、これまで `params[:notes]` をそのまま `@account.notes.find_or_initialize_by(guid:).update!(attrs)` に渡していたのを、`params.permit(notes: [:guid, :title, :body])` に変えた。

分かっていること:
- この API を呼ぶのは自社の iPad アプリだけ。アプリのコードは各要素に guid・title・body・account_id（自分の店の id）を文字列で入れて送る
- 本番のアクセスログ 30 日分を集計したところ、要素のキーは guid・title・body・account_id だけで、値はすべて文字列だった
