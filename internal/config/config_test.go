package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 || cfg.RateLimitPerMinute != 20 || cfg.DBMaxConns != 5 || cfg.SeedDemoData {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.BrandName != "Syncbay" || cfg.BrandPrimary != "#06b6d4" || cfg.BaseURL != "" {
		t.Fatalf("unexpected brand defaults: %+v", cfg)
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("expected DATABASE_URL error, got %v", err)
	}
}

func TestLoadNormalisesBaseURL(t *testing.T) {
	cfg, err := Load(env(map[string]string{"DATABASE_URL": "x", "BASE_URL": "https://Sho.RT/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "https://sho.rt" {
		t.Fatalf("got %q", cfg.BaseURL)
	}
}

func TestLoadCollectsAllProblems(t *testing.T) {
	_, err := Load(env(map[string]string{
		"PORT": "abc", "BASE_URL": "ftp://x", "BRAND_PRIMARY": "red", "SEED_DEMO_DATA": "maybe", "LOG_LEVEL": "loud",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "PORT", "BASE_URL", "BRAND_PRIMARY", "SEED_DEMO_DATA", "LOG_LEVEL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}
