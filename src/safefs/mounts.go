package safefs

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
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
	fd, err := unix.Openat(parent, base, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer func() { _ = unix.Close(fd) }()
	return fdPath(fd)
}

// fdPath は開いた fd の今の path (F_GETPATH)。
func fdPath(fd int) (string, error) {
	var buf [unix.PathMax]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), unix.F_GETPATH, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 {
		return "", errno
	}
	return unix.ByteSliceToString(buf[:]), nil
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
