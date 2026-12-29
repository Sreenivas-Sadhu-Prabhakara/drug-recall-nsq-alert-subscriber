// Command drug-recall-nsq-alert-subscriber helps a pharmacy or diagnostic lab
// keep up with drug recalls and not-of-standard-quality (NSQ) notices.
//
// It records the medicines the business actually stocks — by molecule, brand,
// maker and the batch numbers on the shelf — and matches them against the
// recall and NSQ lists the business imports from the official sources: the
// CDSCO monthly NSQ and spurious-drug lists in India, the FDA recall advisories
// in the Philippines. When a list names something stocked, the tool says so and
// how certain the tie is, and lets the operator record quarantine action in an
// append-only, hash-chained register.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes NO outbound network
// connection of any kind: it never contacts CDSCO, the FDA or anyone else, so
// the recall lists are the operator's to import and keep current.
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
	data := flag.String("data", "./drug-recall-nsq-alert-subscriber-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("drug-recall-nsq-alert-subscriber: %v", err)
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
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Drug Recall & NSQ Alert Subscriber")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; import the recall lists yourself; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
