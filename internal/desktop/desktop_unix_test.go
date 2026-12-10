//go:build !windows

package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLaunchAgent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "LaunchAgents")
	path := filepath.Join(dir, agentLabel+".plist")
	if err := writeAgent(dir, false, "", nil); err != nil {
		t.Fatalf("disabling twice must work: %v", err)
	}
	exe := `/Applications/News & <Desk>.app/Contents/MacOS/newsdesk`
	if err := writeAgent(dir, true, exe, []string{"--serve"}); err != nil {
		t.Fatal(err)
	}
	if plutil, err := exec.LookPath("plutil"); err == nil {
		for key, want := range map[string]string{
			"ProgramArguments.0": exe, "ProgramArguments.1": "--serve", "RunAtLoad": "true", "Label": agentLabel,
		} {
			out, err := exec.Command(plutil, "-extract", key, "raw", "-n", path).CombinedOutput()
			if err != nil || string(out) != want {
				t.Errorf("%s: %q, %v", key, out, err)
			}
		}
	}
	if err := writeAgent(dir, false, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("login item still there")
	}
	err := writeAgent(dir, true, "/private/var/folders/x/AppTranslocation/y/newsdesk", nil)
	if !errors.Is(err, ErrTranslocated) {
		t.Fatal(err)
	}
}
