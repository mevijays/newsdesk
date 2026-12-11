// Package companion holds the NewsDesk Companion WordPress plugin, so that the
// app can hand it to the user as a zip file.
package companion

import "embed"

// Files is the plugin folder newsdesk-companion.
//
//go:embed newsdesk-companion
var Files embed.FS

// Folder is the plugin's folder name, which WordPress uses as its slug.
const Folder = "newsdesk-companion"
