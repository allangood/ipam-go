// Package web holds the built frontend (web/dist), embedded into the binary.
// Build it first with `cd web && npm run build` (the Dockerfile does this).
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
