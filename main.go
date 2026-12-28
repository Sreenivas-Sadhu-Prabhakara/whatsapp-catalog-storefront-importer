// Command whatsapp-catalog-storefront-importer reads a WhatsApp Business / Meta
// catalogue file and builds a small static storefront from it: a page per
// product with its own link, stock flags, and an order page that prepares a
// WhatsApp message to the seller.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves its interface on the loopback address, keeps everything in one JSON
// file on this machine, and makes no outbound network connection: it does not
// fetch the catalogue from Meta, does not upload the store anywhere, and sends
// no message. The seller downloads the storefront folder and hosts it.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./whatsapp-catalog-storefront-importer-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("whatsapp-catalog-storefront-importer: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("WhatsApp catalogue to storefront importer")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
