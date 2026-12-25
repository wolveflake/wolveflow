// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
)

// ServeEmbeddedFiles serves embedded frontend files with SPA routing support
// For non-asset requests (no file extension), it serves index.html to support client-side routing
func ServeEmbeddedFiles(embedFS embed.FS, prefix string, log interface{ Infof(string, ...interface{}) }) http.Handler {
	// Strip prefix and get the sub-filesystem
	stripped, err := fs.Sub(embedFS, prefix)
	if err != nil {
		panic("failed to create sub-filesystem: " + err.Error())
	}

	fileServer := http.FileServer(http.FS(stripped))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originalPath := r.URL.Path
		path := r.URL.Path

		// Clean the path
		if path == "/" || path == "/index.html" {
			path = "index.html"
		} else {
			path = strings.TrimPrefix(path, "/")
		}

		log.Infof("ServeEmbeddedFiles: originalPath=%s, cleanedPath=%s", originalPath, path)

		// Check if file exists. A directory (e.g. "docs/" holding static
		// assets) is not servable itself: treat it as an SPA route instead of
		// letting FileServer redirect to a trailing slash or list its contents.
		info, err := fs.Stat(stripped, path)
		if err == nil && info.IsDir() && path != "index.html" {
			log.Infof("ServeEmbeddedFiles: %s is a directory, serving index.html for SPA route", path)
			path = "index.html"
		} else if err != nil {
			log.Infof("ServeEmbeddedFiles: file not found: %s, error: %v", path, err)
			// File doesn't exist - check if it's an asset or a route
			ext := filepath.Ext(path)
			if ext == "" || !isAssetExtension(ext) {
				// No extension or not an asset - serve index.html for SPA routing
				path = "index.html"
				log.Infof("ServeEmbeddedFiles: serving index.html for SPA route")
			} else {
				// Asset doesn't exist - return 404
				log.Infof("ServeEmbeddedFiles: asset not found, returning 404")
				http.NotFound(w, r)
				return
			}
		} else {
			log.Infof("ServeEmbeddedFiles: file found: %s", path)
		}

		// For index.html, serve directly to avoid FileServer redirects
		if path == "index.html" {
			log.Infof("ServeEmbeddedFiles: serving index.html directly")
			file, err := stripped.Open(path)
			if err != nil {
				log.Infof("ServeEmbeddedFiles: frontend assets unavailable, failed to open index.html: %v", err)
				http.Error(w, "Frontend assets are not available. Build the web UI first: (cd web && npm ci && npm run build).", http.StatusServiceUnavailable)
				return
			}
			defer file.Close()

			stat, err := file.Stat()
			if err != nil {
				log.Infof("ServeEmbeddedFiles: failed to stat index.html: %v", err)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, "index.html", stat.ModTime(), file.(io.ReadSeeker))
			return
		}

		// For other files, use FileServer
		r.URL.Path = "/" + path
		log.Infof("ServeEmbeddedFiles: serving file with FileServer, path: %s", r.URL.Path)
		fileServer.ServeHTTP(w, r)
	})
}

// isAssetExtension checks if the file extension is for a static asset
func isAssetExtension(ext string) bool {
	assetExtensions := []string{
		".js", ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg",
		".ico", ".woff", ".woff2", ".ttf", ".eot", ".json",
		".map", ".txt", ".xml",
	}

	ext = strings.ToLower(ext)
	for _, assetExt := range assetExtensions {
		if ext == assetExt {
			return true
		}
	}
	return false
}
