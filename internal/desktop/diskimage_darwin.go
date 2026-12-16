package desktop

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// FromDiskImage reports whether exe runs from a read-only volume such as the
// mounted NewsDesk disk image. The service would keep the image from being
// ejected, and the next version could not replace it.
func FromDiskImage(exe string) bool {
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	if !strings.HasPrefix(exe, "/Volumes/") {
		return false
	}
	var st unix.Statfs_t
	return unix.Statfs(exe, &st) == nil && st.Flags&unix.MNT_RDONLY != 0
}
