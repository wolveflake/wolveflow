// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"net/http"

	"github.com/gorilla/mux"
)

// CORSMiddleware adds CORS headers for development
// In production, CORS should be handled by a reverse proxy (nginx)
// Only enabled when devMode is true
func CORSMiddleware(devMode bool) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if devMode {
				// Allow requests from Vite dev server
				w.Header().Set("Access-Control-Allow-Origin", "http://localhost:5173")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")

				// Handle preflight requests
				if r.Method == "OPTIONS" {
					w.WriteHeader(http.StatusOK)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}
