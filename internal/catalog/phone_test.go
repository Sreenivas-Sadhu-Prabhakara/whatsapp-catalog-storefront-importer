package catalog

import (
	"net/url"
	"strings"
	"testing"
)

func TestNormalisePhone(t *testing.T) {
	cases := []struct {
		raw     string
		c       Country
		digits  string
		display string
	}{
		{"98765 43210", India, "919876543210", "+91 98765 43210"},
		{"098765-43210", India, "919876543210", "+91 98765 43210"},
		{"+91 98765 43210", India, "919876543210", "+91 98765 43210"},
		{"919876543210", India, "919876543210", "+91 98765 43210"},
		{"0091 98765 43210", India, "919876543210", "+91 98765 43210"},
		{"0917 123 4567", Philippines, "639171234567", "+63 917 123 4567"},
		{"(0917) 123-4567", Philippines, "639171234567", "+63 917 123 4567"},
		{"+63 917 123 4567", Philippines, "639171234567", "+63 917 123 4567"},
		{"9171234567", Philippines, "639171234567", "+63 917 123 4567"},
	}
	for _, c := range cases {
		p, err := NormalisePhone(c.raw, c.c)
		if err != nil || p.Digits != c.digits || p.Display != c.display || p.Warning != "" {
			t.Errorf("NormalisePhone(%q, %s) = %+v, %v; want %s %s", c.raw, c.c, p, err, c.digits, c.display)
		}
	}
	// a number short or long by one digit would send orders to a stranger: refuse
	for _, raw := range []string{"98765 4321", "98765 432100", "", "98765x43210", "+0123", "12345"} {
		if p, err := NormalisePhone(raw, India); err == nil {
			t.Errorf("NormalisePhone(%q) = %+v; want refusal", raw, p)
		}
	}
	// a valid shape that is not a mobile, or another country's number, is accepted with a warning
	if p, err := NormalisePhone("022 2345 6789", India); err != nil || p.Warning == "" {
		t.Errorf("landline: %+v %v; want accepted with a warning", p, err)
	}
	if p, err := NormalisePhone("+44 7700 900123", Philippines); err != nil || p.Warning == "" || p.Digits != "447700900123" {
		t.Errorf("foreign number: %+v %v; want accepted with a warning", p, err)
	}
}

func TestChatLinkSurvivesHostileText(t *testing.T) {
	text := "Order #14 — 2 × Mango & Lime + 20% off\nTotal: ₹2,756.50 😊 पाव ஆர்டர் salamat?"
	p := Phone{Digits: "919876543210"}
	link := ChatLink(p, text)
	if strings.ContainsAny(strings.TrimPrefix(link, "https://wa.me/919876543210?text="), " +&#\n?") {
		t.Fatalf("unescaped character in %s", link)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	// plain percent-decoding (what a chat client does) must give the text back exactly
	raw := strings.TrimPrefix(u.RawQuery, "text=")
	back, err := url.PathUnescape(raw)
	if err != nil || back != text {
		t.Fatalf("PathUnescape = %q, %v", back, err)
	}
	// and the form reading must agree, which it does only if no "+" is left in the query
	if got := u.Query().Get("text"); got != text {
		t.Fatalf("Query().Get = %q", got)
	}
}
