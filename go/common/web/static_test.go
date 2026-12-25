// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"embed"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

//go:embed all:testdata/dist
var testFS embed.FS

type nopLog struct{}

func (nopLog) Infof(string, ...interface{}) {}

func TestServeEmbeddedFiles(t *testing.T) {
	h := ServeEmbeddedFiles(testFS, "testdata/dist", nopLog{})

	cases := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"root serves index", "/", http.StatusOK, "<title>spa</title>"},
		{"spa route serves index", "/guides/slack-ai-agent", http.StatusOK, "<title>spa</title>"},
		{"directory path serves index without redirect", "/docs", http.StatusOK, "<title>spa</title>"},
		{"directory path with slash serves index", "/docs/", http.StatusOK, "<title>spa</title>"},
		{"file inside directory is served", "/docs/guide.md", http.StatusOK, "# guide"},
		{"asset is served", "/assets/app.css", http.StatusOK, "body{}"},
		{"missing asset is 404", "/assets/missing.js", http.StatusNotFound, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("GET %s: status = %d, want %d", tc.path, rec.Code, tc.wantStatus)
			}
			body, _ := io.ReadAll(rec.Body)
			if tc.wantBody != "" && !strings.Contains(string(body), tc.wantBody) {
				t.Fatalf("GET %s: body = %q, want to contain %q", tc.path, body, tc.wantBody)
			}
		})
	}
}
