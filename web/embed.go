// Package web holds the setup page and overlay assets, compiled into the
// binary so the server finds them no matter which directory it is started
// from.
package web

import "embed"

// Files contains setup/ and overlay/, served at /setup/… and /overlay/….
//
//go:embed setup overlay
var Files embed.FS
