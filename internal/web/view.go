package web

import (
	"errors"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"
)

var templateFuncs = template.FuncMap{
	"num": formatInt,
	"date": func(t time.Time) string {
		return t.UTC().Format("2 Jan 2006")
	},
	"isoDate": func(t time.Time) string { return t.UTC().Format("2006-01-02") },
	"pct": func(n, max int64) string {
		if max <= 0 {
			return "0"
		}
		return strconv.FormatFloat(math.Round(float64(n)/float64(max)*1000)/10, 'f', -1, 64)
	},
	"f1":   func(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) },
	"mid":  func(x, w float64) string { return strconv.FormatFloat(math.Round((x+w/2)*10)/10, 'f', -1, 64) },
	"flag": countryName,
	"dict": func(kv ...any) (map[string]any, error) {
		if len(kv)%2 != 0 {
			return nil, errors.New("dict needs key/value pairs")
		}
		m := make(map[string]any, len(kv)/2)
		for i := 0; i < len(kv); i += 2 {
			k, ok := kv[i].(string)
			if !ok {
				return nil, errors.New("dict keys must be strings")
			}
			m[k] = kv[i+1]
		}
		return m, nil
	},
}

// formatInt renders 12345 as "12,345".
func formatInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

var countries = map[string]string{
	"US": "United States", "DE": "Germany", "GB": "United Kingdom", "IN": "India", "BR": "Brazil",
	"JP": "Japan", "FR": "France", "CA": "Canada", "AU": "Australia", "NL": "Netherlands", "ES": "Spain",
	"IT": "Italy", "SE": "Sweden", "PL": "Poland", "CN": "China", "SG": "Singapore", "PK": "Pakistan",
	"MX": "Mexico", "KR": "South Korea", "ZA": "South Africa", "NG": "Nigeria", "ID": "Indonesia",
}

func countryName(code string) string {
	if n, ok := countries[code]; ok {
		return n + " (" + code + ")"
	}
	return code
}

// readableOn picks near-black or white text for a hex background, whichever has more contrast
// (WCAG relative luminance).
func readableOn(hex string) string {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return "#0b1220"
	}
	ch := func(shift uint) float64 {
		c := float64((v>>shift)&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	l := 0.2126*ch(16) + 0.7152*ch(8) + 0.0722*ch(0)
	const darkL = 0.0069 // luminance of #0b1220
	if (l+0.05)/(darkL+0.05) >= 1.05/(l+0.05) {
		return "#0b1220"
	}
	return "#ffffff"
}
