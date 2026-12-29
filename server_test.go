package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/drug-recall-nsq-alert-subscriber/internal/recall"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, emptyFS{})
}

type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

func do(t *testing.T, s *Server, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, r)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func TestEndToEndMatchAndQuarantine(t *testing.T) {
	s := newTestServer(t)

	// Record a stock item.
	rec, out := do(t, s, "PUT", "/api/stock", stockRequest{
		Product: "Calpol", Molecule: "Paracetamol", Maker: "GlaxoSmithKline", Batches: []string{"A-23"}, Qty: "120",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put stock: %d %v", rec.Code, out)
	}
	stockID, _ := out["id"].(string)
	if stockID == "" {
		t.Fatal("expected a stock id back")
	}

	// Import a CDSCO-style list that names that batch.
	rec, out = do(t, s, "POST", "/api/list", importListRequest{
		Source: "cdsco-central", Reference: "NSQ central May 2025", Issued: "2025-05-10",
		CSV: "Name of Product,Batch No,Manufactured By,NSQ Result\nCalpol (Paracetamol),A 23,GlaxoSmithKline Pvt Ltd,Assay\n",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("import list: %d %v", rec.Code, out)
	}

	// State should now carry one batch-level match.
	rec, _ = do(t, s, "GET", "/api/state", nil)
	var state stateResponse
	json.Unmarshal(rec.Body.Bytes(), &state)
	if len(state.Matches) != 1 || state.Matches[0].Level != recall.LevelBatch {
		t.Fatalf("expected one batch-level match, got %+v", state.Matches)
	}
	if state.ChainBreak != -1 {
		t.Error("an empty quarantine log should report an intact chain")
	}

	// Quarantine the matched batch; the server fills the snapshot from the stock.
	rec, out = do(t, s, "POST", "/api/quarantine", quarantineRequest{
		Action: "quarantine", StockID: stockID, Batch: "A-23", Qty: "120",
		ActedOn: recall.NewDate(2025, 5, 12), AlertSource: "cdsco-central",
		AlertRef: "NSQ central May 2025", AlertReason: "Assay", Operator: "pharmacist", Supersedes: -1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("quarantine: %d %v", rec.Code, out)
	}
	if out["product"] != "Calpol" {
		t.Errorf("server should snapshot the product name from the stock item; got %v", out["product"])
	}

	rec, _ = do(t, s, "GET", "/api/state", nil)
	json.Unmarshal(rec.Body.Bytes(), &state)
	if state.QUnits != 120 {
		t.Errorf("expected 120 units quarantined, got %d", state.QUnits)
	}
}

// Trap 25, end to end: the web qty goes through the one count parser, so a
// malformed comma number is refused and a well-formed grouped one is accepted.
func TestStockQtyParsedServerSide(t *testing.T) {
	s := newTestServer(t)
	if rec, _ := do(t, s, "PUT", "/api/stock", stockRequest{Product: "X", Qty: "1,5"}); rec.Code != http.StatusBadRequest {
		t.Errorf(`qty "1,5" must be rejected, got %d`, rec.Code)
	}
	rec, out := do(t, s, "PUT", "/api/stock", stockRequest{Product: "Y", Qty: "1,200"})
	if rec.Code != http.StatusOK {
		t.Fatalf(`qty "1,200" should be accepted, got %d %v`, rec.Code, out)
	}
	if q, _ := out["qty"].(float64); q != 1200 {
		t.Errorf(`qty "1,200" should parse to 1200, got %v`, out["qty"])
	}
}

func TestImportListRejectsUnknownSource(t *testing.T) {
	s := newTestServer(t)
	rec, _ := do(t, s, "POST", "/api/list", importListRequest{
		Source: "— choose —", Reference: "x", CSV: "product\nA\n",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown source value must be rejected, got %d", rec.Code)
	}
}

func TestBackupRoundTrip(t *testing.T) {
	s := newTestServer(t)
	do(t, s, "PUT", "/api/stock", stockRequest{Product: "Amoxil", Maker: "Cipla"})
	rec, _ := do(t, s, "GET", "/api/register.json", nil)
	backup := rec.Body.Bytes()

	// Import it back into a fresh server.
	s2 := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/register.json", bytes.NewReader(backup))
	rec2 := httptest.NewRecorder()
	s2.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("restore failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var state stateResponse
	json.Unmarshal(rec2.Body.Bytes(), &state)
	if len(state.Stock) != 1 || state.Stock[0].Product != "Amoxil" {
		t.Errorf("restore lost the stock: %+v", state.Stock)
	}
}
