package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"safefs"
)

// MountTB は MountImage が使う *testing.T の面。
type MountTB interface {
	TB
	Errorf(format string, args ...any)
	TempDir() string
}

// MountedFile は MountImage が作るボリュームの中に置くファイルの名前 (中身まで消えていないかを、呼び出し側が見る)。
const MountedFile = "inside.txt"

// MountImage は書き込める小さなディスクイメージを作って point (無ければ作る) にマウントし、終わりに外す。os.TempDir() の外は Fatal。
// 終わりの時点で親が改名・移動されていても、装置の名前で今の場所を引いて外す。
// go test を途中で止める (signal・-timeout) と外されずに残る。mount の出力から os.TempDir() の下の行を探し、umount <場所> と hdiutil detach <装置> で外す。
// 🚨 point を含む一時 dir は、これより先に t.TempDir() で作る: 後始末は逆順なので、後に作ると、外す前に中身ごと消しに行く。
func MountImage(t MountTB, point string) {
	t.Helper()
	tmp := filepath.Dir(resolve(filepath.Join(os.TempDir(), "x")))
	if !safefs.Within(resolve(point), tmp) {
		t.Fatal(fmt.Sprintf("sandbox: os.TempDir() (%s) の配下でない場所にはマウントできません: %s", tmp, point))
		return
	}
	if err := os.MkdirAll(point, 0o755); err != nil {
		t.Fatal(err)
		return
	}
	img := filepath.Join(t.TempDir(), "volume.dmg")
	var out []byte
	var err error
	for range 3 { // CI の runner では、作った直後の装置を別のプロセスが掴み、Resource busy で落ちることがある
		if out, err = exec.Command("hdiutil", "create", "-size", "2m", "-fs", "HFS+", "-layout", "NONE", "-volname", "safefs-test", "-ov", img).CombinedOutput(); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(fmt.Sprintf("hdiutil create: %v\n%s", err, out))
		return
	}
	out, err = exec.Command("hdiutil", "attach", "-nobrowse", "-noverify", "-mountpoint", point, img).Output()
	dev := ""
	for _, f := range strings.Fields(string(out)) {
		if strings.HasPrefix(f, "/dev/") {
			dev = f
			break
		}
	}
	if err != nil || dev == "" {
		t.Fatal(fmt.Sprintf("hdiutil attach: %v\n%s", err, out))
		return
	}
	t.Cleanup(func() {
		at, err := mountedAt(dev)
		if err == nil && at != "" {
			err = unix.Unmount(at, unix.MNT_FORCE)
		}
		if err != nil {
			t.Errorf("テストのイメージ (%s) を外せない。umount '%s' と hdiutil detach %s を手で打つ: %v", dev, at, dev, err)
			return
		}
		if out, err := exec.Command("hdiutil", "detach", dev).CombinedOutput(); err != nil {
			t.Errorf("hdiutil detach %s: %v\n%s", dev, err, out)
		}
	})
	if err := os.WriteFile(filepath.Join(point, MountedFile), []byte("inside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mountedAt は装置 dev が今マウントされている場所 (されていなければ空)。
func mountedAt(dev string) (string, error) {
	buf := make([]unix.Statfs_t, 256)
	n, err := unix.Getfsstat(buf, unix.MNT_NOWAIT)
	if err != nil {
		return "", err
	}
	for i := range buf[:n] {
		if unix.ByteSliceToString(buf[i].Mntfromname[:]) == dev {
			return unix.ByteSliceToString(buf[i].Mntonname[:]), nil
		}
	}
	return "", nil
}
