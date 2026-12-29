package safefs_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"safefs"
	"safefs/sandbox"
)

// mkdir は d の下にフォルダを作り、その path を返す。
func mkdir(t *testing.T, elem ...string) string {
	t.Helper()
	p := filepath.Join(elem...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTrashMoveRefusesMountInside(t *testing.T) {
	d := tempDir(t)
	src := mkdir(t, d, "com.docker 'install")
	sandbox.MountImage(t, filepath.Join(src, "deep", "mnt"))
	trash := filepath.Join(d, "Trash")

	// name は今のディスク上の名前 (src の綴りと大小が違うことがある)
	refused := func(t *testing.T, src, name string) {
		t.Helper()
		real, rerr := filepath.EvalSymlinks(d)
		if rerr != nil {
			t.Fatal(rerr)
		}
		real = filepath.Join(real, name, "deep", "mnt")
		_, err := safefs.TrashMove(src, trash, ident(t, src), sb.Guard)
		if !errors.Is(err, safefs.ErrMountInside) {
			t.Fatalf("err = %v, want ErrMountInside", err)
		}
		if !strings.Contains(err.Error(), real) || !strings.Contains(err.Error(), "umount '"+strings.ReplaceAll(real, "'", `'\''`)+"'") {
			t.Errorf("マウント先と外し方が理由に無い: %v", err)
		}
		if got := read(t, filepath.Join(src, "deep", "mnt", sandbox.MountedFile)); got != "inside\n" {
			t.Errorf("マウント先の中身 = %q", got)
		}
		if ents, _ := os.ReadDir(trash); len(ents) != 0 {
			t.Errorf("ゴミ箱に入った: %v", ents)
		}
	}
	refused(t, src, filepath.Base(src))

	t.Run("大小の違う綴り", func(t *testing.T) {
		upper := filepath.Join(d, strings.ToUpper(filepath.Base(src)))
		if _, err := os.Lstat(upper); err != nil {
			t.Skip("大小を区別する volume")
		}
		refused(t, upper, filepath.Base(src))
	})
	t.Run("マウント先そのもの", func(t *testing.T) {
		if err := safefs.RefuseMountInside(filepath.Join(src, "deep", "mnt")); !errors.Is(err, safefs.ErrMountInside) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("名前の先頭が同じだけの隣", func(t *testing.T) {
		next := mkdir(t, d, "com.docker")
		if _, err := safefs.TrashMove(next, trash+"2", ident(t, next), sb.Guard); err != nil {
			t.Errorf("断った: %v", err)
		}
	})
	t.Run("マウントした後に親を改名", func(t *testing.T) {
		renamed := filepath.Join(d, "renamed")
		if err := os.Rename(src, renamed); err != nil {
			t.Fatal(err)
		}
		refused(t, renamed, "renamed")
	})
}

// 読む権限が無くても、書き込み権限だけで動かせる。中のマウントも、読めないまま見つける。
func TestTrashMoveOfUnreadableDir(t *testing.T) {
	d := tempDir(t)
	lock := func(dir string) {
		if err := os.Chmod(dir, 0o300); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}
	mounted := mkdir(t, d, "mounted")
	sandbox.MountImage(t, filepath.Join(mounted, "mnt"))
	lock(mounted)
	if _, err := safefs.TrashMove(mounted, filepath.Join(d, "Trash"), ident(t, mounted), sb.Guard); !errors.Is(err, safefs.ErrMountInside) {
		t.Errorf("err = %v, want ErrMountInside", err)
	}
	free := mkdir(t, d, "free")
	lock(free)
	dst, err := safefs.TrashMove(free, filepath.Join(d, "Trash"), ident(t, free), sb.Guard)
	if err != nil {
		t.Fatalf("移せない: %v", err)
	}
	_ = os.Chmod(dst, 0o755)
}

func TestTrashMoveRefusesWhenMountsUnknown(t *testing.T) {
	d := tempDir(t)
	src := mkdir(t, d, "a")
	safefs.SetMountPoints(t, func() ([]string, error) { return nil, errors.New("boom") })
	if _, err := safefs.TrashMove(src, filepath.Join(d, "Trash"), ident(t, src), sb.Guard); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(src); err != nil {
		t.Errorf("移した: %v", err)
	}
}

// フォルダでないものは一覧を取らずに通す (symlink の先にマウントがあっても、動くのは link だけ)。
func TestRefuseMountInsideIgnoresNonDirectories(t *testing.T) {
	d := tempDir(t)
	write(t, filepath.Join(d, "f"), "x")
	if err := os.Symlink("/", filepath.Join(d, "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"f", "link"} {
		if err := safefs.RefuseMountInside(filepath.Join(d, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := safefs.RefuseMountInside(filepath.Join(d, "none")); err == nil {
		t.Error("無いものを「マウントは無い」と答えた")
	}
}
