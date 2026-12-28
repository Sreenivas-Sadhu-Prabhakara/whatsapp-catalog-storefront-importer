package catalog

import (
	"strings"
	"testing"
	"time"
)

const header = "id,title,description,availability,condition,price,link,image_link,brand\n"

func problems(r ImportResult) string {
	var b []string
	for _, p := range r.Problems {
		b = append(b, p.Problem)
	}
	return strings.Join(b, " | ")
}

func TestImportMetaFeed(t *testing.T) {
	file := header +
		`TOTE-1,Blue block-print tote,"Cotton, hand printed",in stock,new,1250.00 INR,https://x.example/t,https://img.example/t.jpg,Asha Prints` + "\n" +
		`DIYA-6,Clay diya set of 6,,out of stock,new,85.50 INR,,images/diya.jpg,` + "\n" +
		`SHAWL-K,Kullu shawl,,preorder,new,"₹3,499",,,` + "\n" +
		`MAT-2,Sabai grass mat,,,new,450 INR,,,` + "\n"
	r := Import([]byte(file), INR)
	if !r.OK() {
		t.Fatalf("problems: %s", problems(r))
	}
	if r.Rows != 4 || len(r.Products) != 4 {
		t.Fatalf("rows %d products %d", r.Rows, len(r.Products))
	}
	p := r.Products[0]
	if p.Slug != "tote-1" || p.Price != 125000 || p.Description != "Cotton, hand printed" || p.Stock() != InStock || p.Line != 2 {
		t.Errorf("tote: %+v", p)
	}
	if r.Products[1].Stock() != OutOfStock || r.Products[1].Stock().Orderable() || r.Products[1].Price != 8550 {
		t.Errorf("diya: %+v", r.Products[1])
	}
	if r.Products[2].Stock() != Preorder || r.Products[2].Price != 349900 {
		t.Errorf("shawl: %+v", r.Products[2])
	}
	// a missing availability is never shown as in stock
	if r.Products[3].Stock() != Unknown || r.Products[3].Stock().Label() != "Stock to be confirmed" {
		t.Errorf("mat: %+v", r.Products[3])
	}
	if len(r.Warnings) == 0 {
		t.Error("the missing availability must be warned about")
	}
}

func TestImportRefusesWholeFileOnAnyBadRow(t *testing.T) {
	file := header +
		"A1,Good one,,in stock,new,100 INR,,,\n" +
		"A2,Decimal comma,,in stock,new,\"80,50\",,,\n" +
		"A3,Dollars,,in stock,new,9.99 USD,,,\n" +
		"A4,Pesos in an Indian shop,,in stock,new,450 PHP,,,\n" +
		"A5,Free,,in stock,new,0,,,\n" +
		"A6,Odd stock,,yes,new,100,,,\n" +
		"A7,Script image,,in stock,new,100,,javascript:alert(1),\n" +
		",No id,,in stock,new,100,,,\n"
	r := Import([]byte(file), INR)
	if r.OK() || len(r.Products) != 0 {
		t.Fatalf("a file with bad rows must import nothing, got %d products", len(r.Products))
	}
	if len(r.Problems) != 7 {
		t.Fatalf("want 7 problems, one per bad row; got %d: %s", len(r.Problems), problems(r))
	}
	for i, line := range []int{3, 4, 5, 6, 7, 8, 9} {
		if r.Problems[i].Line != line {
			t.Errorf("problem %d on line %d, want %d (%s)", i, r.Problems[i].Line, line, r.Problems[i].Problem)
		}
	}
}

func TestImportDuplicateAndLookAlikeIDs(t *testing.T) {
	file := header +
		"TOTE-1,Tote,,in stock,new,100,,,\n" +
		"tote_1,Tote again,,in stock,new,100,,,\n" +
		"BAG,Bag,,in stock,new,100,,,\n" +
		"BAG,Bag copy,,in stock,new,100,,,\n"
	r := Import([]byte(file), INR)
	if r.OK() || len(r.Problems) != 2 {
		t.Fatalf("want 2 problems, got %s", problems(r))
	}
	if !strings.Contains(r.Problems[0].Problem, "same link") || !strings.Contains(r.Problems[0].Problem, "line 2") {
		t.Errorf("look-alike id: %s", r.Problems[0].Problem)
	}
	if !strings.Contains(r.Problems[1].Problem, "used again") {
		t.Errorf("duplicate id: %s", r.Problems[1].Problem)
	}
}

func TestImportLookAlikeTitlesWarn(t *testing.T) {
	r := Import([]byte(header+"A,Blue Tote,,in stock,new,100 INR,,,\nB,blue-tote,,in stock,new,100 INR,,,\n"), INR)
	if !r.OK() || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Problem, "listed twice") {
		t.Fatalf("want one look-alike title warning, got %+v %s", r.Warnings, problems(r))
	}
}

func TestImportDamagedFilesFailLoudly(t *testing.T) {
	cases := map[string]string{
		"empty":         "",
		"blank":         "\n\n  \n",
		"header only":   header,
		"no price col":  "id,title\nA,B\n",
		"cut off quote": header + "A,\"Unclosed,,in stock,new,100,,,\n",
		"short row":     header + "A,Title,in stock,100\n",
		"not utf8":      header + "A,\xff\xfe,,in stock,new,100,,,\n",
	}
	for name, file := range cases {
		r := Import([]byte(file), INR)
		if r.OK() || len(r.Problems) == 0 || len(r.Products) != 0 {
			t.Errorf("%s: want refusal with a problem, got ok=%v %s", name, r.OK(), problems(r))
		}
	}
}

func TestImportTSVAndBOMAndQuantity(t *testing.T) {
	file := "\xef\xbb\xbfid\ttitle\tprice\tavailability\tinventory\n" +
		"P1\tPot\t₱1,500.00\tin stock\t0\n" +
		"P2\tVase\t250 PHP\t\t2\n" +
		"P3\tBowl\t99\tin stock\t10\n"
	r := Import([]byte(file), PHP)
	if !r.OK() {
		t.Fatalf("problems: %s", problems(r))
	}
	if r.Products[0].Stock() != OutOfStock || r.Products[0].Price != 150000 {
		t.Errorf("in stock with quantity 0 must show out of stock: %+v", r.Products[0])
	}
	if r.Products[1].Stock() != InStock || !r.Products[1].FewLeft(3) {
		t.Errorf("blank availability with quantity 2: %+v", r.Products[1])
	}
	if r.Products[2].FewLeft(3) {
		t.Error("10 left is not few")
	}
	bad := Import([]byte("id,title,price,inventory,quantity_to_sell_on_facebook\nA,B,100,3,4\n"), INR)
	if bad.OK() {
		t.Error("disagreeing quantities must be refused")
	}
}

func TestImportSalePrice(t *testing.T) {
	file := "id,title,price,sale_price,sale_price_effective_date\n" +
		"A,On sale,1000 INR,800 INR,\n" +
		"B,Not lower,1000 INR,1200 INR,\n" +
		"C,Dated sale,1000 INR,700 INR,2026-12-01T00:00+0530/2026-12-31T23:59+0530\n"
	r := Import([]byte(file), INR)
	if !r.OK() {
		t.Fatal(problems(r))
	}
	if r.Products[0].Unit() != 80000 || r.Products[1].Unit() != 100000 || r.Products[2].Unit() != 100000 {
		t.Errorf("units: %d %d %d", r.Products[0].Unit(), r.Products[1].Unit(), r.Products[2].Unit())
	}
	if len(r.Warnings) < 2 {
		t.Errorf("both unused sale prices must be warned about: %+v", r.Warnings)
	}
}

func TestImportFlagsSignedImageHosts(t *testing.T) {
	r := Import([]byte("id,title,price,image_link\nA,B,100,https://scontent.xx.fbcdn.net/v/t45/abc.jpg?oe=6789ABCD\n"), INR)
	found := false
	for _, w := range r.Warnings {
		found = found || strings.Contains(w.Problem, "time-limited")
	}
	if !r.OK() || !found {
		t.Errorf("want a warning about fbcdn links: %+v", r.Warnings)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{"TOTE-Blue/01": "tote-blue-01", "  a  b ": "a-b", "--x--": "x", "हस्त": "", "SKU_001": "sku-001"}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q want %q", in, got, want)
		}
	}
}

func shopWith(t *testing.T, file string) *Shop {
	t.Helper()
	s := New()
	r := Import([]byte(file), INR)
	if _, err := s.ApplyImport(r, "f.csv", time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err, problems(r))
	}
	return s
}

func TestReimportRetiresLinksAndNamesDroppedFlags(t *testing.T) {
	s := shopWith(t, "id,title,price,availability\nA,Alpha,100,in stock\nB,Beta,100,in stock\n")
	if err := s.SetFlag("A", OutOfStock, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFlag("A", "sold", time.Now()); err == nil {
		t.Error("an unknown flag must be refused")
	}
	out, err := s.ApplyImport(Import([]byte("id,title,price,availability\nA,Alpha,100,in stock\nC,Gamma,100,in stock\n"), INR), "g.csv", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Retired) != 1 || out.Retired[0].Slug != "b" || len(s.Retired) != 1 {
		t.Errorf("B must be retired: %+v", out)
	}
	if len(out.FlagsDropped) != 1 || !strings.Contains(out.FlagsDropped[0], "Alpha") {
		t.Errorf("the dropped flag on Alpha must be named: %+v", out.FlagsDropped)
	}
	if s.Products[0].Stock() != InStock {
		t.Error("after re-import the file's stock wins")
	}
	// a different product may not take over a link that was shared for B
	r := Import([]byte("id,title,price\nb,Something else entirely,100\n"), INR)
	if r.OK() {
		s2 := *s
		s2.Retired[0].ID = "B"
		if _, err := s2.ApplyImport(r, "h.csv", time.Now()); err == nil || !strings.Contains(err.Error(), "reuse the link") {
			t.Errorf("want refusal to reuse a retired link, got %v", err)
		}
	}
	// the same product coming back is restored
	out, err = s.ApplyImport(Import([]byte("id,title,price\nA,Alpha,100\nB,Beta,100\n"), INR), "i.csv", time.Now())
	if err != nil || len(out.Restored) != 1 {
		t.Errorf("B back: %+v %v", out, err)
	}
	found := false
	for _, r := range s.Retired {
		found = found || r.Slug == "c"
	}
	if !found {
		t.Error("C must now be retired")
	}
}

func TestSettingsAndReadiness(t *testing.T) {
	s := New()
	if ok, _ := s.Ready(false); ok {
		t.Fatal("an empty shop is not ready")
	}
	if err := s.PutSettings(Settings{StoreName: "Asha", Country: India, WhatsApp: "98765 4321"}); err == nil {
		t.Error("a 9-digit number must be refused")
	}
	if err := s.PutSettings(Settings{StoreName: "Asha", Country: India, WhatsApp: "98765 43210", BaseURL: "https://asha.example/shop?x=1"}); err == nil {
		t.Error("a base URL with a query must be refused")
	}
	if err := s.PutSettings(Settings{StoreName: "Asha", Country: India, WhatsApp: "98765 43210", BaseURL: "https://asha.example/shop", LowStockAt: 3}); err != nil {
		t.Fatal(err)
	}
	if s.Settings.BaseURL != "https://asha.example/shop/" {
		t.Errorf("base URL %q", s.Settings.BaseURL)
	}
	s.ApplyImport(Import([]byte("id,title,price,availability\nA,Alpha,100,out of stock\n"), INR), "f", time.Now())
	if ok, why := s.Ready(false); ok || !strings.Contains(strings.Join(why, " "), "out of stock") {
		t.Errorf("a shop where nothing can be ordered is not ready: %v", why)
	}
	s.SetFlag("A", InStock, time.Now())
	if ok, why := s.Ready(true); !ok {
		t.Errorf("ready: %v", why)
	}
	if err := s.PutSettings(Settings{StoreName: "Asha", Country: Philippines, WhatsApp: "0917 123 4567"}); err == nil {
		t.Error("the country may not change while products are priced in INR")
	}
	s.Settings.BaseURL = ""
	if ok, _ := s.Ready(false); !ok {
		t.Error("the preview does not need the web address")
	}
	if ok, _ := s.Ready(true); ok {
		t.Error("the download needs the web address")
	}
}
