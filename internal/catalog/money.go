// Package catalog turns a WhatsApp Business / Meta catalogue file into a
// checked product list, and holds the rules every storefront page is built from.
//
// Money is always an int64 count of minor units (paise for INR, centavos for
// PHP). No float ever touches a price.
package catalog

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Currency is an ISO 4217 code. Only the two this tool serves are accepted.
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// Symbol is what the storefront prints in front of an amount.
func (c Currency) Symbol() string {
	switch c {
	case INR:
		return "₹"
	case PHP:
		return "₱"
	}
	return string(c) + " "
}

var (
	plainDigits   = regexp.MustCompile(`^[0-9]+$`)
	intlGrouping  = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)
	indiaGrouping = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`)
	// currency markers a seller types around a number, longest first so "Rs." wins over "Rs"
	markers = []struct {
		text string
		cur  Currency
	}{
		{"INR", INR}, {"PHP", PHP}, {"Rs.", INR}, {"Rs", INR}, {"₹", INR}, {"₱", PHP}, {"Php", PHP}, {"P", PHP},
	}
)

// ParseAmount reads a price as a seller types it: "1250", "1250.5", "1,250.00",
// "1,25,000". A comma is accepted only as a well-formed thousands separator, in
// Indian (1,00,000) or international (100,000) grouping; anything else — a
// decimal comma, a misplaced group — is refused rather than guessed at, because
// "80,50" read as 8,050 is a wrong price on a live shop.
func ParseAmount(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("no amount")
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q has more than one decimal point", raw)
	}
	if strings.Contains(whole, ",") {
		if !intlGrouping.MatchString(whole) && !indiaGrouping.MatchString(whole) {
			return 0, fmt.Errorf("%q: a comma is accepted only as a thousands separator (1,250 or 1,25,000); write a decimal with a point, e.g. 80.50", raw)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if hasPoint {
		if !plainDigits.MatchString(frac) {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		if len(frac) > 2 {
			return 0, fmt.Errorf("%q has %d digits after the point; prices have at most 2 (if the point is a thousands separator, leave it out)", raw, len(frac))
		}
	}
	if len(strings.TrimLeft(whole, "0")) > 12 {
		return 0, fmt.Errorf("%q is too large to be a price", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, nil
}

// ParsePrice reads a catalogue price field. Meta's feed format is "1250.00 INR"
// (number, space, ISO code); hand-made files also write "₹1,250", "Rs. 450" or
// "PHP 450". The currency is "" when the field names none.
func ParsePrice(raw string) (int64, Currency, error) {
	s := strings.TrimSpace(raw)
	var cur Currency
	for _, m := range markers {
		if strings.HasPrefix(s, m.text) {
			rest := strings.TrimSpace(s[len(m.text):])
			if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
				cur, s = m.cur, rest
				break
			}
		}
		if strings.HasSuffix(s, m.text) && len(m.text) == 3 {
			rest := strings.TrimSpace(s[:len(s)-len(m.text)])
			if rest != "" {
				cur, s = m.cur, rest
				break
			}
		}
	}
	if cur == "" {
		// a three-letter code we do not serve ("9.99 USD") is a different currency, not a typo
		if f := strings.Fields(s); len(f) == 2 && len(f[1]) == 3 && strings.ToUpper(f[1]) == f[1] {
			return 0, "", fmt.Errorf("%q is priced in %s; this tool builds INR or PHP shops only", raw, f[1])
		}
	}
	amount, err := ParseAmount(s)
	if err != nil {
		return 0, "", err
	}
	return amount, cur, nil
}

// Format prints minor units with the currency symbol and two decimals:
// ₹1,25,000.00 (Indian grouping) or ₱125,000.00 (international grouping).
func Format(minor int64, c Currency) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), group(whole, c == INR), minor%100)
}

func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	step := 3
	if indian {
		step = 2
	}
	var parts []string
	for len(head) > step {
		parts = append([]string{head[len(head)-step:]}, parts...)
		head = head[:len(head)-step]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}
