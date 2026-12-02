#!/usr/bin/env bash
# 前の名前 (rule-harvest-check) の入口。新しい名前は commit-followup-check.sh。
# 残す理由: ~/dotfiles へ pull した後も、起動時に読んだ settings の Stop の command (このパス) を使い続ける session がありうる
# (session の途中で settings を読み直すかは未実測)。消すと、その session の Stop がそれまで止めていた commit を黙って通す。
# 2026-12-16 以降、この入口を呼ぶ settings を読んだ session が残っていなければ消してよい。
exec "$(dirname "$0")/commit-followup-check.sh"
