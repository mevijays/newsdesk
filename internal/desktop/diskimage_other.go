//go:build !darwin

package desktop

// FromDiskImage is about macOS disk images; elsewhere it is always false.
func FromDiskImage(string) bool { return false }
