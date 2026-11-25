// Package shortener holds the pure business rules: URL and alias validation, code and token
// generation, click classification and stats aggregation.
package shortener

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// MaxURLLength is the longest target URL accepted.
const MaxURLLength = 2048

// ValidationError is a user-facing input error tied to a form field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

func invalid(field, msg string) *ValidationError { return &ValidationError{Field: field, Message: msg} }

// ValidateTargetURL checks a target URL and returns it normalised (trimmed, scheme and host
// lower-cased). blockedHosts are host names (without port) that must not be targeted, normally the
// shortener's own hosts, to prevent redirect loops.
func ValidateTargetURL(raw string, blockedHosts ...string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", invalid("url", "Enter a URL to shorten.")
	}
	if len(raw) > MaxURLLength {
		return "", invalid("url", "The URL is too long (maximum 2048 characters).")
	}
	if strings.ContainsAny(raw, " \t\r\n\x00") {
		return "", invalid("url", "The URL must not contain spaces or control characters.")
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() {
		return "", invalid("url", "Enter a full URL starting with http:// or https://.")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", invalid("url", "Only http:// and https:// URLs can be shortened.")
	}
	if u.Opaque != "" || u.Host == "" {
		return "", invalid("url", "The URL needs a host name, e.g. https://example.com/page.")
	}
	if u.User != nil {
		return "", invalid("url", "URLs with embedded credentials are not allowed.")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasPrefix(host, ".") || strings.HasSuffix(host, "..") {
		return "", invalid("url", "The URL has an invalid host name.")
	}
	if net.ParseIP(host) == nil && !strings.Contains(host, ".") && host != "localhost" {
		return "", invalid("url", "The host name must include a domain, e.g. example.com.")
	}
	for _, b := range blockedHosts {
		if b != "" && strings.TrimSuffix(host, ".") == strings.ToLower(StripPort(b)) {
			return "", invalid("url", "Links to this shortener itself are not allowed.")
		}
	}
	if port := u.Port(); port != "" {
		u.Host = host + ":" + port
		if strings.Contains(host, ":") {
			u.Host = "[" + host + "]:" + port
		}
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	return u.String(), nil
}

// StripPort removes a ":port" suffix (and IPv6 brackets) from a host.
func StripPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{2,31}$`)

// reserved lists aliases that collide with routes or would be confusing.
var reserved = map[string]bool{
	"api": true, "health": true, "healthz": true, "links": true, "link": true, "static": true,
	"assets": true, "admin": true, "login": true, "logout": true, "signup": true, "new": true,
	"stats": true, "qr": true, "about": true, "help": true, "docs": true, "metrics": true,
	"robots": true, "favicon": true, "www": true, "app": true,
}

// ValidateAlias checks a custom alias. An empty alias is valid and means "generate a code".
func ValidateAlias(alias string) (string, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return "", nil
	}
	if !aliasPattern.MatchString(alias) {
		return "", invalid("alias", "Use 3–32 letters, digits, '-' or '_', starting with a letter or digit.")
	}
	if reserved[strings.ToLower(alias)] {
		return "", invalid("alias", "This alias is reserved. Choose another one.")
	}
	return alias, nil
}

// IsValidCode reports whether s could be a stored code (generated or alias). Used to reject
// obviously invalid paths before touching the database.
func IsValidCode(s string) bool { return aliasPattern.MatchString(s) }
