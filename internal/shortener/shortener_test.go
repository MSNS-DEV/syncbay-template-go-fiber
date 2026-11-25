package shortener

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateTargetURL(t *testing.T) {
	ok := map[string]string{
		"https://example.com":                 "https://example.com",
		"  HTTPS://Example.COM/Path?q=1#frag": "https://example.com/Path?q=1#frag",
		"http://sub.example.co.uk:8080/x":     "http://sub.example.co.uk:8080/x",
		"http://127.0.0.1:3000/":              "http://127.0.0.1:3000/",
		"https://[::1]:8443/a":                "https://[::1]:8443/a",
	}
	for in, want := range ok {
		got, err := ValidateTargetURL(in, "sho.rt")
		if err != nil {
			t.Errorf("%q: unexpected error %v", in, err)
		} else if got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	bad := []string{
		"", "example.com", "ftp://example.com/file", "javascript:alert(1)", "mailto:a@b.c",
		"https://", "https://user:pw@example.com", "https://exa mple.com", "https://intranet/",
		"https://sho.rt/abc", "https://SHO.RT:443/", "https://localhost.:1/" + strings.Repeat("a", 2100),
		"data:text/html,hi", "//example.com/x",
	}
	for _, in := range bad {
		if _, err := ValidateTargetURL(in, "sho.rt:8080"); err == nil {
			t.Errorf("%q: expected validation error", in)
		} else {
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != "url" {
				t.Errorf("%q: expected url ValidationError, got %v", in, err)
			}
		}
	}
}

func TestValidateTargetURLBlocksOwnHost(t *testing.T) {
	if _, err := ValidateTargetURL("https://links.example.com/x", "", "links.example.com:15200"); err == nil {
		t.Fatal("expected own host to be blocked")
	}
	if _, err := ValidateTargetURL("https://other.example.com/x", "links.example.com"); err != nil {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestValidateAlias(t *testing.T) {
	for _, a := range []string{"", "abc", "Promo-2026", "a_b", "x1234567890123456789012345678901"} {
		if _, err := ValidateAlias(a); err != nil {
			t.Errorf("%q: unexpected %v", a, err)
		}
	}
	for _, a := range []string{"ab", "-abc", "_abc", "has space", "dot.dot", "ünï", "api", "API", "Health", "static",
		"x12345678901234567890123456789012", "a/b"} {
		if _, err := ValidateAlias(a); err == nil {
			t.Errorf("%q: expected error", a)
		}
	}
	if got, _ := ValidateAlias("  promo  "); got != "promo" {
		t.Errorf("alias not trimmed: %q", got)
	}
}

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	counts := map[rune]int{}
	for i := 0; i < 5000; i++ {
		c, err := NewCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != CodeLength || !IsValidCode(c) {
			t.Fatalf("bad code %q", c)
		}
		for _, r := range c {
			if !strings.ContainsRune(base62, r) {
				t.Fatalf("code %q has non-base62 rune", c)
			}
			counts[r]++
		}
		if seen[c] {
			t.Fatalf("duplicate code %q", c)
		}
		seen[c] = true
	}
	// 35000 characters over 62 symbols ≈ 564 each; every symbol must appear and none dominate.
	if len(counts) != 62 {
		t.Fatalf("expected all 62 symbols, saw %d", len(counts))
	}
	for r, n := range counts {
		if n < 350 || n > 800 {
			t.Errorf("symbol %q appeared %d times; distribution looks biased", r, n)
		}
	}
}

func TestEditToken(t *testing.T) {
	tok, hash, err := NewEditToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 64 || len(hash) != 32 {
		t.Fatalf("token %d chars, hash %d bytes", len(tok), len(hash))
	}
	if !TokenMatches(tok, hash) {
		t.Fatal("token should match its hash")
	}
	flipped := "0"
	if tok[63] == '0' {
		flipped = "1"
	}
	if TokenMatches(tok[:63]+flipped, hash) {
		t.Fatal("altered token must not match")
	}
	if TokenMatches("", hash) || TokenMatches(tok, nil) {
		t.Fatal("empty token or hash must not match")
	}
}

func TestReferrerHost(t *testing.T) {
	cases := map[string]string{
		"":                                   "direct",
		"not a url":                          "direct",
		"https://www.News.ycombinator.com/x": "news.ycombinator.com",
		"https://WWW.github.com/":            "github.com",
		"android-app://com.slack/":           "com.slack",
	}
	for in, want := range cases {
		if got := ReferrerHost(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestUAFamily(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                        "Chrome",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":          "Edge",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 OPR/106.0.0.0":                    "Opera",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                 "Firefox",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15":                     "Safari",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/120.0 Mobile/15E148 Safari/604.1": "Chrome",
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)":                                                               "Bot",
		"curl/8.5.0":        "Bot",
		"":                  "Other",
		"SomethingElse/1.0": "Other",
	}
	for in, want := range cases {
		if got := UAFamily(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCountry(t *testing.T) {
	cases := map[string]string{"de": "DE", " US ": "US", "XX": "", "T1": "", "": "", "USA": "", "1A": ""}
	for in, want := range cases {
		if got := Country(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestFillDays(t *testing.T) {
	now := time.Date(2026, 3, 14, 23, 59, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	series := FillDays(map[time.Time]int64{day(14): 3, day(1): 2, day(10): 5, day(20): 99, time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC): 7}, now, 14)
	if len(series) != 14 {
		t.Fatalf("len %d", len(series))
	}
	if !series[0].Day.Equal(day(1)) || !series[13].Day.Equal(day(14)) {
		t.Fatalf("window %v..%v", series[0].Day, series[13].Day)
	}
	var total int64
	for _, d := range series {
		total += d.Count
	}
	if total != 10 || series[0].Count != 2 || series[9].Count != 5 || series[13].Count != 3 || series[5].Count != 0 {
		t.Fatalf("unexpected series %+v", series)
	}
}

func TestFillDaysNonUTCNow(t *testing.T) {
	loc := time.FixedZone("UTC+10", 10*3600)
	now := time.Date(2026, 3, 15, 5, 0, 0, 0, loc) // = Mar 14 19:00 UTC
	s := FillDays(nil, now, 3)
	if s[2].Day.Day() != 14 {
		t.Fatalf("expected last day Mar 14 UTC, got %v", s[2].Day)
	}
}

func TestBuildChart(t *testing.T) {
	series := FillDays(map[time.Time]int64{
		time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC): 100,
		time.Date(2026, 3, 13, 0, 0, 0, 0, time.UTC): 1,
	}, time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC), 14)
	c := BuildChart(series, 560, 160)
	if len(c.Bars) != 14 || c.Max != 100 || c.Total != 101 {
		t.Fatalf("chart %+v", c)
	}
	last := c.Bars[13]
	if last.H != c.PlotHeight-4 || last.Y != 4 {
		t.Fatalf("tallest bar should fill the plot: %+v", last)
	}
	if c.Bars[12].H < 2 {
		t.Fatalf("a non-zero day must stay visible: %+v", c.Bars[12])
	}
	if c.Bars[0].H != 0 || c.Bars[12].Title != "Mar 13: 1 click" || last.Title != "Mar 14: 100 clicks" {
		t.Fatalf("bars %+v / %+v", c.Bars[0], c.Bars[12])
	}
	if !last.ShowLabel || c.Bars[12].ShowLabel || !c.Bars[11].ShowLabel {
		t.Fatal("labels should alternate and include the last day")
	}
	for i, b := range c.Bars {
		if b.X < 0 || b.X+b.W > c.Width+0.001 {
			t.Fatalf("bar %d outside chart: %+v", i, b)
		}
	}
	empty := BuildChart(FillDays(nil, time.Now(), 14), 560, 160)
	if empty.Max != 0 || empty.Bars[0].H != 0 {
		t.Fatalf("empty chart %+v", empty)
	}
}
