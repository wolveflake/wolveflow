// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package console embeds the local console, the web UI that `wolveflow serve`
// serves. Build it with (cd web && npm run build), which also builds the
// hosted app in //web.
package console

import (
	"embed"
	"net/http"

	commonweb "github.com/wolveflake/wolveflow/go/common/web"
)

//go:embed all:dist
var staticFiles embed.FS

// ServeFrontend returns an HTTP handler for the embedded console. It serves
// index.html for routes that are not assets, as a single-page app needs.
func ServeFrontend(log interface{ Infof(string, ...interface{}) }) http.Handler {
	return commonweb.ServeEmbeddedFiles(staticFiles, "dist", log)
}
