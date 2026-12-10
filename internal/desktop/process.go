package desktop

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
)

// StartDetached runs exe in the background so that it outlives this process.
// dir should be a folder that always exists; a service left in the folder of a
// mounted disk image would stop it from being ejected.
func StartDetached(exe, dir string, stderr *os.File, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Stderr = stderr
	cmd.SysProcAttr = detachedAttr()
	return cmd, cmd.Start()
}

// OpenBrowser opens an http or https address in the default browser. No shell is involved.
func OpenBrowser(address string) error {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("not a web address") // without the address: it may hold a launch token
	}
	return openBrowser(u.String())
}

// ErrTranslocated is returned when macOS runs a downloaded app from a temporary copy.
var ErrTranslocated = errors.New("move NewsDesk to the Applications folder and open it from there first")

// SetStartAtLogin adds or removes the login item that runs exe with args.
// Calling it again with a new exe updates the entry.
func SetStartAtLogin(enabled bool, exe string, args ...string) error {
	return setStartAtLogin(enabled, exe, args)
}
