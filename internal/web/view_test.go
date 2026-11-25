package web

import "testing"

func TestReadableOn(t *testing.T) {
	cases := map[string]string{"#06b6d4": "#0b1220", "#ffffff": "#0b1220", "#000000": "#ffffff", "#1e3a8a": "#ffffff", "#fde047": "#0b1220", "#fff": "#0b1220", "#00f": "#ffffff"}
	for in, want := range cases {
		if got := readableOn(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}

func TestFormatInt(t *testing.T) {
	cases := map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -4200: "-4,200"}
	for in, want := range cases {
		if got := formatInt(in); got != want {
			t.Errorf("%d: got %s want %s", in, got, want)
		}
	}
}

func TestTemplatesParse(t *testing.T) {
	if _, err := New(Deps{}); err != nil {
		t.Fatal(err)
	}
}
