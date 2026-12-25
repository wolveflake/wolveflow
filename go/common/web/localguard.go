// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"net"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

// LocalOnlyParams configures LocalOnlyMiddleware.
type LocalOnlyParams struct {
	// TrustedOrigins are extra origins (scheme://host[:port]) allowed to make
	// cross-origin writes, e.g. a UI dev server on another port.
	TrustedOrigins []string
	// PublicPathPrefixes skip the Host check. Use it for endpoints that are
	// meant to be reached through a tunnel or reverse proxy, such as inbound
	// webhooks, which authenticate requests themselves.
	PublicPathPrefixes []string
}

// LocalOnlyMiddleware protects an unauthenticated API that listens on a
// developer machine from being driven by web pages open in the developer's
// browser. It rejects:
//
//   - Cross-origin writes. Browsers send Sec-Fetch-Site / Origin headers that
//     identify the calling page; non-browser clients (curl, SDKs, MCP agents)
//     send neither and pass.
//   - DNS rebinding: a request that arrived on a loopback address but names a
//     non-loopback Host. A rebound page sees its own origin as same-origin, so
//     only the Host header gives it away.
//
// It is not a substitute for authentication on a shared network interface.
func LocalOnlyMiddleware(params LocalOnlyParams) (mux.MiddlewareFunc, error) {
	cop := http.NewCrossOriginProtection()
	for _, origin := range params.TrustedOrigins {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "cross-origin request rejected: this local API only accepts requests from non-browser clients or the same origin", http.StatusForbidden)
	}))

	return func(next http.Handler) http.Handler {
		protected := cop.Handler(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hasPrefix(r.URL.Path, params.PublicPathPrefixes) && arrivedOnLoopback(r) && !isLoopbackHost(r.Host) {
				http.Error(w, "request rejected: Host header does not name a loopback address", http.StatusForbidden)
				return
			}
			protected.ServeHTTP(w, r)
		})
	}, nil
}

func hasPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func arrivedOnLoopback(r *http.Request) bool {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return false
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
