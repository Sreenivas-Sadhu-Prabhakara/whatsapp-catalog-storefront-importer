package catalog

import (
	"strings"
	"testing"
)

func TestParseAmountGroupings(t *testing.T) {
	good := map[string]int64{
		"1250":        125000,
		"1250.5":      125050,
		"1250.05":     125005,
		"1,250.00":    125000,
		"1,25,000":    12500000, // Indian grouping
		"125,000":     12500000, // international grouping
		"12,34,567.8": 123456780,
		"1,234,567":   123456700,
		"0.50":        50,
		"85.50":       8550,
	}
	for in, want := range good {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	// trap 25: each of these was once read as a wrong but plausible price
	bad := []string{"1,5", "80,50", "1,00,00", "12,3456", ",500", "1.234", "1.2.3", "", "abc", "-5", "1 250", "9999999999999"}
	for _, in := range bad {
		if got, err := ParseAmount(in); err == nil {
			t.Errorf("ParseAmount(%q) = %d; want refusal", in, got)
		}
	}
	_, err := ParseAmount("80,50")
	if err == nil || !strings.Contains(err.Error(), `"80,50"`) {
		t.Errorf("refusal must quote what was typed, got %v", err)
	}
}

func TestParsePriceCurrencies(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		cur  Currency
	}{
		{"1250.00 INR", 125000, INR}, // Meta feed layout
		{"450.00 PHP", 45000, PHP},
		{"₹1,250", 125000, INR},
		{"Rs. 450", 45000, INR},
		{"Rs450", 45000, INR},
		{"₱1,000.50", 100050, PHP},
		{"PHP 99", 9900, PHP},
		{"P99", 9900, PHP},
		{"99", 9900, ""},
	}
	for _, c := range cases {
		got, cur, err := ParsePrice(c.in)
		if err != nil || got != c.want || cur != c.cur {
			t.Errorf("ParsePrice(%q) = %d %q %v; want %d %q", c.in, got, cur, err, c.want, c.cur)
		}
	}
	if _, _, err := ParsePrice("9.99 USD"); err == nil || !strings.Contains(err.Error(), "USD") {
		t.Errorf("a USD price must be refused naming USD, got %v", err)
	}
}

func TestFormat(t *testing.T) {
	cases := map[int64]string{0: "₹0.00", 5: "₹0.05", 125000: "₹1,250.00", 12500000: "₹1,25,000.00", 1234567800: "₹1,23,45,678.00", 99999: "₹999.99"}
	for in, want := range cases {
		if got := Format(in, INR); got != want {
			t.Errorf("Format(%d, INR) = %q; want %q", in, got, want)
		}
	}
	if got := Format(12500000, PHP); got != "₱125,000.00" {
		t.Errorf("Format PHP = %q", got)
	}
	if got := Format(123456789, PHP); got != "₱1,234,567.89" {
		t.Errorf("Format PHP = %q", got)
	}
	// round trip: every formatted amount parses back to itself
	for _, n := range []int64{1, 99, 100, 123456, 9999999, 12345678901} {
		for _, c := range []Currency{INR, PHP} {
			back, _, err := ParsePrice(Format(n, c))
			if err != nil || back != n {
				t.Errorf("round trip %d %s: %d %v", n, c, back, err)
			}
		}
	}
}
