package safefs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ErrMountInside は、動かす・消すフォルダの中 (そのフォルダ自身を含む) に何かがマウントされている。
var ErrMountInside = errors.New("中に別のボリュームがマウントされています")

// mountPoints は今マウントされている場所の一覧。テストが「一覧を取れない」を作るための差し込み口。
var mountPoints = systemMountPoints

// RefuseMountInside は path の中に何かがマウントされていれば、その場所と外し方を含む ErrMountInside を返す。一覧か path の実体を
// 取れないときも error (無いとは言えない)。フォルダでないもの (symlink を含む) は nil。
//
// フォルダの rename はマウントごと動き、動いた後は hdiutil detach で外れない。中身を消す道具は、マウント先の中身まで消すか途中で止まる。
// 🚨 木を歩いて volume の番号を比べる形にしない: 大きいフォルダで遅く、歩き終えてから動かすまでの間にマウントされる隙間も延びる。
// 呼んでから動かすまでの間のマウントは見えないので、直前に呼ぶ。
//
// マウントの後に親を深い所へ移して、マウント先の path が 1024 バイトを超えた形は見落とす: 一覧の path の頭が欠ける (実測)。
// 欠けたかを一覧から決められず、長い path が 1 つあるだけで全部を断ることになるので、見ない。
func RefuseMountInside(path string) error {
	parent, err := openDirNoFollow(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("中のマウントを確かめられません: %w", err)
	}
	defer func() { _ = unix.Close(parent) }()
	return refuseMountInsideAt(parent, filepath.Base(path))
}

// refuseMountInsideAt は、親を掴んだ fd から見る RefuseMountInside。
func refuseMountInsideAt(parent int, base string) error {
	dir, err := realDirAt(parent, base)
	if err != nil {
		return fmt.Errorf("中のマウントを確かめられません: %w", err)
	}
	if dir == "" {
		return nil
	}
	points, err := mountPoints()
	if err != nil {
		return fmt.Errorf("マウントの一覧を取れないので、中のマウントを確かめられません: %w", err)
	}
	for _, p := range points {
		if WithinFold(p, dir) { // 区別する volume で別の dir を中と読んでも、断る向き
			return fmt.Errorf("%w: %s (外してからやり直してください: umount '%s')", ErrMountInside, p, strings.ReplaceAll(p, "'", `'\''`))
		}
	}
	return nil
}

// realDirAt は parent の中のフォルダ base の、マウントの一覧と同じ綴りの path (/var は /private/var、大小と濁点の合成はディスク上のもの)。
// フォルダでなければ空。
func realDirAt(parent int, base string) (string, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(parent, base, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return "", nil
	}
	return fullPathAt(parent, base)
}

// fullPathAt は parent の中の base (symlink は辿らない) の今の path (ATTR_CMN_FULLPATH)。
// 🚨 開いて F_GETPATH で取らない: 読む権限の無いフォルダ (書き込み権限だけで rename できる) を開けず、動かせるものまで断る。
func fullPathAt(parent int, base string) (string, error) {
	name, err := unix.BytePtrFromString(base)
	if err != nil {
		return "", err
	}
	attrs := struct {
		bitmapCount, reserved             uint16
		common, volume, dir, file, forkID uint32
	}{bitmapCount: unix.ATTR_BIT_MAP_COUNT, common: unix.ATTR_CMN_FULLPATH}
	var buf [4 + 8 + 2*unix.PathMax]byte // 全体の長さ・path の参照 (位置と長さ)・path
	// 番号で直接呼ぶ理由は treefiler の readEntriesBulk と同じ (x/sys にラッパーが無い)。動かなくなれば error になり、動かす・消す側が断る
	if _, _, errno := unix.Syscall6(unix.SYS_GETATTRLISTAT, uintptr(parent), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&attrs)), //nolint:staticcheck // 上の注記
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), unix.FSOPT_NOFOLLOW); errno != 0 {
		return "", errno
	}
	const refAt = 4
	start := refAt + int(int32(binary.LittleEndian.Uint32(buf[refAt:]))) // 位置は参照そのものから数える
	if start < refAt+8 || start >= len(buf) || buf[start] != '/' {
		return "", errors.New("getattrlistat の記録を読めない")
	}
	return unix.ByteSliceToString(buf[start:]), nil
}

// systemMountPoints は getfsstat の一覧。🚨 MNT_WAIT にしない: 応答しないネットワークの volume を待つ (treefiler は画面の処理の中で返りを待つ)。
func systemMountPoints() ([]string, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	for {
		buf := make([]unix.Statfs_t, n+8)
		got, err := unix.Getfsstat(buf, unix.MNT_NOWAIT)
		if err != nil {
			return nil, err
		}
		if got == len(buf) { // 数えた後に増えて、入り切っていないかもしれない
			n = got * 2
			continue
		}
		if got == 0 { // / は必ずマウントされている
			return nil, errors.New("getfsstat が 0 件を返した")
		}
		points := make([]string, got)
		for i := range points {
			points[i] = unix.ByteSliceToString(buf[i].Mntonname[:])
		}
		return points, nil
	}
}
