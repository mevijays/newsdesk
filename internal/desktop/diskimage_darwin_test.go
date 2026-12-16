package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFromDiskImage(t *testing.T) {
	if testing.Short() {
		t.Skip("makes and mounts a disk image")
	}
	src := t.TempDir()
	exe := filepath.Join(src, "NewsDesk")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if FromDiskImage(exe) {
		t.Fatal("a file in a normal folder counts as on a disk image")
	}
	img := filepath.Join(t.TempDir(), "test.dmg")
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-srcfolder", src, "-format", "UDZO", "-volname", "NewsDeskTest", img).CombinedOutput(); err != nil {
		t.Skipf("hdiutil create: %v %s", err, out)
	}
	mnt := filepath.Join("/Volumes", "NewsDeskTest-"+filepath.Base(t.TempDir()))
	if out, err := exec.Command("hdiutil", "attach", "-quiet", "-nobrowse", "-readonly", "-mountpoint", mnt, img).CombinedOutput(); err != nil {
		t.Skipf("hdiutil attach: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("hdiutil", "detach", "-quiet", "-force", mnt).Run() })
	if !FromDiskImage(filepath.Join(mnt, "NewsDesk")) {
		t.Fatal("a file on a mounted read-only disk image is not recognised")
	}
}
