package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/whatsapp-catalog-storefront-importer/internal/catalog"
	"github.com/sreenivas-sadhu-prabhakara/whatsapp-catalog-storefront-importer/internal/storefront"
)

// maxBodyBytes caps every request body. A WhatsApp catalogue of a few thousand
// rows is well inside it.
const maxBodyBytes = 8 << 20

// Server wires the local interface, the JSON API and the storefront preview
// over one Store. Everything is same-origin on the loopback address.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
	h     http.Handler
}

// NewServer builds the router. now is injectable so tests can fix the clock.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("PUT /api/flag", s.handleFlag)
	s.mux.HandleFunc("POST /api/clear", s.handleClear)
	s.mux.HandleFunc("GET /api/storefront.zip", s.handleZip)
	s.mux.HandleFunc("GET /preview/{file...}", s.handlePreview)
	// A page on another site open in the same browser must not clear or replace the catalogue (CSRF).
	s.h = http.NewCrossOriginProtection().Handler(s.mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	s.h.ServeHTTP(w, r)
}

// ---------- state ----------

type productView struct {
	catalog.Product
	Effective  catalog.Stock `json:"stock"`
	StockLabel string        `json:"stockLabel"`
	PriceText  string        `json:"priceText"`
	WasText    string        `json:"wasText,omitempty"`
	Few        bool          `json:"few"`
	Link       string        `json:"link,omitempty"`
}

type phoneView struct {
	OK       bool   `json:"ok"`
	Display  string `json:"display,omitempty"`
	Warning  string `json:"warning,omitempty"`
	Error    string `json:"error,omitempty"`
	TestLink string `json:"testLink,omitempty"`
}

type stateResponse struct {
	DataFile  string                  `json:"dataFile"`
	Settings  catalog.Settings        `json:"settings"`
	Currency  catalog.Currency        `json:"currency"`
	Products  []productView           `json:"products"`
	Retired   []catalog.Retired       `json:"retired"`
	Import    catalog.ImportRecord    `json:"import"`
	StockAsOf string                  `json:"stockAsOf"`
	Phone     phoneView               `json:"phone"`
	Checks    []catalog.Check         `json:"checks"`
	Rules     map[string]catalog.Rule `json:"rules"`
}

func (s *Server) state() stateResponse {
	var out stateResponse
	s.store.Read(func(shop *catalog.Shop) {
		cur := shop.Currency()
		out = stateResponse{DataFile: s.store.Path(), Settings: shop.Settings, Currency: cur, Products: []productView{},
			Retired: append([]catalog.Retired{}, shop.Retired...), Import: shop.Import, StockAsOf: shop.StockAsOf, Checks: shop.Readiness(),
			Rules: map[string]catalog.Rule{"invoice": catalog.InvoiceRule(shop.Settings.Country), "commerce": catalog.CommercePolicyRule, "chat": catalog.ClickToChatRule}}
		for _, p := range shop.Products {
			v := productView{Product: p, Effective: p.Stock(), StockLabel: p.Stock().Label(), PriceText: catalog.Format(p.Unit(), cur), Few: p.FewLeft(shop.Settings.LowStockAt)}
			if p.Sale > 0 {
				v.WasText = catalog.Format(p.Price, cur)
			}
			if shop.Settings.BaseURL != "" {
				v.Link = shop.Settings.BaseURL + "p/" + p.Slug + ".html"
			}
			out.Products = append(out.Products, v)
		}
		if ph, err := shop.Phone(); err != nil {
			out.Phone = phoneView{Error: err.Error()}
		} else {
			out.Phone = phoneView{OK: true, Display: ph.Display, Warning: ph.Warning,
				TestLink: catalog.ChatLink(ph, "Test of the order link for "+shop.Settings.StoreName+": if you can read this in your own WhatsApp Business chat, orders will reach you.")}
		}
	})
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state())
}

// ---------- writes ----------

type importRequest struct {
	File string `json:"file"`
	Text string `json:"text"`
}

type importResponse struct {
	Applied bool                 `json:"applied"`
	Result  catalog.ImportResult `json:"result"`
	Changes catalog.ApplyResult  `json:"changes"`
	State   stateResponse        `json:"state"`
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var cur catalog.Currency
	s.store.Read(func(shop *catalog.Shop) { cur = shop.Currency() })
	res := catalog.Import([]byte(req.Text), cur)
	out := importResponse{Result: res}
	if res.OK() {
		err := s.store.Write(func(shop *catalog.Shop) error {
			if shop.Currency() != cur {
				return fmt.Errorf("the shop's country changed during the import: import again")
			}
			ch, err := shop.ApplyImport(res, path.Base(strings.ReplaceAll(req.File, "\\", "/")), s.now())
			out.Changes = ch
			return err
		})
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		out.Applied = true
	}
	out.State = s.state()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req catalog.Settings
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(shop *catalog.Shop) error { return shop.PutSettings(req) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

type flagRequest struct {
	ID   string        `json:"id"`
	Flag catalog.Stock `json:"flag"`
}

func (s *Server) handleFlag(w http.ResponseWriter, r *http.Request) {
	var req flagRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(shop *catalog.Shop) error { return shop.SetFlag(req.ID, req.Flag, s.now()) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Write(func(shop *catalog.Shop) error { shop.Clear(s.now()); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state())
}

// ---------- storefront ----------

func (s *Server) build(preview bool) (storefront.Site, error) {
	var site storefront.Site
	var err error
	s.store.Read(func(shop *catalog.Shop) {
		site, err = storefront.Generate(shop, storefront.Options{Preview: preview, Now: s.now()})
	})
	return site, err
}

func (s *Server) handleZip(w http.ResponseWriter, r *http.Request) {
	site, err := s.build(false)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	now := s.now()
	b, err := storefront.Zip(site, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="storefront-`+now.Format("2006-01-02")+`.zip"`)
	_, _ = w.Write(b)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	site, err := s.build(true)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, err.Error()+"\n")
		return
	}
	file := r.PathValue("file")
	if file == "" {
		file = "index.html"
	}
	b, ok := site[file]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if t := mime.TypeByExtension(path.Ext(file)); t != "" {
		w.Header().Set("Content-Type", t)
	}
	_, _ = w.Write(b)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
