package catalog

import (
	"fmt"
	"strings"
)

// Country is where the shop sells, which fixes its currency and its phone prefix.
type Country string

const (
	India       Country = "IN"
	Philippines Country = "PH"
)

// Currency of the shop. Every product must be priced in it.
func (c Country) Currency() Currency {
	if c == Philippines {
		return PHP
	}
	return INR
}

func (c Country) callingCode() string {
	if c == Philippines {
		return "63"
	}
	return "91"
}

// Phone is a WhatsApp number in the form a wa.me link needs: country code and
// number, digits only, no plus, no trunk zero.
type Phone struct {
	Digits  string `json:"digits"`  // e.g. 919876543210
	Display string `json:"display"` // e.g. +91 98765 43210
	Warning string `json:"warning,omitempty"`
}

// NormalisePhone turns the number as a seller types it into wa.me digits.
// WhatsApp's own instructions: full international format, and "omit any
// zeroes, brackets, or dashes". A national number gets the shop's country code;
// a leading trunk 0 is dropped first. A wrong digit here sends every order to a
// stranger, so anything that does not have the right length is refused.
func NormalisePhone(raw string, country Country) (Phone, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Phone{}, fmt.Errorf("no WhatsApp number entered")
	}
	international := strings.HasPrefix(s, "+") || strings.HasPrefix(s, "00")
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '(', r == ')', r == '.':
		default:
			return Phone{}, fmt.Errorf("%q has a character a phone number cannot have: %q", raw, r)
		}
	}
	d := b.String()
	if international && strings.HasPrefix(s, "00") {
		d = d[2:]
	}
	cc := country.callingCode()
	if international && strings.HasPrefix(d, cc+"0") {
		d = cc + d[len(cc)+1:] // "+91 0…": the trunk zero WhatsApp says to omit
	}
	switch {
	case international:
	case len(d) == 12 && strings.HasPrefix(d, cc):
		// typed with the country code but without the plus
	case len(d) == 11 && d[0] == '0':
		d = cc + d[1:]
	case len(d) == 10:
		d = cc + d
	default:
		return Phone{}, fmt.Errorf("%q has %d digits; a mobile number in %s has 10 (or 11 starting with 0) — or type it with + and the country code", raw, len(d), countryName(country))
	}
	if len(d) < 8 || len(d) > 15 || d[0] == '0' {
		return Phone{}, fmt.Errorf("%q is not a full international number (8 to 15 digits, starting with the country code)", raw)
	}
	// No number in India or the Philippines starts with 0 after the country code, and every Indian one has 10 digits.
	if strings.HasPrefix(d, cc) && (d[len(cc)] == '0' || country == India && len(d) != 12) {
		rule := "after +63 a number never starts with 0"
		if country == India {
			rule = "after +91 an Indian number has 10 digits and never starts with 0"
		}
		return Phone{}, fmt.Errorf("%q would become +%s, which is not a number in %s: %s. Check for a missing or extra digit", raw, d, countryName(country), rule)
	}
	p := Phone{Digits: d}
	switch {
	case strings.HasPrefix(d, "91") && len(d) == 12:
		p.Display = "+91 " + d[2:7] + " " + d[7:]
		if d[2] < '6' {
			p.Warning = "this does not look like an Indian mobile number (they start with 6, 7, 8 or 9): check it is the number your WhatsApp Business account uses"
		}
	case strings.HasPrefix(d, "63") && len(d) == 12:
		p.Display = "+63 " + d[2:5] + " " + d[5:8] + " " + d[8:]
		if d[2] != '9' {
			p.Warning = "this does not look like a Philippine mobile number (they start with 9 after +63): check it is the number your WhatsApp Business account uses"
		}
	default:
		p.Display = "+" + d
		if !strings.HasPrefix(d, cc) {
			p.Warning = "this number is not in " + countryName(country) + ": check it is the number your WhatsApp Business account uses"
		} else {
			p.Warning = "this number has an unusual length for " + countryName(country) + ": check it"
		}
	}
	return p, nil
}

func countryName(c Country) string {
	if c == Philippines {
		return "the Philippines"
	}
	return "India"
}

// EncodeText percent-encodes text for a wa.me ?text= value: every byte outside
// RFC 3986's unreserved set (A-Z a-z 0-9 - _ . ~) becomes %XX. A space is %20,
// never "+", which a chat client would show as a plus sign; "&" and "#" cannot
// cut the message short.
func EncodeText(text string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// ChatLink is the click-to-chat link that opens the seller's chat with text in it.
// It sends nothing: the buyer reads it and presses send.
func ChatLink(p Phone, text string) string {
	return "https://wa.me/" + p.Digits + "?text=" + EncodeText(text)
}
