package catalog

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Stock is a product's stock flag as the storefront shows it.
type Stock string

const (
	InStock    Stock = "in_stock"
	OutOfStock Stock = "out_of_stock"
	Preorder   Stock = "preorder" // made to order / preorder: orderable, seller confirms the date
	Unknown    Stock = "unknown"  // the file did not say: orderable as a request, seller confirms
)

// Valid reports whether s is one of the four flags.
func (s Stock) Valid() bool {
	return s == InStock || s == OutOfStock || s == Preorder || s == Unknown
}

// Orderable is false only for out of stock. Everything else can be asked for;
// the message says what still needs the seller's word.
func (s Stock) Orderable() bool { return s != OutOfStock }

// Label is what a buyer reads.
func (s Stock) Label() string {
	switch s {
	case InStock:
		return "In stock"
	case OutOfStock:
		return "Out of stock"
	case Preorder:
		return "Made to order"
	}
	return "Stock to be confirmed"
}

// availability maps Meta's feed values (in stock, out of stock, preorder, and the
// older available for order / discontinued) onto the four flags. Anything else is
// refused: guessing "yes" means in stock would be a reassuring guess.
func availability(raw string) (Stock, bool) {
	v := strings.ToLower(strings.Join(strings.FieldsFunc(raw, func(r rune) bool { return r == ' ' || r == '_' || r == '-' }), " "))
	switch v {
	case "":
		return Unknown, true
	case "in stock":
		return InStock, true
	case "out of stock", "discontinued":
		return OutOfStock, true
	case "preorder", "pre order", "available for order":
		return Preorder, true
	}
	return "", false
}

// Product is one catalogue item. ID is the seller's own content id from the file;
// Slug is derived from it and is the product's link for life.
type Product struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Brand       string `json:"brand,omitempty"`
	// Price and Sale are minor units of the shop currency. Sale is 0 when there is none.
	Price int64 `json:"price"`
	Sale  int64 `json:"sale,omitempty"`
	// FileStock is what the catalogue file said, after reconciling with the quantity.
	FileStock Stock  `json:"fileStock"`
	Quantity  *int   `json:"quantity,omitempty"`
	Image     string `json:"image,omitempty"`
	Line      int    `json:"line"`
	// Flag is the seller's own stock flag set in this tool, "" for none. A re-import clears it.
	Flag Stock `json:"flag,omitempty"`
}

// Stock is the flag the storefront shows: the seller's own if set, else the file's.
func (p Product) Stock() Stock {
	if p.Flag != "" {
		return p.Flag
	}
	return p.FileStock
}

// Unit is the price a buyer pays for one: the sale price when there is one.
func (p Product) Unit() int64 {
	if p.Sale > 0 {
		return p.Sale
	}
	return p.Price
}

// FewLeft is true when the file gave a quantity at or under the shop's threshold.
func (p Product) FewLeft(threshold int) bool {
	return p.Stock() == InStock && p.Quantity != nil && *p.Quantity > 0 && *p.Quantity <= threshold
}

// RowProblem is one reason a row (or the whole file) was refused.
type RowProblem struct {
	Line    int    `json:"line"` // 0 = the file as a whole
	ID      string `json:"id,omitempty"`
	Problem string `json:"problem"`
}

// ImportResult is everything an import found. When Problems is not empty the
// import is refused as a whole and Products must not be used: a shop that
// silently drops a row has a product missing that the seller thinks is listed.
type ImportResult struct {
	Rows     int          `json:"rows"`
	Products []Product    `json:"products"`
	Problems []RowProblem `json:"problems"`
	Warnings []RowProblem `json:"warnings"`
	Ignored  []string     `json:"ignoredColumns"`
}

// OK is true when the file can be imported.
func (r ImportResult) OK() bool { return len(r.Problems) == 0 && len(r.Products) > 0 }

var known = map[string]bool{
	"id": true, "title": true, "description": true, "availability": true, "condition": true,
	"price": true, "sale_price": true, "sale_price_effective_date": true, "link": true,
	"image_link": true, "brand": true, "inventory": true, "quantity_to_sell_on_facebook": true,
}

// Import reads a catalogue file in Meta's feed layout (CSV or TSV, header row
// first; required here: id, title, price). Prices must be in the shop's currency.
func Import(raw []byte, currency Currency) ImportResult {
	res := ImportResult{Products: []Product{}, Problems: []RowProblem{}, Warnings: []RowProblem{}, Ignored: []string{}}
	fail := func(line int, id, format string, a ...any) {
		res.Problems = append(res.Problems, RowProblem{line, id, fmt.Sprintf(format, a...)})
	}
	warn := func(line int, id, format string, a ...any) {
		res.Warnings = append(res.Warnings, RowProblem{line, id, fmt.Sprintf(format, a...)})
	}

	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(raw)) == 0 {
		fail(0, "", "the file is empty")
		return res
	}
	if !utf8.Valid(raw) {
		fail(0, "", "the file is not UTF-8 text: save it as CSV UTF-8 (in Excel: Save As → CSV UTF-8) and try again")
		return res
	}
	firstLine, _, _ := bytes.Cut(raw, []byte("\n"))
	reader := csv.NewReader(bytes.NewReader(raw))
	if bytes.Count(firstLine, []byte("\t")) > bytes.Count(firstLine, []byte(",")) {
		reader.Comma = '\t'
	}
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		fail(0, "", "could not read the header row: %v", err)
		return res
	}
	col := map[string]int{}
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(h))
		if name == "" {
			continue
		}
		if _, dup := col[name]; dup {
			fail(1, "", "the column %q appears twice in the header", name)
			continue
		}
		col[name] = i
		if !known[name] {
			res.Ignored = append(res.Ignored, h)
		}
	}
	for _, need := range []string{"id", "title", "price"} {
		if _, ok := col[need]; !ok {
			fail(1, "", "no %q column: the header row must name id, title and price (Meta's catalogue feed layout)", need)
		}
	}
	if len(res.Problems) > 0 {
		return res
	}
	_, hasInv := col["inventory"]
	_, hasQty := col["quantity_to_sell_on_facebook"]
	_, hasAvail := col["availability"]
	if !hasInv && !hasQty && !hasAvail {
		warn(0, "", "the file has no availability column: every product will show \"Stock to be confirmed\" until you set its flag")
	}

	slugOwner := map[string]Product{}
	titleOwner := map[string]Product{}
	bareCurrency, signedImages := 0, 0
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		var line int
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				line = pe.Line
			}
			fail(line, "", "the file cannot be read from here on: %v (often an unclosed quote mark)", err)
			break
		}
		line, _ = reader.FieldPos(0)
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		res.Rows++
		if len(rec) != len(header) {
			fail(line, get("id"), "has %d fields but the header has %d: a comma inside a value needs the value in double quotes", len(rec), len(header))
			continue
		}
		p := Product{ID: get("id"), Title: get("title"), Description: get("description"), Brand: get("brand"), Line: line}
		bad := len(res.Problems)
		if p.ID == "" {
			fail(line, "", "has no id")
		}
		if p.Title == "" {
			fail(line, p.ID, "has no title")
		}
		p.Slug = Slugify(p.ID)
		if p.ID != "" && p.Slug == "" {
			fail(line, p.ID, "the id %q has no Latin letters or digits (a-z, 0-9) to make a link from", p.ID)
		}

		price, cur, err := ParsePrice(get("price"))
		switch {
		case err != nil:
			fail(line, p.ID, "price: %v", err)
		case price == 0:
			fail(line, p.ID, "price is zero: a free item would be offered at ₹0/₱0 by mistake more often than on purpose")
		case cur != "" && cur != currency:
			fail(line, p.ID, "price %q is in %s but this shop sells in %s", get("price"), cur, currency)
		default:
			if cur == "" {
				bareCurrency++
			}
			p.Price = price
		}
		if s := get("sale_price"); s != "" && p.Price > 0 {
			sale, sc, err := ParsePrice(s)
			switch {
			case err != nil:
				fail(line, p.ID, "sale_price: %v", err)
			case sc != "" && sc != currency:
				fail(line, p.ID, "sale_price %q is in %s but this shop sells in %s", s, sc, currency)
			case get("sale_price_effective_date") != "":
				warn(line, p.ID, "sale_price %s has an end date (sale_price_effective_date); a static page cannot end a sale on time, so the full price %s is shown — lower the price yourself if the sale is on", Format(sale, currency), Format(p.Price, currency))
			case sale == 0 || sale >= p.Price:
				warn(line, p.ID, "sale_price %s is not below the price %s, so it is not used", Format(sale, currency), Format(p.Price, currency))
			default:
				p.Sale = sale
			}
		}

		st, ok := availability(get("availability"))
		if !ok {
			fail(line, p.ID, "availability %q is not one of: in stock, out of stock, preorder, available for order, discontinued", get("availability"))
		}
		qty, qerr := quantity(get("inventory"), get("quantity_to_sell_on_facebook"))
		if qerr != nil {
			fail(line, p.ID, "%v", qerr)
		}
		p.Quantity = qty
		switch {
		case !ok || qerr != nil:
		case st == Unknown && qty != nil && *qty > 0:
			st = InStock
		case qty != nil && *qty == 0 && st != OutOfStock:
			if st != Unknown {
				warn(line, p.ID, "availability says %q but the quantity is 0: shown as out of stock", get("availability"))
			}
			st = OutOfStock
		case st == Unknown && hasAvail:
			warn(line, p.ID, "no availability given: shown as \"Stock to be confirmed\"")
		}
		p.FileStock = st

		img := get("image_link")
		if img != "" {
			if why := badImage(img); why != "" {
				fail(line, p.ID, "image_link %q: %s", img, why)
			} else {
				p.Image = img
				if strings.HasPrefix(strings.ToLower(img), "http:") {
					warn(line, p.ID, "image_link starts with http:, which browsers block on an https store: use the https:// address of the photo")
				}
				if signedHost(img) {
					signedImages++
				}
			}
		}

		if len(res.Problems) > bad {
			continue
		}
		if first, dup := slugOwner[p.Slug]; dup {
			if first.ID == p.ID {
				fail(line, p.ID, "the id %q is used again (first on line %d): every product needs its own id", p.ID, first.Line)
			} else {
				fail(line, p.ID, "the id %q makes the same link as %q on line %d (case, spaces and punctuation are ignored in links): rename one", p.ID, first.ID, first.Line)
			}
			continue
		}
		slugOwner[p.Slug] = p
		key := Fold(p.Title)
		if first, dup := titleOwner[key]; dup && key != "" {
			warn(line, p.ID, "the title %q matches %q (id %s, line %d) apart from case, spaces or punctuation: is it listed twice?", p.Title, first.Title, first.ID, first.Line)
		} else {
			titleOwner[key] = p
		}
		res.Products = append(res.Products, p)
	}
	if bareCurrency > 0 {
		warn(0, "", "%d price(s) name no currency and were read as %s", bareCurrency, currency)
	}
	if signedImages > 0 {
		warn(0, "", "%d image link(s) point at Facebook/WhatsApp servers (fbcdn.net, whatsapp.net). Links copied from there are often signed and time-limited, and the photos can stop showing on your store: put your own photos in the store's images/ folder and use image_link images/<file>", signedImages)
	}
	if res.Rows == 0 && len(res.Problems) == 0 {
		fail(0, "", "the file has a header row but no products")
	}
	if len(res.Problems) > 0 {
		res.Products = []Product{}
	}
	sort.SliceStable(res.Problems, func(i, j int) bool { return res.Problems[i].Line < res.Problems[j].Line })
	return res
}

func quantity(inv, qfb string) (*int, error) {
	read := func(name, s string) (*int, error) {
		if s == "" {
			return nil, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s %q is not a whole number of items", name, s)
		}
		return &n, nil
	}
	a, err := read("inventory", inv)
	if err != nil {
		return nil, err
	}
	b, err := read("quantity_to_sell_on_facebook", qfb)
	if err != nil {
		return nil, err
	}
	if a != nil && b != nil && *a != *b {
		return nil, fmt.Errorf("inventory %d and quantity_to_sell_on_facebook %d disagree (they are the same field in Meta's layout)", *a, *b)
	}
	if a != nil {
		return a, nil
	}
	return b, nil
}

// badImage allows an http(s) URL or a relative path inside the store folder
// (images/tote.jpg). Anything else — javascript:, data:, ../ — is refused.
func badImage(s string) string {
	if strings.ContainsAny(s, "\"'<> \\") {
		return "has a space, quote or bracket in it"
	}
	if u, err := url.Parse(s); err == nil && u.Scheme != "" {
		if (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return ""
		}
		return "only http(s) links or a path inside the store folder (images/name.jpg) are allowed"
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, "..") || strings.HasPrefix(s, "//") {
		return "a local photo must be a path inside the store folder, such as images/name.jpg"
	}
	return ""
}

func signedHost(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, "fbcdn.net") || strings.HasSuffix(h, "whatsapp.net")
}

// Slugify makes a product's link name from its id: lower case, letters and
// digits kept, every run of anything else one hyphen. "TOTE-Blue/01" → "tote-blue-01".
func Slugify(id string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(id) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
		if b.Len() >= 80 {
			break
		}
	}
	return b.String()
}

// Fold compares names typed two ways: case, spaces and punctuation removed.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
