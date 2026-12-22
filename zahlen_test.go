package main

import "testing"

// Import und Oberfläche (parseNum in web/app.js) müssen Zahlen gleich lesen: »1.234« ist deutsch für 1234,
// »0.035« und »12.5« bleiben Kommazahlen. Excel-Rohwerte (raw) haben immer den Punkt als Komma.
func TestParseNumberTausenderpunkt(t *testing.T) {
	for _, f := range []struct {
		ein  string
		raw  bool
		soll float64
	}{
		{"1.234", false, 1234}, {"-1.234", false, -1234}, {"12.345.678", false, 12345678},
		{"1.234,56", false, 1234.56}, {"1234,5", false, 1234.5}, {"0.035", false, 0.035},
		{"12.5", false, 12.5}, {"191.53", false, 191.53}, {"1234.567", false, 1234.567},
		{"1.234", true, 1.234}, {"1,5", true, 1.5},
	} {
		if v, ok := parseNumber(f.ein, f.raw); !ok || v != f.soll {
			t.Errorf("parseNumber(%q, %v) = %v, %v – erwartet %v", f.ein, f.raw, v, ok, f.soll)
		}
	}
}
