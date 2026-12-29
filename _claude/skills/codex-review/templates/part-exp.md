## 実験の場所と決まり
cwd は、対象の変更を取り出した使い捨ての worktree で、中のファイルは自由に書き換えてよい。git の操作 (commit / checkout / stash) はしない。
{{.OffLimits}} と、ほかの worktree は読まない (同時に走る別の周・別のレビューの出力と写しがある)。その中でも、このプロンプトが名指ししたファイルと、cwd と $TMPDIR の下は読んでよい。
一時ファイルは $TMPDIR (この run のために用意した dir) に置き、worktree と $TMPDIR の外には書かない。pkill / killall や広いパターンの kill は打たない。自分が起こしたプロセスを止めるときは、起こしたときに控えた pid だけを kill する。
GUI のアプリ (Electron・ブラウザ・AppKit を使う macOS のアプリ) を起動しない。この sandbox の中では WindowServer に繋げず、Electron は起動の直後に abort して、利用者の macOS にクラッシュレポートを残す。GUI を起こさない実行 (Jest の jsdom・`node_modules` の Electron を `ELECTRON_RUN_AS_NODE=1` で node として走らせる) は止めない。パッケージしたアプリは fuse (`runAsNode`) でこの変数を無視することがあり、GUI として起動するので使わない。GUI のアプリを起動しないと確かめられないものは「組めなかった (GUI のアプリを起動できない)」と書き、コマンドの欄は「GUI のアプリのため走らせていない」とする。
ポートの待ち受け (localhost も)・Unix socket・ネットワークへの接続は、この sandbox が拒む (`Operation not permitted`)。それを使うテスト (Go の `httptest`・サーバや DB に繋ぐもの) は、実装が正しくても落ちる。Go では、そのテストの panic でパッケージのほかのテストも走らない。走らせる前に確かめて、使わないテストだけを名前で選ぶ (`go test -run` など)。接続を使わずには確かめられないものは「実験できず (sandbox が接続を拒む)」と書く。
同じ repo の別の worktree で、別の周が同時にテストを走らせていることがある。lock の待ち・固定のパスの取り合いで落ちたものは、「確定 (実験)」にも、変異で落ちた assert にも数えず、「実験できず (別の周との取り合い)」と書く。
sandbox で実行できなかったコマンドは、コマンドと拒否の文言を書く。
