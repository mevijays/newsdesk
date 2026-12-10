//go:build !windows

// The only supported system here is macOS. The tag is wider so that the package
// still compiles on Linux for tooling.

package desktop

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	isWindows  = false
	agentLabel = "app.newsdesk.service"
)

func hide(string) error { return nil } // dot folders are hidden already

func lockFile(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case errors.Is(err, syscall.EINTR):
		case errors.Is(err, syscall.EWOULDBLOCK):
			return ErrLocked
		default:
			return err
		}
	}
}

// A new session keeps launchd from ending the service with the launcher's process group.
func detachedAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func openBrowser(address string) error { return exec.Command("/usr/bin/open", address).Run() }

// ShowError shows a dialog and waits until it is closed. The texts are passed as
// arguments, never as script source.
func ShowError(title, message string) {
	exec.Command("/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "activate",
		"-e", "display alert (item 1 of argv) message (item 2 of argv) as critical",
		"-e", "end run",
		title, message).Run()
}

func setStartAtLogin(enabled bool, exe string, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return writeAgent(filepath.Join(home, "Library", "LaunchAgents"), enabled, exe, args)
}

// writeAgent only changes the file. launchd reads it at the next login, so
// nothing is started or stopped now.
func writeAgent(dir string, enabled bool, exe string, args []string) error {
	path := filepath.Join(dir, agentLabel+".plist")
	if !enabled {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if strings.Contains(exe, "/AppTranslocation/") {
		return ErrTranslocated
	}
	var b bytes.Buffer
	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + agentLabel + `</string>
<key>ProgramArguments</key><array>`)
	for _, a := range append([]string{exe}, args...) {
		b.WriteString("<string>")
		if err := xml.EscapeText(&b, []byte(a)); err != nil {
			return err
		}
		b.WriteString("</string>")
	}
	b.WriteString(`</array>
<key>RunAtLoad</key><true/>
</dict></plist>
`)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(path, b.Bytes(), 0o644)
}
