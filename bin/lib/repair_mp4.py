"""bin/repair-mp4-* の共通部分: 引数の読み取り・終了コードの集計・一時ファイル・出力の公開・全体のデコード検証。

使う側は、この dir を sys.path の先頭に足す前に `sys.dont_write_bytecode = True` にする
(しないと、実行しただけで作業ツリーの bin/lib に __pycache__ ができる)。
"""

import contextlib
import os
import shutil
import struct
import subprocess
import sys
import tempfile
from pathlib import Path

SEVERITY = [0, 3, 4, 65, 1]


class Unsupported(Exception):
    pass


class RepairFailed(Exception):
    pass


def run(command):
    return subprocess.run(command, stdin=subprocess.DEVNULL, capture_output=True, text=True, errors="replace")


def top_boxes(path):
    """ファイル直下の box を (type, 中身の位置, 中身の大きさ) で返す。box がファイルの終わりを越えていたら Unsupported。"""
    total = os.path.getsize(path)
    with open(path, "rb") as f:
        pos = 0
        while pos + 8 <= total:
            f.seek(pos)
            size, kind = struct.unpack(">I4s", f.read(8))
            head = 8
            if size == 1:
                ext = f.read(8)
                if len(ext) != 8:
                    return
                size = struct.unpack(">Q", ext)[0]
                head = 16
            elif size == 0:
                size = total - pos
            if size < head or pos + size > total:
                raise Unsupported("途中で切れているか、MP4/MOV ではない")
            yield kind, pos + head, size - head
            pos += size


@contextlib.contextmanager
def temp_beside(source, prefix):
    """source と同じ dir の一時ファイル。publish されずに抜けたら消す。"""
    handle, temp = tempfile.mkstemp(dir=source.parent, prefix=prefix, suffix=source.suffix)
    os.close(handle)
    try:
        yield temp
    finally:
        if os.path.lexists(temp):
            os.unlink(temp)


def refuse_existing(output):
    if os.path.lexists(output):
        raise RepairFailed(f"出力先が既にある: {output}")


def publish(temp, source, output):
    """output が無いときだけ、権限を source に揃えた temp を output にする。"""
    os.chmod(temp, source.stat().st_mode & 0o666)
    try:
        os.link(temp, output)  # 既にあれば失敗する
    except FileExistsError:
        raise RepairFailed(f"出力先が既にある: {output}")
    except OSError:  # hard link の無い filesystem
        refuse_existing(output)
        os.rename(temp, output)


def decode_errors(path):
    """映像と音声を最後までデコードし、エラーの行の一覧を返す。"""
    decoded = run(["ffmpeg", "-nostdin", "-v", "error", "-i", f"file:{path}",
                   "-map", "0:v?", "-map", "0:a?", "-f", "null", "-"])
    errors = decoded.stderr.strip().splitlines()
    if decoded.returncode and not errors:
        errors = [f"ffmpeg が rc={decoded.returncode} で終了"]
    return errors


def report(output, errors):
    """出力先とデコードエラーを表示し、終了コードを返す。"""
    print(f"  出力: {output}")
    if errors:
        print(f"warn: {output}: デコードエラー {len(errors)} 行 (先頭: {errors[0]})", file=sys.stderr)
        return 4
    return 0


def main(argv, doc, handle, check_needs=()):
    """handle(source, check_only) をファイルごとに呼び、一番重い終了コードを返す。

    check_needs は --check でも要る外部コマンド。修復には ffmpeg と ffprobe の両方が要る。
    """
    check_only, files, options_done = False, [], False
    for arg in argv:
        if options_done or not arg.startswith("-"):
            files.append(Path(arg))
        elif arg == "--":
            options_done = True
        elif arg == "--check":
            check_only = True
        elif arg in ("-h", "--help"):
            print(doc)
            return 0
        else:
            print(f"知らないオプション: {arg}", file=sys.stderr)
            return 64
    if not files:
        print("ファイルを指定する (--help で説明)", file=sys.stderr)
        return 64
    missing = [tool for tool in (check_needs if check_only else ("ffmpeg", "ffprobe")) if not shutil.which(tool)]
    if missing:
        print(f"{' / '.join(missing)} が見つからない", file=sys.stderr)
        return 1

    codes = [0]
    for source in files:
        try:
            if not source.is_file():
                raise Unsupported("通常のファイルではない")
            codes.append(handle(source, check_only))
        except Unsupported as error:
            print(f"warn: {source}: 対象外: {error}", file=sys.stderr)
            codes.append(65)
        except (RepairFailed, OSError) as error:
            print(f"warn: {source}: 失敗: {error}", file=sys.stderr)
            codes.append(1)
    return max(codes, key=SEVERITY.index)
