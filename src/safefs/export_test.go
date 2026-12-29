package safefs

import "testing"

// SetMountPoints は、マウントの一覧をこのテストの間だけ差し替える。
func SetMountPoints(t *testing.T, f func() ([]string, error)) {
	old := mountPoints
	mountPoints = f
	t.Cleanup(func() { mountPoints = old })
}
