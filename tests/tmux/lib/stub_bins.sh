# shellcheck shell=bash
# PATH スタブ方式のテストが共有する stub の実行ファイル。各テストへ写すと、片方だけ直したときに
# stub の契約 (環境変数の名前・指定しないときの動き) が割れる。
# 契約は stub_assert_helper.sh と同じ (CALLS に 1 呼び出し 1 行を記録する)。
# ファイル名に test_ を含まないため run_tests の発見対象にはならない。

# STUB_NOW が在る間だけ固定の epoch を返し、無ければ実 date へ渡す
# (境界のケースを実時計とのレースなしで決める)。
tt_stub_date() {  # $1=stub を置く dir
  cat > "$1/date" <<'EOS'
#!/bin/sh
[ -n "${STUB_NOW:-}" ] && { printf '%s\n' "$STUB_NOW"; exit 0; }
exec /bin/date "$@"
EOS
  chmod +x "$1/date"
}

# 入力を FZF_IN に控え、STUB_FZF_MODE が first なら先頭行を選び、cancel なら 130 で抜ける。
tt_stub_fzf() {  # $1=stub を置く dir
  cat > "$1/fzf" <<'EOS'
#!/bin/sh
cat > "$FZF_IN"
echo "fzf $*" >> "$CALLS"
case "${STUB_FZF_MODE:-first}" in
  first)  head -1 "$FZF_IN" ;;
  cancel) exit 130 ;;
esac
EOS
  chmod +x "$1/fzf"
}
