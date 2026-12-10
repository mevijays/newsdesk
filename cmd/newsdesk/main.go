// Command newsdesk opens the NewsDesk UI in the default browser.
//
// Foundation version: serves the embedded UI only. Package C replaces this with
// the launcher and background service described in docs/IMPLEMENTATION_PLAN.md.
package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"

	"newsdesk/internal/core"
	"newsdesk/web"
)

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + ln.Addr().String()
	fmt.Println("NewsDesk", core.Version, url)
	var open *exec.Cmd
	if runtime.GOOS == "windows" {
		open = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	} else {
		open = exec.Command("open", url)
	}
	if err := open.Start(); err != nil {
		log.Print(err)
	}
	log.Fatal(http.Serve(ln, http.FileServerFS(web.Files())))
}
