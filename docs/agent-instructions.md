# エージェント共通指示の導入

## どこに何を書くか

[dotfiles の `_codex/AGENT.md`](../_codex/AGENT.md) は、実行環境やアプリの種類によらず使える規約の正本。例外や実行コマンドを列挙する場所にはしない。

2026-12-15 に管理対象のアプリ 11 件のルートを確認した。10 件に `AGENTS.md` があり（うち 1 件は `CLAUDE.md` への案内のみ）、残る 1 件は `CLAUDE.md` が入口だった。入口と指示の実体を分けて考える。

| 確認した規約の種類 | 共通の `_codex/AGENT.md` | リポジトリに残すもの |
| --- | --- | --- |
| 着手・変更範囲 | ルートの指示を読み、現状と既存変更を見てから必要な箇所に手を入れる | 構成、担当範囲、触る前に読む設計資料 |
| テスト・レビュー | 実際の入口で検証する。根拠を反証し、修正後は再レビューする | lint・ビルド・テストのコマンド、実機確認、必須の検証 |
| PR・コミット | 背景、実行した検証、未確認事項、古くなる文書を見直す。モデルを推測して書かない | PR タイトル、マージの許可、CI の起動条件、変更履歴 |
| issue | 症状、実装の原因、修正案、完了条件を区別する | GitHub Issue と Markdown の使い分け、番号、置き場所、完了時の移動 |
| 実行環境 | Forge の読み方と Dots 固有の実行条件を分ける | ツールや OS の制約、環境固有のファイル配置 |

## 読み込み

`./setup.sh` は、標準 Codex プロファイルの `$HOME/.codex/AGENTS.md` を `$HOME/dotfiles/_codex/AGENT.md` へのシンボリックリンクにする。[Codex の指示探索](https://learn.chatgpt.com/docs/agent-configuration/agents-md#how-codex-discovers-guidance)に合うファイル名なので、標準プロファイルの次回セッションから読まれる。リンク作成に Perl を使う。Codex 本体のインストール、ログイン、起動、設定ファイルの編集は行わない。

同じリンクが既にあれば何もしない。通常ファイルや別のシンボリックリンクがある場合は、`~/.codex/.AGENTS.md.backup.*/AGENTS.md` に退避してから切り替え、退避先を表示する。通常ファイルは内容とモードを保つ。旧版の `~/dotfiles/agent.md` や存在しない場所を指すリンクも、転送先の文字列をそのまま退避する。共通指示が読めないか空の場合や退避に失敗した場合は切り替えない。

`AGENTS.md` がディレクトリや特殊ファイルの場合、または `~/.codex` 自体がシンボリックリンクの場合は変更しない。別の `CODEX_HOME` を指定すると標準リンクの設定は行わない。指定されたプロファイルへのリンクと、その `AGENTS.md` は壊れていても掃除しない。相対パスは、setup を始めた実ディレクトリを基準にする。標準プロファイルの `AGENTS.override.md` は変更せず、非空ならそちらが優先される。

Claude Code や Dots では、Codex 用ホームのリンクは不要。[Claude Code の読み込み規則](https://code.claude.com/docs/en/memory#agents-md)に従い、`CLAUDE.md` が入口のリポジトリではそちらにも案内を残す。dotfiles を入れていない環境では、[共通指示の公開版](https://github.com/jiikko/dotfiles/blob/master/_codex/AGENT.md)を明示すればよい。

## リポジトリ固有の指示

固有の指示は、各リポジトリで既に使っている `AGENT.md`、`AGENTS.md`、`CLAUDE.md` などに残す。複数ある場合は、その環境が見つける入口から案内先へのリンクを保ち、同じ規約を複製しない。固有の指示が無い場合も、必要になったときにその環境の標準の入口（例: `AGENTS.md`）に書く。

この機能は標準 Codex プロファイルの `AGENTS.md` だけを対象にする。アプリの指示や設定は書き換えない。

## 元に戻す

setup が作ったリンクだけを外す。既存のプロファイル、override、退避先は削除しない。

```sh
link="$HOME/.codex/AGENTS.md"
if [ ! -L "$HOME/.codex" ]; then
  perl -e '
    my ($link, $expected) = @ARGV;
    my $current = readlink($link);
    if (defined($current) && $current eq $expected) {
      unlink($link) or die "unlink: $!\n";
    }
  ' -- "$link" "$HOME/dotfiles/_codex/AGENT.md"
fi
```

元の指示に戻す場合は、上の手順で共通リンクだけを外し、`~/.codex/AGENTS.md` が空いていることを確認してから、setup が表示した退避先の `AGENTS.md` を同じ名前に戻す。相対シンボリックリンクは元の位置に移すと元の転送先に戻るので、リンク先の内容をコピーするのではなく、リンク自体を移す。次に `./setup.sh` を実行すると、戻したファイルも再度退避して共通リンクに切り替える。
