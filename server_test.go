package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/whatsapp-catalog-storefront-importer/internal/catalog"
)

var fixed = time.Date(2026, 12, 29, 9, 30, 0, 0, time.UTC)

func newTestServer(t *testing.T, path string) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui, func() time.Time { return fixed }), store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

const csvFile = "id,title,availability,price\nTOTE-1,Blue tote,in stock,1250.00 INR\nDIYA-6,Clay diya set,,85.50 INR\n"

func TestWholeFlowSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.json")
	srv, _ := newTestServer(t, path)

	// the download is refused until the shop is ready, and says why
	if rec := do(t, srv, "GET", "/api/storefront.zip", nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "WhatsApp") {
		t.Fatalf("zip before setup = %d %s", rec.Code, rec.Body.String())
	}
	rec := do(t, srv, "PUT", "/api/settings", catalog.Settings{StoreName: "Asha Prints", Country: "IN", WhatsApp: "098765 43210", BaseURL: "https://asha.example", LowStockAt: 3})
	if rec.Code != 200 {
		t.Fatalf("settings %d %s", rec.Code, rec.Body.String())
	}
	st := decode[stateResponse](t, rec)
	if !st.Phone.OK || st.Phone.Display != "+91 98765 43210" || !strings.HasPrefix(st.Phone.TestLink, "https://wa.me/919876543210?text=") {
		t.Errorf("phone %+v", st.Phone)
	}
	out := decode[importResponse](t, do(t, srv, "POST", "/api/import", importRequest{File: `C:\Users\asha\catalogue.csv`, Text: csvFile}))
	if !out.Applied || len(out.State.Products) != 2 || out.State.Import.File != "catalogue.csv" {
		t.Fatalf("import %+v", out)
	}
	if p := out.State.Products[0]; p.PriceText != "₹1,250.00" || p.Link != "https://asha.example/p/tote-1.html" {
		t.Errorf("product view %+v", p)
	}
	if rec := do(t, srv, "PUT", "/api/flag", flagRequest{ID: "DIYA-6", Flag: catalog.OutOfStock}); rec.Code != 200 {
		t.Fatalf("flag %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, srv, "PUT", "/api/flag", flagRequest{ID: "DIYA-6", Flag: "gone"}); rec.Code != 400 {
		t.Errorf("an unknown flag must be refused, got %d", rec.Code)
	}

	// restart: the same file gives the same shop
	srv2, _ := newTestServer(t, path)
	st = decode[stateResponse](t, do(t, srv2, "GET", "/api/state", nil))
	if len(st.Products) != 2 || st.Products[1].Effective != catalog.OutOfStock || st.Settings.StoreName != "Asha Prints" {
		t.Fatalf("after restart %+v", st)
	}

	rec = do(t, srv2, "GET", "/api/storefront.zip", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip %d %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "storefront-2026-12-29.zip") || strings.Contains(cd, "9876") {
		t.Errorf("file name %q must carry the date and no phone number", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["storefront/p/tote-1.html"] || !names["storefront/order.html"] {
		t.Errorf("zip names %v", names)
	}

	prev := do(t, srv2, "GET", "/preview/p/diya-6.html", nil)
	if prev.Code != 200 || !strings.Contains(prev.Body.String(), "cannot be ordered") || !strings.HasPrefix(prev.Header().Get("Content-Type"), "text/html") {
		t.Errorf("preview %d %s", prev.Code, prev.Header().Get("Content-Type"))
	}
	if rec := do(t, srv2, "GET", "/preview/../shop.json", nil); rec.Code == 200 {
		t.Error("the preview must serve only storefront files")
	}
}

func TestBadImportChangesNothing(t *testing.T) {
	srv, _ := newTestServer(t, filepath.Join(t.TempDir(), "shop.json"))
	do(t, srv, "POST", "/api/import", importRequest{File: "a.csv", Text: csvFile})
	out := decode[importResponse](t, do(t, srv, "POST", "/api/import", importRequest{File: "b.csv", Text: "id,title,price\nX,Thing,\"80,50\"\n"}))
	if out.Applied || len(out.Result.Problems) != 1 || len(out.State.Products) != 2 || out.State.Import.File != "a.csv" {
		t.Fatalf("a refused import must leave the old list: %+v", out)
	}
	// a peso file in an Indian shop is refused, not imported as rupees
	out = decode[importResponse](t, do(t, srv, "POST", "/api/import", importRequest{File: "c.csv", Text: "id,title,price\nX,Thing,450 PHP\n"}))
	if out.Applied {
		t.Error("PHP prices imported into an INR shop")
	}
	if rec := do(t, srv, "PUT", "/api/settings", catalog.Settings{StoreName: "A", Country: "PH"}); rec.Code != 400 {
		t.Error("the country must not change under priced products")
	}
	if rec := do(t, srv, "POST", "/api/import", map[string]string{"file": "a", "text": "x", "extra": "y"}); rec.Code != 400 {
		t.Error("unknown fields must be refused")
	}
}

func TestEmptyDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.json")
	for _, content := range [][]byte{nil, []byte("{\"settings\":"), []byte("not json")} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Fatalf("a damaged data file %q opened as a shop", content)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "shop.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(sh *catalog.Shop) { n = sh.Settings.StoreName }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(sh *catalog.Shop) error { sh.Settings.StoreName = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "shop.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v %v", info.Mode(), err)
	}
	if err := rename("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("a rejected edit left %q in memory", name())
	}
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // the folder is now a file, so every save fails
	if err := rename("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("a failed save left %q in memory", name())
	}
}

// Review: a page on any other site, open in the seller's browser, could POST a plain-text body to the loopback
// API and clear the catalogue or import one with its own prices. Cross-site writes are refused; the tool's own
// same-origin requests still work.
func TestCrossSiteWritesAreRefused(t *testing.T) {
	srv, store := newTestServer(t, filepath.Join(t.TempDir(), "shop.json"))
	if rec := do(t, srv, "POST", "/api/import", map[string]string{"file": "a.csv", "text": csvFile}); rec.Code != http.StatusOK {
		t.Fatalf("same-origin import: %d %s", rec.Code, rec.Body)
	}
	for _, target := range []string{"/api/clear", "/api/import"} {
		req := httptest.NewRequest("POST", target, strings.NewReader(`{"file":"x.csv","text":"id,title,price\nTOTE-1,Blue tote,1 INR\n"}`))
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("cross-site POST %s = %d, want 403", target, rec.Code)
		}
	}
	store.Read(func(s *catalog.Shop) {
		if len(s.Products) != 2 || s.Products[0].Price != 125000 {
			t.Errorf("a cross-site request changed the shop: %+v", s.Products)
		}
	})
	req := httptest.NewRequest("PUT", "/api/flag", strings.NewReader(`{"id":"TOTE-1","flag":"out_of_stock"}`))
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("same-origin flag = %d %s", rec.Code, rec.Body)
	}
}
