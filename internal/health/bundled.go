package health

import (
	"io/fs"
	"regexp"
	"sync"

	plugin "newsdesk/companion"
)

var versionLine = regexp.MustCompile(`(?m)^\s*\*\s*Version:\s*(\S+)`)

// bundledPlugin is the version of the NewsDesk plugin this app hands out.
var bundledPlugin = sync.OnceValue(func() string {
	b, err := fs.ReadFile(plugin.Files, plugin.Folder+"/newsdesk-companion.php")
	if m := versionLine.FindSubmatch(b); err == nil && m != nil {
		return string(m[1])
	}
	return ""
})
