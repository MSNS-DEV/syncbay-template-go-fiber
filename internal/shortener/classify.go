package shortener

import (
	"net/url"
	"strings"
)

// DirectReferrer is stored when a click has no (usable) Referer header.
const DirectReferrer = "direct"

// ReferrerHost extracts the lower-cased host of a Referer header value, without "www.".
func ReferrerHost(referer string) string {
	referer = strings.TrimSpace(referer)
	if referer == "" {
		return DirectReferrer
	}
	u, err := url.Parse(referer)
	if err != nil || u.Hostname() == "" {
		return DirectReferrer
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if len(h) > 253 {
		h = h[:253]
	}
	return h
}

// UAFamily classifies a User-Agent header into a coarse browser family. Order matters: Edge and
// Opera include "Chrome", Chrome includes "Safari".
func UAFamily(ua string) string {
	l := strings.ToLower(ua)
	switch {
	case l == "":
		return "Other"
	case strings.Contains(l, "bot") || strings.Contains(l, "crawl") || strings.Contains(l, "spider") ||
		strings.Contains(l, "slurp") || strings.HasPrefix(l, "curl/") || strings.HasPrefix(l, "wget/") ||
		strings.Contains(l, "python-requests") || strings.HasPrefix(l, "go-http-client") ||
		strings.Contains(l, "headlesschrome") || strings.Contains(l, "facebookexternalhit"):
		return "Bot"
	case strings.Contains(l, "edg/") || strings.Contains(l, "edga/") || strings.Contains(l, "edgios/"):
		return "Edge"
	case strings.Contains(l, "opr/") || strings.Contains(l, "opera"):
		return "Opera"
	case strings.Contains(l, "firefox/") || strings.Contains(l, "fxios/"):
		return "Firefox"
	case strings.Contains(l, "chrome/") || strings.Contains(l, "crios/") || strings.Contains(l, "chromium/"):
		return "Chrome"
	case strings.Contains(l, "safari/") && strings.Contains(l, "version/"):
		return "Safari"
	default:
		return "Other"
	}
}

// Country normalises a cf-ipcountry header value to an ISO 3166-1 alpha-2 code, or "" when it is
// absent or one of Cloudflare's special values (XX = unknown, T1 = Tor).
func Country(v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	if len(v) != 2 || v == "XX" || v == "T1" {
		return ""
	}
	for i := 0; i < 2; i++ {
		if v[i] < 'A' || v[i] > 'Z' {
			return ""
		}
	}
	return v
}
