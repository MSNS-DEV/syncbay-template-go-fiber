// Package config reads the service configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Config is the complete runtime configuration.
type Config struct {
	DatabaseURL        string
	Port               int
	BaseURL            string // normalised origin without trailing slash, or empty
	SeedDemoData       bool
	RateLimitPerMinute int
	ProxyHeader        string
	DBMaxConns         int32
	LogLevel           slog.Level
	BrandName          string
	BrandLogoURL       string
	BrandPrimary       string
}

var hexColour = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// Load reads the configuration from the given lookup function (os.LookupEnv in production).
// It returns every problem at once so a misconfigured deploy fails with one clear message.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, def string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}
	var problems []string
	cfg := Config{
		DatabaseURL:  get("DATABASE_URL", ""),
		ProxyHeader:  get("PROXY_HEADER", ""),
		BrandName:    get("BRAND_NAME", "Syncbay"),
		BrandLogoURL: get("BRAND_LOGO_URL", ""),
		BrandPrimary: get("BRAND_PRIMARY", "#06b6d4"),
	}
	if cfg.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL is required (e.g. postgres://user:pass@host:5432/db)")
	}

	intVar := func(key string, def, min, max int) int {
		raw := get(key, strconv.Itoa(def))
		n, err := strconv.Atoi(raw)
		if err != nil || n < min || n > max {
			problems = append(problems, fmt.Sprintf("%s must be an integer between %d and %d (got %q)", key, min, max, raw))
			return def
		}
		return n
	}
	cfg.Port = intVar("PORT", 8080, 1, 65535)
	cfg.RateLimitPerMinute = intVar("RATE_LIMIT_PER_MINUTE", 20, 1, 100000)
	cfg.DBMaxConns = int32(intVar("DB_MAX_CONNS", 5, 1, 100))

	switch strings.ToLower(get("SEED_DEMO_DATA", "false")) {
	case "1", "true", "yes", "on":
		cfg.SeedDemoData = true
	case "0", "false", "no", "off":
	default:
		problems = append(problems, "SEED_DEMO_DATA must be true or false")
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		problems = append(problems, "LOG_LEVEL must be debug, info, warn or error")
	}

	if raw := get("BASE_URL", ""); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			problems = append(problems, fmt.Sprintf("BASE_URL must be an http(s) origin such as https://sho.rt (got %q)", raw))
		} else {
			cfg.BaseURL = u.Scheme + "://" + strings.ToLower(u.Host)
		}
	}
	if !hexColour.MatchString(cfg.BrandPrimary) {
		problems = append(problems, fmt.Sprintf("BRAND_PRIMARY must be a hex colour like #06b6d4 (got %q)", cfg.BrandPrimary))
	}
	if cfg.BrandLogoURL != "" {
		u, err := url.Parse(cfg.BrandLogoURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			problems = append(problems, "BRAND_LOGO_URL must be an absolute http(s) URL")
		}
	}
	if len(cfg.BrandName) > 60 {
		problems = append(problems, "BRAND_NAME must be at most 60 characters")
	}
	if len(problems) > 0 {
		return cfg, errors.New("invalid configuration:\n  - " + strings.Join(problems, "\n  - "))
	}
	return cfg, nil
}

// FromEnv loads the configuration from the process environment.
func FromEnv() (Config, error) { return Load(os.LookupEnv) }
