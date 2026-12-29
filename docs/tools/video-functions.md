# 動画のシェル関数と修復の道具 (repair / repair-mp4-editlist / repair-mp4-aac / av1ify / concat)

`zshlib/` に定義している動画処理のシェル関数。

## repair

問題のある動画ファイルを修復します。

```bash
repair movie.mp4           # 単一ファイル
repair *.mp4 *.ts          # 複数ファイル
repair -h                  # ヘルプ
```

- mpegtsなど問題のあるコンテナをMP4に変換
- 異常なフレームレート（240fps超）を自動で30fpsに正規化
- 可能な限りストリームコピー（無劣化）
- 対応形式: `.mp4`, `.m4v`, `.mov`, `.ts`, `.mts`, `.m2ts`
- 出力: `*-repaired.mp4`
- 依存: `ffmpeg`, `ffprobe`

## repair-mp4-editlist (`bin/`)

「映像が出ない」「長さがおかしい」MP4 / MOV のうち、edit list が壊れたもの (同じ区間を重ねて再生する・再生時間が実データより長い) を、再エンコードせずに作り直します。

```bash
repair-mp4-editlist --check movie.mp4   # 診断だけ (rc=3 で異常あり)
repair-mp4-editlist movie.mp4           # movie_fixed.mp4 を作る。元は変えない
repair-mp4-editlist --help              # 判定の条件・対象外・終了コード
```

time_base の破損は `repair-mp4-timebase`、音声の途中の破損は `repair-mp4-aac`、コンテナやフレームレートの問題は `repair`、全体のデコード検証だけなら `validate-mp4` を使います。

## repair-mp4-aac (`bin/`)

AAC 音声の途中が壊れた MP4 / MOV の、壊れた所だけを同じ長さの無音に差し替えます。`av1ify` / `validate-mp4` が `decode-error` にした動画は、まずこれの `--check` で音声の破損かどうかを見ます。

```bash
repair-mp4-aac --check movie.mp4   # 診断だけ。壊れた場所と長さを出す (rc=3 で異常あり)
repair-mp4-aac movie.mp4           # movie_fixed.mp4 を作る。元は変えない
repair-mp4-aac --help              # 判定の条件・対象外・出力の名前・終了コード
```

- 再エンコードも作り直しもしないので、映像・長さ・ほかの音は変わらない。欠けた音は戻らず、そこは無音になる
- `av1ify` の `movie-check_ng-decode-error-enc.mp4` を渡すと、デコードエラーが無くなったときは `movie-enc.mp4` を作る
- 映像の破損は直さない。元の動画の映像も壊れているときは、`av1ify` の出力 (映像は変換し直されている) に掛ける

## av1ify

動画ファイルをAV1形式のMP4に変換します。

```bash
av1ify movie.avi           # 単一ファイル
av1ify /path/to/dir        # ディレクトリ内を再帰処理
av1ify -f list.txt         # ファイルリストから処理
av1ify                     # 引数なし: クリップボードのパス（1行1パス）を確認して処理
av1c                       # 720p+30fps プリセット + 成功時に元ファイルをゴミ箱へ（引数なしはクリップボード）
av1ify /path/to/dir --dry-run  # 変更せず実行内容だけ確認
AV1_CRF=35 av1ify movie.mp4  # CRF指定
```

- SVT-AV1エンコーダを使用（なければAOM-AV1にフォールバック）
- 引数なしで呼ぶとクリップボードを1行1パスとして読み、一覧表示して `[y/N]` 確認後に処理（大量のパスをターミナルへ貼ると文字が落ちる事故を避けるため）。見つからないパスは除外して続行。表示は絶対パス化 + symlink 解決済みで、ディレクトリ行は配下の件数を出す（一覧が実際の処理範囲を表すようにするため）
- 発火するのは**対話シェルで打ったときだけ**。Finder アクション・CI・`bin/av1ify` や `bin/binav1c` の直叩き（= 非対話）では発火せずヘルプを表示する
- `av1c`（`--compact` + 成功時に元ファイルをゴミ箱へ）も対話シェルでは関数なので引数なしでクリップボードを読む。確認プロンプトは赤字の削除警告つき。**マッチ0件の glob で引数が消えた `av1c **/*.mkv(N)` もこの確認に化ける**ので、一覧を読んでから答えること（既定は No）
- 解像度に応じてCRFを自動調整
- 音声は可能な限りコピー、非対応形式はAACに再エンコード
- `--dry-run` で実行内容のみ表示（ファイルを変更しない）
- 対応形式: `.avi`, `.mkv`, `.rm`, `.wmv`, `.mpg`, `.mpeg`, `.mov`, `.mp4`, `.flv`, `.webm`, `.3gp`, `.ts`
- 出力: `*-enc.mp4`
- **同じファイルへの二重実行は `lockman` で防ぐ**。1 ファイル 1 ロックで、他プロセスが
  処理中なら SKIP して次へ進む。ロックが無いと、一時出力 `*-enc.mp4.in_progress` が
  入力パスから決まる決定論的な名前なので、片方がもう片方の作業中ファイルを消したうえで
  「検証 OK」と判定して元ファイルをゴミ箱へ送る (2026-09-08 に再現確認)
  - ロックの置き場は `~/.lockman/av1c/<パスのハッシュ>/`。`AV1IFY_LOCK_ROOT` で変更できる
  - **同一マシン内の排他**。複数マシンから同じ共有を触るなら `AV1IFY_LOCK_ROOT` を
    共有上のパスへ向ける (lockman 自体は SMB 越しを想定して作られている)
  - 処理した本数ぶんの空ディレクトリ (1 本 4KB) が溜まる。**アイドル時に
    `rm -rf ~/.lockman/av1c` で片付く**。実行中に消すと、走っているプロセスの
    lease が飛ぶので消さないこと
  - `lockman` が PATH に無いときは警告を出して排他なしで続行する (知らせずに進めない)
- 依存: `ffmpeg`, `ffprobe` (SVT-AV1サポート付き)

## mp3toaac

MP3音声の動画を、映像をコピーしたままAAC-LC (96 kbps以下) のMP4に変換し、出力を検証します。

```bash
mp3toaac movie.mp4                 # 単一ファイル
mp3toaac a.mp4 'b c.mp4' d\ e.mp4   # 複数ファイル (Finder でコピーして引数の位置に貼り付けた形もこれ)
mp3toaac                           # 引数なし: Finder でコピーしたファイル・コピーしたパスを一覧で確認して変換
```

- 複数のときは、失敗したものがあっても残りを続け、終了コード1を返す。`--output` は入力が1つのときだけ使える
- 最後に結果の一覧を出す (1ファイルでも、途中でCtrl-Cで止めても)。成功は出力名・音声のビットレートとサイズの前後、失敗は理由を出す
- 引数なしの読み取りはav1ifyと同じ処理で、対話シェルで打ったときだけ動く。`mp3toaac --allow-damaged-audio` のようにオプションだけのときも読み取る。ディレクトリは配下の動画を対象にする
- 元のMP3が低いビットレートなら、それを超えないように2%ほど低い値で変換する (例: 64 kbps → 62 kbps)。変換後の実際の値が元を超えたら失敗にして出力を残さない
- 変換の前に元のMP3を全編デコードし、デコードできない箇所があれば変換しない (ffmpegは壊れた箇所を飛ばして変換を成功させるため、出力の検証では見つからない)。
  音の欠けやノイズを承知で変換するときは `mp3toaac --allow-damaged-audio movie.mp4`
- デコーダーがエラーにしない破損 (フレームの中の音のデータだけが化けたもの) は検出できない。大事なものは、変換元を消す前に聴いて確かめる

## concat

複数の動画ファイルを無劣化で結合します。

```bash
concat video_001.mp4 video_002.mp4 video_003.mp4  # 連番ファイルを結合
concat --force video1.mp4 video2.mp4               # コーデック不一致でも強制実行
concat -h                                          # ヘルプ
```

- FFmpegのconcat demuxerを使用して無劣化結合
- 同一コーデック・フォーマットの動画を高速に連結
- ファイル名の連続性（連番パターン）を自動チェック
- コーデック・解像度の不一致を検出
- クラウドストレージ（Dropbox等）の自動プリフェッチに対応
- 対応形式: `.mp4`, `.avi`, `.mov`, `.mkv`, `.webm`, `.flv`, `.wmv`, `.m4v`, `.mpg`, `.mpeg`, `.3gp`, `.ts`, `.m2ts`
- 出力: 共通プレフィックス + `.mp4` (例: `video_001.mp4, video_002.mp4` → `video.mp4`)
- 依存: `ffmpeg`, `ffprobe`
