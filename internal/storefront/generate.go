// Package storefront builds the seller's static storefront: one page per
// product with its own shareable link, a catalogue page, an order page that
// prepares a WhatsApp message, a sitemap, and the files to upload to any static
// host. It builds files; it hosts nothing and sends nothing.
package storefront

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/whatsapp-catalog-storefront-importer/internal/catalog"
)

//go:embed static/shop.js static/shop.css
var static embed.FS

//go:embed templates.html
var templateText string

var pages = template.Must(template.New("pages").Parse(templateText))

// Options for one build. Preview builds are served inside the tool: they load
// no remote photo (the tool makes no outbound connection) and need no web address.
type Options struct {
	Preview bool
	Now     time.Time
}

// Site is the storefront: path inside the folder → file contents.
type Site map[string][]byte

type image struct {
	Show bool
	Src  string
	Note string
}

type card struct {
	P          catalog.Product
	Href       string
	Img        image
	Now, Was   string
	Stock      catalog.Stock
	StockLabel string
	Few        bool
	Orderable  bool
	Ask        template.URL
	Share      string
}

type pageData struct {
	Title, Desc, Canonical, OGImage string
	NoIndex, Preview                bool
	Root, Store, About, AsOf        string
	Cards                           []card
	C                               card
	Gone                            catalog.Retired
	InvoiceFields                   bool
	InvoiceRule                     catalog.Rule
	PH                              bool
}

// Generate builds every file of the storefront. It refuses when the shop is
// not ready: a store whose orders go nowhere must not be produced at all.
func Generate(s *catalog.Shop, o Options) (Site, error) {
	if ok, why := s.Ready(!o.Preview); !ok {
		return nil, fmt.Errorf("the storefront cannot be built yet: %s", strings.Join(why, "; "))
	}
	phone, _ := s.Phone()
	cur := s.Currency()
	asOf := displayDate(s.StockAsOf)
	base := s.Settings.BaseURL
	site := Site{}

	baseData := func(root string) pageData {
		return pageData{Root: root, Store: s.Settings.StoreName, About: s.Settings.About, AsOf: asOf, Preview: o.Preview,
			InvoiceFields: s.Settings.InvoiceFields, InvoiceRule: catalog.InvoiceRule(s.Settings.Country), PH: s.Settings.Country == catalog.Philippines}
	}

	var cards []card
	type jsProduct struct {
		Title string        `json:"title"`
		Unit  int64         `json:"unit"`
		Stock catalog.Stock `json:"stock"`
	}
	js := map[string]jsProduct{}
	for _, p := range s.Products {
		c := card{P: p, Href: "p/" + p.Slug + ".html", Stock: p.Stock(), StockLabel: p.Stock().Label(),
			Few: p.FewLeft(s.Settings.LowStockAt), Orderable: p.Stock().Orderable(), Now: catalog.Format(p.Unit(), cur)}
		if p.Sale > 0 {
			c.Was = catalog.Format(p.Price, cur)
		}
		if base != "" {
			c.Share = base + c.Href
		}
		c.Ask = template.URL(catalog.ChatLink(phone, askText(s, p, c, asOf)))
		cards = append(cards, c)
		js[p.ID] = jsProduct{p.Title, p.Unit(), p.Stock()}
	}

	// catalogue page
	d := baseData("")
	d.Title = s.Settings.StoreName
	d.Desc = summary(s)
	if base != "" {
		d.Canonical = base
	}
	for _, c := range cards {
		c.Img = photo(c.P, "", o.Preview)
		d.Cards = append(d.Cards, c)
	}
	if err := render(site, "index.html", "index", d); err != nil {
		return nil, err
	}

	// one page per product
	for _, c := range cards {
		d := baseData("../")
		c.Img = photo(c.P, "../", o.Preview)
		d.C = c
		d.Title = c.P.Title + " · " + s.Settings.StoreName
		d.Desc = clip(firstNonEmpty(c.P.Description, c.P.Title), 160)
		d.Canonical = c.Share
		if base != "" && c.P.Image != "" {
			d.OGImage = absolute(base, c.P.Image)
		}
		if err := render(site, c.Href, "product", d); err != nil {
			return nil, err
		}
	}

	// links shared once stay alive, saying so
	for _, r := range s.Retired {
		if _, taken := site["p/"+r.Slug+".html"]; taken {
			return nil, fmt.Errorf("the link p/%s.html is both a live product and a retired one", r.Slug)
		}
		d := baseData("../")
		d.Gone = r
		d.Title = r.Title + " · " + s.Settings.StoreName
		d.Desc = "No longer listed."
		d.NoIndex = true
		if err := render(site, "p/"+r.Slug+".html", "gone", d); err != nil {
			return nil, err
		}
	}

	od := baseData("")
	od.Title = "Your order · " + s.Settings.StoreName
	od.Desc = "Prepare your order as a WhatsApp message to " + s.Settings.StoreName + "."
	od.NoIndex = true
	if err := render(site, "order.html", "order", od); err != nil {
		return nil, err
	}

	data, err := json.Marshal(map[string]any{
		"store": s.Settings.StoreName, "currency": cur, "country": s.Settings.Country, "phone": phone.Digits,
		"asOf": asOf, "key": catalog.Slugify(s.Settings.StoreName) + "-" + phone.Digits, "products": js,
	})
	if err != nil {
		return nil, err
	}
	site["assets/catalog.js"] = append(append([]byte("window.SHOP = "), data...), ";\n"...)
	for _, f := range []string{"shop.js", "shop.css"} {
		b, err := static.ReadFile("static/" + f)
		if err != nil {
			return nil, err
		}
		site["assets/"+f] = b
	}

	if base != "" {
		var sm bytes.Buffer
		sm.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		for _, u := range append([]string{base}, shareLinks(cards)...) {
			fmt.Fprintf(&sm, "  <url><loc>%s</loc></url>\n", template.HTMLEscapeString(u))
		}
		sm.WriteString("</urlset>\n")
		site["sitemap.xml"] = sm.Bytes()
		site["robots.txt"] = []byte("User-agent: *\nAllow: /\nSitemap: " + base + "sitemap.xml\n")
	}
	site["HOW-TO-PUBLISH.txt"] = []byte(howTo(s))
	return site, nil
}

func shareLinks(cards []card) []string {
	var out []string
	for _, c := range cards {
		out = append(out, c.Share)
	}
	return out
}

func render(site Site, path, name string, d pageData) error {
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, name, d); err != nil {
		return fmt.Errorf("could not build %s: %w", path, err)
	}
	site[path] = b.Bytes()
	return nil
}

func askText(s *catalog.Shop, p catalog.Product, c card, asOf string) string {
	if !c.Orderable {
		return fmt.Sprintf("Hi %s, I saw %s [%s] in your online catalogue (listed as out of stock on %s). Will it be available again?", s.Settings.StoreName, p.Title, p.ID, asOf)
	}
	return fmt.Sprintf("Hi %s, I'm asking about %s [%s], listed at %s in your online catalogue on %s. Is it available?", s.Settings.StoreName, p.Title, p.ID, c.Now, asOf)
}

// photo decides how a product image appears. In a preview a remote photo is a
// labelled box: loading it would make the tool reach out to another server.
func photo(p catalog.Product, root string, preview bool) image {
	if p.Image == "" {
		return image{Note: "No photo"}
	}
	u, err := url.Parse(p.Image)
	remote := err == nil && u.Scheme != ""
	switch {
	case remote && preview:
		return image{Note: "Photo from " + u.Hostname() + " — shown on the published store"}
	case remote:
		return image{Show: true, Src: p.Image}
	case preview:
		return image{Note: "Photo file " + p.Image + " — put it in the store folder before publishing"}
	}
	return image{Show: true, Src: root + p.Image}
}

func absolute(base, img string) string {
	if u, err := url.Parse(img); err == nil && u.Scheme != "" {
		return img
	}
	return base + img
}

func summary(s *catalog.Shop) string {
	if s.Settings.About != "" {
		return clip(s.Settings.About, 160)
	}
	return fmt.Sprintf("%s: %d products. Order on WhatsApp.", s.Settings.StoreName, len(s.Products))
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func displayDate(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return "an unrecorded date"
	}
	return t.Format("2 Jan 2006")
}

func howTo(s *catalog.Shop) string {
	return `Your storefront for ` + s.Settings.StoreName + `

This folder is the whole store. Upload all of it, as it is, to any static web
host (GitHub Pages, Cloudflare Pages, Netlify Drop, or your own hosting), at
the address you entered in the tool: ` + s.Settings.BaseURL + `

- index.html is the catalogue. Each product has its own page in p/, and that
  page's address is the link to share.
- If your image_link column used paths such as images/tote.jpg, copy those
  photo files into an images/ folder here before you upload.
- order.html lets a buyer list items and prepares a WhatsApp message to you.
  Nothing is sent by the store: the buyer sends the message, and nothing is
  confirmed until you reply.
- Stock and prices are as of ` + displayDate(s.StockAsOf) + `. When they change, re-import
  your catalogue in the tool, build the store again and upload it again.
`
}

// Zip packs the site into one archive, files in name order.
func Zip(site Site, now time.Time) ([]byte, error) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	names := make([]string, 0, len(site))
	for n := range site {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := w.CreateHeader(&zip.FileHeader{Name: "storefront/" + n, Method: zip.Deflate, Modified: now})
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(site[n]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
