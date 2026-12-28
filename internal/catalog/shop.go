package catalog

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Settings are the seller's own details. Nothing here is checked against any
// outside service.
type Settings struct {
	StoreName     string  `json:"storeName"`
	Country       Country `json:"country"`
	WhatsApp      string  `json:"whatsapp"` // as typed; normalised on use
	BaseURL       string  `json:"baseURL"`  // where the storefront folder will be hosted
	About         string  `json:"about"`
	InvoiceFields bool    `json:"invoiceFields"` // show optional GST / BIR invoice fields at checkout
	LowStockAt    int     `json:"lowStockAt"`    // "few left" at or under this quantity; 0 = never
}

// Retired is a product link that was published once. Its page stays, saying the
// product is no longer listed, so a link already shared does not die or, worse,
// open some other product.
type Retired struct {
	Slug      string `json:"slug"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	RetiredAt string `json:"retiredAt"`
}

// ImportRecord says where the products came from.
type ImportRecord struct {
	File     string       `json:"file"`
	At       string       `json:"at"`
	Rows     int          `json:"rows"`
	Warnings []RowProblem `json:"warnings"`
}

// Shop is everything in the data file.
type Shop struct {
	Settings Settings     `json:"settings"`
	Products []Product    `json:"products"`
	Retired  []Retired    `json:"retired"`
	Import   ImportRecord `json:"import"`
	// StockAsOf is when any stock flag last changed (an import or a flag set here).
	// The storefront prints it, because a static page cannot know today's stock.
	StockAsOf string `json:"stockAsOf"`
}

// New is an empty shop. India is only the starting choice of the country selector.
func New() *Shop {
	return &Shop{Settings: Settings{Country: India, LowStockAt: 3}, Products: []Product{}, Retired: []Retired{}}
}

// Normalise fills nil slices after loading so the JSON API never sends null.
func (s *Shop) Normalise() {
	if s.Products == nil {
		s.Products = []Product{}
	}
	if s.Retired == nil {
		s.Retired = []Retired{}
	}
	if s.Import.Warnings == nil {
		s.Import.Warnings = []RowProblem{}
	}
	if s.Settings.Country != Philippines {
		s.Settings.Country = India
	}
}

// Currency of the shop.
func (s *Shop) Currency() Currency { return s.Settings.Country.Currency() }

// PutSettings validates and stores new settings. The country (and so the
// currency) cannot change while products are priced in the old one.
func (s *Shop) PutSettings(n Settings) error {
	if n.Country != India && n.Country != Philippines {
		return fmt.Errorf("country must be IN or PH")
	}
	if n.Country != s.Settings.Country && len(s.Products) > 0 {
		return fmt.Errorf("the products are priced in %s: clear the catalogue before changing the country", s.Currency())
	}
	if n.LowStockAt < 0 || n.LowStockAt > 1000 {
		return fmt.Errorf("\"few left\" threshold must be between 0 and 1000")
	}
	n.StoreName = strings.TrimSpace(n.StoreName)
	n.WhatsApp = strings.TrimSpace(n.WhatsApp)
	n.About = strings.TrimSpace(n.About)
	n.BaseURL = strings.TrimSpace(n.BaseURL)
	if len(n.StoreName) > 120 || len(n.About) > 2000 {
		return fmt.Errorf("store name (120) or about text (2000 characters) is too long")
	}
	if n.BaseURL != "" {
		b, err := NormaliseBaseURL(n.BaseURL)
		if err != nil {
			return err
		}
		n.BaseURL = b
	}
	if n.WhatsApp != "" {
		if _, err := NormalisePhone(n.WhatsApp, n.Country); err != nil {
			return err
		}
	}
	s.Settings = n
	return nil
}

// NormaliseBaseURL accepts https://name.example/ or https://user.github.io/shop/
// and returns it ending in "/".
func NormaliseBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("%q is not a web address like https://yourshop.example/ (no ? or # parts)", raw)
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String(), nil
}

// Phone is the shop's WhatsApp number, normalised, or an error saying why not.
func (s *Shop) Phone() (Phone, error) { return NormalisePhone(s.Settings.WhatsApp, s.Settings.Country) }

// Check is one readiness check. ZipOnly checks are not needed for the preview.
type Check struct {
	OK      bool   `json:"ok"`
	Text    string `json:"text"`
	ZipOnly bool   `json:"zipOnly,omitempty"`
}

// Readiness lists what must hold before a storefront is built. Every failing
// check blocks: a store with no number takes orders nowhere.
func (s *Shop) Readiness() []Check {
	var out []Check
	add := func(ok bool, zipOnly bool, yes, no string) {
		if ok {
			out = append(out, Check{true, yes, zipOnly})
		} else {
			out = append(out, Check{false, no, zipOnly})
		}
	}
	add(s.Settings.StoreName != "", false, "Store name is set", "Set a store name (Store settings)")
	p, err := s.Phone()
	if err != nil {
		add(false, false, "", "WhatsApp number: "+err.Error())
	} else {
		add(true, false, "Orders go to "+p.Display+" — tap the test link in Store settings to make sure it opens your own chat", "")
	}
	add(len(s.Products) > 0, false, fmt.Sprintf("%d products imported", len(s.Products)), "Import your catalogue file (Import)")
	orderable := 0
	for _, pr := range s.Products {
		if pr.Stock().Orderable() {
			orderable++
		}
	}
	if len(s.Products) > 0 {
		add(orderable > 0, false, fmt.Sprintf("%d of them can be ordered", orderable), "Every product is out of stock: buyers could not order anything")
	}
	add(s.Settings.BaseURL != "", true, "Store address "+s.Settings.BaseURL+" (product links, sharing previews and the sitemap use it)",
		"Set the web address you will host the store at (Store settings): shared product links and search engines need the full address")
	return out
}

// Ready reports whether the checks needed for a preview (zip=false) or a
// download (zip=true) all pass, with the failing ones.
func (s *Shop) Ready(zip bool) (bool, []string) {
	var why []string
	for _, c := range s.Readiness() {
		if !c.OK && (zip || !c.ZipOnly) {
			why = append(why, c.Text)
		}
	}
	return len(why) == 0, why
}

// ApplyResult tells the seller what a re-import changed besides the products.
type ApplyResult struct {
	Retired      []Retired `json:"retired"`      // links that now open a "no longer listed" page
	Restored     []string  `json:"restored"`     // retired links that are live again
	FlagsDropped []string  `json:"flagsDropped"` // seller-set stock flags the new file replaced
}

// ApplyImport replaces the products with a checked import. Products that have
// gone keep their link as retired; a seller's own stock flags are dropped,
// because the new file is the newer word on stock, and each one dropped is named.
func (s *Shop) ApplyImport(res ImportResult, file string, now time.Time) (ApplyResult, error) {
	out := ApplyResult{Retired: []Retired{}, Restored: []string{}, FlagsDropped: []string{}}
	if !res.OK() {
		return out, fmt.Errorf("the file has problems; nothing was imported")
	}
	incoming := map[string]Product{}
	for _, p := range res.Products {
		incoming[p.Slug] = p
	}
	// A retired link can come back only for the same product id, never for another.
	keep := s.Retired[:0:0]
	for _, r := range s.Retired {
		if p, ok := incoming[r.Slug]; ok {
			if p.ID != r.ID {
				return out, fmt.Errorf("line %d: the id %q would reuse the link p/%s.html, which was shared for %q (id %s); give it another id", p.Line, p.ID, r.Slug, r.Title, r.ID)
			}
			out.Restored = append(out.Restored, r.Title)
			continue
		}
		keep = append(keep, r)
	}
	stamp := now.Format(time.RFC3339)
	for _, old := range s.Products {
		np, still := incoming[old.Slug]
		if !still {
			r := Retired{Slug: old.Slug, ID: old.ID, Title: old.Title, RetiredAt: stamp}
			keep = append(keep, r)
			out.Retired = append(out.Retired, r)
			continue
		}
		if old.Flag != "" && old.Flag != np.FileStock {
			out.FlagsDropped = append(out.FlagsDropped, fmt.Sprintf("%s: your flag %q is replaced by the file's %q", old.Title, old.Flag.Label(), np.FileStock.Label()))
		}
	}
	s.Products = append([]Product{}, res.Products...)
	s.Retired = keep
	s.Import = ImportRecord{File: file, At: stamp, Rows: res.Rows, Warnings: append([]RowProblem{}, res.Warnings...)}
	s.StockAsOf = stamp
	return out, nil
}

// SetFlag sets (or with "" clears) the seller's own stock flag on one product.
func (s *Shop) SetFlag(id string, flag Stock, now time.Time) error {
	if flag != "" && !flag.Valid() {
		return fmt.Errorf("unknown stock flag %q", flag)
	}
	for i := range s.Products {
		if s.Products[i].ID == id {
			s.Products[i].Flag = flag
			s.StockAsOf = now.Format(time.RFC3339)
			return nil
		}
	}
	return fmt.Errorf("no product with id %q", id)
}

// Clear removes every product, keeping their links as retired.
func (s *Shop) Clear(now time.Time) {
	stamp := now.Format(time.RFC3339)
	for _, p := range s.Products {
		s.Retired = append(s.Retired, Retired{Slug: p.Slug, ID: p.ID, Title: p.Title, RetiredAt: stamp})
	}
	s.Products = []Product{}
	s.StockAsOf = stamp
}
