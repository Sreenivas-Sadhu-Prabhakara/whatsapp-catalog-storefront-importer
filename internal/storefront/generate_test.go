package storefront

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/whatsapp-catalog-storefront-importer/internal/catalog"
)

var when = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func readyShop(t *testing.T, file string) *catalog.Shop {
	t.Helper()
	s := catalog.New()
	if err := s.PutSettings(catalog.Settings{StoreName: "Asha <Prints> & Co", Country: catalog.India, WhatsApp: "98765 43210",
		BaseURL: "https://asha.example/shop", InvoiceFields: true, LowStockAt: 3}); err != nil {
		t.Fatal(err)
	}
	r := catalog.Import([]byte(file), catalog.INR)
	if _, err := s.ApplyImport(r, "f.csv", when); err != nil {
		t.Fatalf("%v %+v", err, r.Problems)
	}
	return s
}

const feed = "id,title,description,availability,price,sale_price,image_link,inventory\n" +
	`TOTE-1,Blue tote <script>alert(1)</script>,"Line one` + "\n" + `line two",in stock,1250.00 INR,,https://img.example/t.jpg,2` + "\n" +
	`DIYA-6,Clay diya set,,out of stock,85.50 INR,,images/diya.jpg,` + "\n" +
	`SHAWL,Kullu shawl,,preorder,"3,499 INR","2,999 INR",,` + "\n"

func TestGenerateBuildsEveryPage(t *testing.T) {
	s := readyShop(t, feed)
	site, err := Generate(s, Options{Now: when})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "order.html", "p/tote-1.html", "p/diya-6.html", "p/shawl.html", "assets/shop.js", "assets/shop.css", "assets/catalog.js", "sitemap.xml", "robots.txt", "HOW-TO-PUBLISH.txt"} {
		if len(site[f]) == 0 {
			t.Errorf("missing %s", f)
		}
	}
	if _, ok := site["assets/shop.test.js"]; ok {
		t.Error("the test file must not ship in the store")
	}
	tote := string(site["p/tote-1.html"])
	// catalogue text is text, never markup
	if strings.Contains(tote, "<script>alert") || !strings.Contains(tote, "&lt;script&gt;") {
		t.Error("a title must be escaped")
	}
	if !strings.Contains(tote, "Asha &lt;Prints&gt; &amp; Co") {
		t.Error("the store name must be escaped")
	}
	for _, want := range []string{"₹1,250.00", "Few left", `<link rel="canonical" href="https://asha.example/shop/p/tote-1.html">`,
		`og:image" content="https://img.example/t.jpg"`, "Stock as of 29 Dec 2026", `class="buy" data-id="TOTE-1"`, "https://wa.me/919876543210?text="} {
		if !strings.Contains(tote, want) {
			t.Errorf("tote page lacks %q", want)
		}
	}
	diya := string(site["p/diya-6.html"])
	if strings.Contains(diya, `class="buy"`) || !strings.Contains(diya, "out of stock and cannot be ordered") {
		t.Error("an out-of-stock product must have no order button")
	}
	if !strings.Contains(diya, `src="../images/diya.jpg"`) {
		t.Error("a local photo path is relative to the store folder")
	}
	shawl := string(site["p/shawl.html"])
	if !strings.Contains(shawl, "<s>₹3,499.00</s> ₹2,999.00") || !strings.Contains(shawl, "Made to order") {
		t.Error("sale price and preorder flag")
	}
	if !strings.Contains(string(site["sitemap.xml"]), "<loc>https://asha.example/shop/p/shawl.html</loc>") {
		t.Error("sitemap")
	}
	order := string(site["order.html"])
	if !strings.Contains(order, "GSTIN") || !strings.Contains(order, "rule 46") || !strings.Contains(order, "not an invoice") {
		t.Error("the optional GST fields and their sourced rule must be on the order page")
	}
	cat := string(site["assets/catalog.js"])
	if !strings.Contains(cat, `"unit":299900`) || !strings.Contains(cat, `"phone":"919876543210"`) || strings.Contains(cat, "<script>") {
		t.Errorf("catalog.js: %s", cat)
	}
}

func TestAskLinkCarriesPriceAndDate(t *testing.T) {
	s := readyShop(t, feed)
	site, _ := Generate(s, Options{Now: when})
	page := string(site["p/tote-1.html"])
	i := strings.Index(page, "https://wa.me/")
	link := page[i : i+strings.Index(page[i:], `"`)]
	u, err := url.Parse(strings.ReplaceAll(link, "&amp;", "&"))
	if err != nil {
		t.Fatal(err)
	}
	text := u.Query().Get("text")
	if !strings.Contains(text, "[TOTE-1], listed at ₹1,250.00 in your online catalogue on 29 Dec 2026") {
		t.Errorf("ask text: %q", text)
	}
}

func TestRetiredLinksStayAlive(t *testing.T) {
	s := readyShop(t, feed)
	if _, err := s.ApplyImport(catalog.Import([]byte("id,title,price,availability\nTOTE-1,Blue tote,1250,in stock\n"), catalog.INR), "g.csv", when); err != nil {
		t.Fatal(err)
	}
	site, err := Generate(s, Options{Now: when})
	if err != nil {
		t.Fatal(err)
	}
	gone := string(site["p/shawl.html"])
	if !strings.Contains(gone, "no longer in") || !strings.Contains(gone, `name="robots" content="noindex"`) {
		t.Errorf("a retired product keeps a page saying so: %s", gone)
	}
	if strings.Contains(string(site["sitemap.xml"]), "shawl") || strings.Contains(string(site["index.html"]), "Kullu") {
		t.Error("a retired product is not listed")
	}
}

func TestPreviewLoadsNoRemotePhotoAndRefusesWhenNotReady(t *testing.T) {
	s := readyShop(t, feed)
	s.Settings.BaseURL = ""
	if _, err := Generate(s, Options{Now: when}); err == nil {
		t.Error("a download needs the web address")
	}
	site, err := Generate(s, Options{Preview: true, Now: when})
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range site {
		if strings.Contains(string(b), `src="https://`) {
			t.Errorf("%s loads a remote photo in the preview", name)
		}
	}
	if !strings.Contains(string(site["index.html"]), "img-src 'self' data:") {
		t.Error("preview CSP must forbid remote images")
	}
	s.Settings.WhatsApp = ""
	if _, err := Generate(s, Options{Preview: true, Now: when}); err == nil || !strings.Contains(err.Error(), "WhatsApp") {
		t.Errorf("no number, no store: %v", err)
	}
}

func TestZip(t *testing.T) {
	s := readyShop(t, feed)
	site, _ := Generate(s, Options{Now: when})
	b, err := Zip(site, when)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.File) != len(site) || r.File[0].Name != "storefront/HOW-TO-PUBLISH.txt" {
		t.Errorf("zip has %d files, first %s", len(r.File), r.File[0].Name)
	}
}

// TestShopJS runs the storefront script's own tests (cart totals, message,
// link encoding, GSTIN/TIN checks) so that `go test ./...` covers them too.
func TestShopJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: run `node --test internal/storefront/static` where it is")
	}
	out, err := exec.Command(node, "--test", "static/shop.test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("storefront script tests failed:\n%s", out)
	}
}
