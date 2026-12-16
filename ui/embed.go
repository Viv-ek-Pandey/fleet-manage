package uiembed

import "embed"

// Files contains the operator UI used by the UI server.
//
//go:embed index.html styles.css js/*.js
var Files embed.FS
