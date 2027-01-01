// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package safehttp provides an HTTP client that is hardened against
// Server-Side Request Forgery (SSRF) for use when dialing user-controlled
// URLs — e.g. workflow lambda/processor endpoints.
//
// The client:
//   - Rejects any URL whose scheme is not http or https.
//   - Resolves the target host and refuses to dial if ANY resolved IP is
//     loopback, unspecified, private (RFC 1918), link-local (including the
//     cloud metadata endpoint 169.254.169.254), CGNAT, multicast, or
//     within a benchmarking/documentation range.
//   - Re-validates the target after every HTTP redirect so a Location
//     header cannot point the request at an internal host.
//
// DNS pinning: the dialer performs the lookup itself, validates every
// returned IP, and dials the specific validated IP rather than the
// hostname to rule out DNS-rebinding between check and dial.
package safehttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// allowLocalNetwork is a process-wide switch for single-user local runtimes.
var allowLocalNetwork atomic.Bool

// DemoHost is a reserved, non-resolving name for the demo's embedded processors.
const DemoHost = "triage.invalid"

var demoEnabled atomic.Bool

// EnableDemoHost allows saving URLs for the in-memory demo handler.
func EnableDemoHost() { demoEnabled.Store(true) }

// SetAllowLocalNetwork lets this process reach loopback, private (RFC 1918,
// unique-local IPv6) and CGNAT addresses, at save time and at dial time.
// Link-local addresses (including cloud metadata at 169.254.169.254),
// unspecified, multicast, benchmark and reserved ranges stay blocked.
//
// Only a developer-run local runtime should call this, and only on the
// developer's request: it lets workflows reach services on the developer's
// machine and network. Shared deployments must never enable it.
func SetAllowLocalNetwork(allow bool) {
	allowLocalNetwork.Store(allow)
}

// localNetworkAllowed reports whether ip is permitted by SetAllowLocalNetwork.
func localNetworkAllowed(ip net.IP) bool {
	return allowLocalNetwork.Load() && (ip.IsLoopback() || ip.IsPrivate() || isCGNAT(ip))
}

// EnvAllowHosts names the environment variable that lists hostnames
// allowed to bypass the private/CGNAT IP check. Comma-separated,
// case-insensitive, exact match on url.URL.Hostname(). Loopback,
// link-local (incl. metadata), multicast, unspecified, benchmark, and
// reserved ranges are still rejected even for allowlisted hosts.
const EnvAllowHosts = "SAFEHTTP_ALLOW_HOSTS"

// EnvDisableSaveCheck, when set to "1", disables CheckURL entirely.
// Intended ONLY for tests that exercise config-save paths with mock
// lambda URLs on loopback. Production pods never set this. Runtime
// dial-time protection is NOT affected by this flag — if a bad URL
// is somehow saved, it still can't be dialed.
const EnvDisableSaveCheck = "SAFEHTTP_DISABLE_SAVE_CHECK"

// isAllowedHost reports whether host (case-insensitive) is listed in
// SAFEHTTP_ALLOW_HOSTS. The env var is read on every call so tests can
// override it without process restart; production sets it once at pod
// startup so the cost is negligible.
func isAllowedHost(host string) bool {
	raw := os.Getenv(EnvAllowHosts)
	if raw == "" {
		return false
	}
	target := strings.ToLower(host)
	for _, h := range strings.Split(raw, ",") {
		if strings.ToLower(strings.TrimSpace(h)) == target {
			return true
		}
	}
	return false
}

// NewClient returns an *http.Client whose Transport refuses to reach
// internal / loopback / metadata addresses and whose redirect policy
// re-validates every URL in the redirect chain.
func NewClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport:     NewTransport(),
		Timeout:       timeout,
		CheckRedirect: checkRedirect,
	}
}

// NewTransport returns an *http.Transport that blocks SSRF-unsafe
// destinations at dial time. Safe for concurrent use.
func NewTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, fmt.Errorf("safehttp: network %q not allowed", network)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("safehttp: invalid address %q: %w", addr, err)
		}
		ips, err := resolveAndCheck(ctx, host)
		if err != nil {
			return nil, err
		}
		// Dial the first validated IP. All resolved IPs were checked, so
		// any of them is safe — we pick the first and include the original
		// address in error messages for clarity.
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
	return t
}

// resolveAndCheck returns the resolved IPs for host after verifying that
// every one of them is a permitted destination. If host is already an
// IP literal, only that IP is checked.
//
// Hosts named in SAFEHTTP_ALLOW_HOSTS bypass the per-IP check so a
// deployment can reach its own cluster-internal services (which live in
// RFC 1918 space) without disabling the guard wholesale. IP literals
// are always checked regardless of the allowlist — the list is for
// named hosts the operator trusts.
func resolveAndCheck(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if err := checkIP(ip); err != nil {
			return nil, err
		}
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("safehttp: resolve %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("safehttp: no IPs resolved for %q", host)
	}
	hostAllowed := isAllowedHost(host)
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if hostAllowed {
			// Even for allowlisted hosts we refuse loopback / unspecified /
			// link-local (metadata) / multicast / benchmark / reserved —
			// those are never a reasonable deployment target.
			if err := checkIPStrict(a.IP); err != nil {
				return nil, fmt.Errorf("safehttp: allowlisted host %q resolved to disallowed address %s: %w", host, a.IP, err)
			}
		} else if err := checkIP(a.IP); err != nil {
			return nil, fmt.Errorf("safehttp: host %q resolved to disallowed address %s: %w", host, a.IP, err)
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// checkIP returns an error if ip is on the full SSRF blocklist:
// unspecified, loopback, link-local (incl. 169.254.169.254), private
// (RFC 1918 + unique-local IPv6), CGNAT (100.64/10), multicast, or
// benchmark/reserved.
func checkIP(ip net.IP) error {
	if localNetworkAllowed(ip) {
		return nil
	}
	if err := checkIPStrict(ip); err != nil {
		return err
	}
	switch {
	case ip.IsPrivate():
		return fmt.Errorf("private address %s", ip)
	case isCGNAT(ip):
		return fmt.Errorf("CGNAT address %s", ip)
	}
	return nil
}

// checkIPStrict enforces the subset of rules that never make sense for
// a deployment target regardless of whether the hostname is allowlisted
// — loopback, unspecified, link-local (metadata), multicast, benchmark,
// reserved. Private + CGNAT are intentionally NOT in this set so
// allowlisted internal services (ClusterIP in RFC 1918) can be reached.
func checkIPStrict(ip net.IP) error {
	if localNetworkAllowed(ip) {
		return nil
	}
	switch {
	case ip.IsUnspecified():
		return fmt.Errorf("unspecified address %s", ip)
	case ip.IsLoopback():
		return fmt.Errorf("loopback address %s", ip)
	case ip.IsLinkLocalUnicast():
		return fmt.Errorf("link-local unicast %s", ip)
	case ip.IsLinkLocalMulticast():
		return fmt.Errorf("link-local multicast %s", ip)
	case ip.IsMulticast():
		return fmt.Errorf("multicast %s", ip)
	case isBenchmarkOrReserved(ip):
		return fmt.Errorf("benchmark/reserved address %s", ip)
	}
	return nil
}

// cgnatV4 is RFC 6598 shared address space, not covered by IsPrivate.
var cgnatV4 = net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func isCGNAT(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return cgnatV4.Contains(v4)
	}
	return false
}

// Benchmarking (RFC 2544) and IPv4 reserved ranges that shouldn't be
// reachable from user workflows.
var (
	benchmarkV4 = net.IPNet{IP: net.IPv4(198, 18, 0, 0), Mask: net.CIDRMask(15, 32)}
	reservedV4  = net.IPNet{IP: net.IPv4(240, 0, 0, 0), Mask: net.CIDRMask(4, 32)}
)

func isBenchmarkOrReserved(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return benchmarkV4.Contains(v4) || reservedV4.Contains(v4)
	}
	return false
}

// checkRedirect is installed as http.Client.CheckRedirect. It allows at
// most 10 hops and re-validates the scheme and host of every redirect
// target so a malicious server cannot bounce the request to an internal
// URL after the initial dial.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("safehttp: too many redirects")
	}
	return checkURL(req.URL)
}

// checkURL enforces scheme + host constraints at the URL level (the
// dialer already enforces IP constraints when a connection is opened).
func checkURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("safehttp: nil URL")
	}
	switch u.Scheme {
	case "http", "https":
	default:
		return fmt.Errorf("safehttp: scheme %q not allowed", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("safehttp: URL has no host")
	}
	return nil
}

// CheckURL parses rawURL and rejects it if it would be refused by the
// safehttp client at dial time. Intended for use at configuration-save
// time so users see immediate feedback when they submit a disallowed
// URL (e.g. http://169.254.169.254, http://localhost, an internal IP)
// rather than discovering the failure only at first workflow run.
//
// The check performs a DNS lookup with a 2-second timeout so save paths
// stay responsive; if the host does not resolve, the save is rejected
// — consistent with runtime behavior where that URL would never dial.
//
// Honors EnvDisableSaveCheck for test harnesses only.
func CheckURL(ctx context.Context, rawURL string) error {
	if os.Getenv(EnvDisableSaveCheck) == "1" {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("safehttp: invalid URL %q: %w", rawURL, err)
	}
	if err := checkURL(u); err != nil {
		return err
	}
	// This exact host is served by the demo's in-process transport.
	// No DNS lookup is needed. Dial-time checks remain unchanged.
	if demoEnabled.Load() && u.Scheme == "http" && u.Host == DemoHost && u.User == nil {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err = resolveAndCheck(lookupCtx, u.Hostname())
	return err
}
