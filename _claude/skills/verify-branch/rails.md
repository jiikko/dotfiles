# verify-branch: Rails のアプリ

SKILL.md の手順のうち、Rails に共通する動かし方と読み方。ポート・キュー名・ストレージの置き場などの値は repo の値に書く。

## 起動しておくものの確かめ方

| もの | 見方 | よくある詰まり |
|---|---|---|
| gem | `bundle check` | `Gemfile.lock` が更新された後に入れていないと `Bundler::GemNotFound`。`bundle install` で入れる（`Gemfile.lock` が変わったら止めて報告する） |
| Web サーバ（puma など） | 起動した時刻は `ps -o lstart= -p <pid>` | `Gemfile.lock`・`config/` が起動より後に変わっていると、古い gem・設定で動く。ユーザーのサーバなので、止めずに再起動を頼む |
| ジョブ（Resque・Sidekiq など） | キューの件数（Resque なら `redis-cli llen resque:queue:<キュー>`）とワーカーのプロセス | ワーカーが無いとジョブは溜まるだけで、状態は「実行中」のまま残る |
| メール | letter_opener なら `tmp/letter_opener/<時刻>_…/` の `plain.html`・`rich.html`。送るたびに 1 dir | `rails runner` から送るとブラウザで開こうとする |

## ログ

- `log/development.log` に、リクエスト・SQL・`Rails.logger` の行がすべて入る
- 長いので、動かす前に `wc -c < log/development.log` で位置を控え、`tail -c +<位置+1>` で後ろだけを切り出す
- ローテーションの設定（`config/environments/development.rb` の `Logger.new(..., <世代>, <大きさ>)`）があるなら、切り出しが空になることがある。そのときは、前の世代のファイルの控えた位置から後ろと、新しいファイルを続けて読む
- Web サーバのワーカーもジョブのワーカーも同じファイルに書く。行のプロセスの印（`#<pid>` など。タグの設定は repo の値）で分ける

## 入口の種類

変更したメソッドの呼び出し元を `grep -rn "<クラス名>" app config lib` で辿る。ジョブを積む呼び出し（`perform_async`・`perform_later`・`Resque.enqueue`・`enqueue_at`）の手前か先かで、入口の種類を分ける。

| 入口の種類 | 動かし方 | 通ったことを示すログ | 終わりの見方 |
|---|---|---|---|
| Web で完結（controller・view・serializer・リクエストから呼ばれる model） | 画面を Chrome で操作するか、API を叩く。ワーカーは起動しない | Web サーバのプロセスの行。`Started <METHOD> "<パス>"` → `Processing by <Controller>#<action>` → 変更が書く SQL・呼び出し → `Completed <ステータス>` の順 | `Completed` の行と画面 |
| ジョブを通る（worker の中か、そこからだけ呼ばれる model・lib） | 画面のボタン（か API）で積み、下の「ジョブを動かす」で 1 件実行する | 積む側: `Processing by …` とジョブの記録の `INSERT`。動く側: 実行したプロセスの行で変更が書く SQL・呼び出し | ジョブの状態（DB）か、実行したプロセスの最後の行。時間で決め打ちしない |
| 両方 | ジョブを通る形で 1 回動かし、積む側と動く側の行をそれぞれの V-NN の根拠にする | 上の 2 つをプロセスで分けて読む | 同上 |

- **Web で完結する変更のためにワーカーを起動しない**。溜まっていた他のジョブまで処理されて、ログと DB に関係の無い行が混ざる
- 定期のジョブや rake タスクからしか呼ばれない変更は、`rails runner` で積むか rake を打ち、「画面からは通していない」と書く

## ジョブを動かす

まず実行のしかたを変更の中身で決める。

- **console でキューから 1 件取り出して実行する**（大半はこれで足りる）: 変更がジョブの処理と、そこから呼ぶ model・lib・メール・ストレージにだけあるとき。ワーカーのプロセスの動きには依らない
- **ワーカーのプロセスを起動して確かめる**（ユーザーに選んでもらう）: 変更が次のどれかに触れるとき
  - ジョブの仕組みの設定（initializer・rake タスク・`Procfile`）
  - fork の前後のフック・接続の張り直し・`at_exit`
  - シグナル・終了の扱い
  - 再試行・重複の抑止・定期実行。複数のワーカーや時間の経過で動きが変わるもの
  - ワーカーのプロセスにだけある環境変数・メモリ・長時間の実行
- 迷ったら、該当する差分の行を示してユーザーに選んでもらう。`AskUserQuestion` では選択肢ごとに、何が起きるかと、選ばないと確かめられないものを 1 行ずつ書く（ワーカーを起動すると、溜まっている他のジョブも処理される。件数を添える）

### Resque のキューから console で 1 件実行する

積むところ・引数の JSON の往復・キューの名前・Resque のフックまで、本番と同じ経路を通る。

```ruby
# rails console（か rails runner）で。画面のボタンで 1 件積んだあと
Resque.size(:<キュー>)               # 積まれている件数
Resque.peek(:<キュー>)               # 先頭のジョブ。class と args が自分の積んだものかを確かめる
job = Resque::Job.reserve(:<キュー>) # 先頭を 1 件取り出す（空なら nil）
job.payload                         # 取り出したものを記録に残す
begin
  job.perform                       # before / around / after のフックを通して処理を呼ぶ
rescue => e
  job.fail(e)                       # ワーカーと同じく failed キューに入れる
  raise
end
```

- 積む前に、手元でワーカーが動いていないことを `ps -Ao pid,command | grep 'resque-'` で見る。動いていたら、どうするかをユーザーに確かめる（自分が起こしたもの以外は止めない）
- `reserve` は誰が積んだかに関係なく先頭を取り出す。`peek` で自分のジョブでなければ取り出さない
- 取り出したジョブは Redis から消える。`perform` まで同じ console で続けて打つ
- ログのプロセスの印は console のものになる。その pid を控えて、動く側の行として読む
- 記録の入口は「キューから console で 1 件実行」と書き、ワーカーのプロセスの動きを確かめる必要が無いと判断した理由も 1 行添える
- Sidekiq など別の仕組みでの 1 件の実行のしかたは repo の値に書く

### ワーカーを起動する（ユーザーが選んだとき）

1. 起こす前に、キューに他のジョブが溜まっていないかを見る
2. Bash ツールの `run_in_background` で起動し、pid を控える。出力は `$OUT/worker.log` に書く
   - Resque なら `env TERM_CHILD=1 QUEUE=<キュー> bundle exec rake resque:work > $OUT/worker.log 2>&1`
   - 起動に失敗したら、直してから積む。ワーカーが無いまま積むと、状態が「実行中」のまま残る
3. 積んだあと、キューの件数が 0 に戻り、ワーカーの pid の行にそのジョブの処理が出ることを見る

`rails runner` から処理を直接呼ぶのは、上のどちらも使えないときだけ。その V-NN の入口を「runner で直接（ジョブの仕組みは通していない）」と書き、未確認の欄にジョブの経路を残す。
