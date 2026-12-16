// Command newsdesk opens the NewsDesk UI in the default browser.
//
// The program the user starts is a short-lived launcher. It makes sure the
// background service (the same binary with --serve) is running, opens the
// browser and exits. If it stayed, macOS would not start it again on the next
// double-click and the browser would not reopen.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"newsdesk/internal/core"
	"newsdesk/internal/desktop"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	// Older macOS versions add a process number when Finder starts an app.
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-psn_") })

	flags := flag.NewFlagSet("newsdesk", flag.ContinueOnError)
	flags.SetOutput(stderr)
	isService := flags.Bool("serve", false, "run the background service")
	version := flags.Bool("version", false, "print the version")
	noBrowser := flags.Bool("no-browser", false, "print the address instead of opening the browser")
	quit := flags.Bool("quit", false, "stop the background service, if it runs, and wait until it has stopped")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *version {
		fmt.Fprintln(stdout, "NewsDesk", core.Version)
		return 0
	}

	dir, err := desktop.DataDir()
	if err != nil {
		err = fmt.Errorf("NewsDesk cannot use its data folder.\n\n%w", err)
	} else if *isService {
		err = serve(dir)
	} else if *quit {
		err = stopService(context.Background(), dir)
	} else {
		err = launch(context.Background(), dir, *noBrowser, stdout)
	}
	if err == nil {
		return 0
	}
	// The launcher reads the service's stderr to explain why it did not start.
	fmt.Fprintln(stderr, err)
	if !*isService && !*noBrowser && !*quit {
		desktop.ShowError("NewsDesk could not start", err.Error())
	}
	return 1
}

// Files in the data folder.
func runPath(dir string) string          { return filepath.Join(dir, "run.json") }
func serviceLockPath(dir string) string  { return filepath.Join(dir, "service.lock") }
func launcherLockPath(dir string) string { return filepath.Join(dir, "launcher.lock") }
func logPath(dir string) string          { return filepath.Join(dir, "logs", "newsdesk.log") }
func stderrPath(dir string) string       { return filepath.Join(dir, "logs", "service-stderr.log") }

var errNotRunning = errors.New("the service is not running")
