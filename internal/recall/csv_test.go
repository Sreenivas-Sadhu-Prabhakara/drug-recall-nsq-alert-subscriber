package recall

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadAlertCSVMapsVaryingHeaders(t *testing.T) {
	// Headings in the CDSCO style, different wording than the tool's own.
	in := "Name of Product,Batch No,Manufactured By,NSQ Result,Reporting Month & Year\n" +
		"Calpol (Paracetamol),A-23,GlaxoSmithKline Pvt Ltd,Assay,May 2025\n" +
		"Dolo 650,,Micro Labs,Dissolution,May 2025\n"
	alerts, warnings, err := ReadAlertCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 2 {
		t.Fatalf("expected 2 alerts, got %d", len(alerts))
	}
	if alerts[0].Product != "Calpol (Paracetamol)" || alerts[0].Batch != "A-23" || alerts[0].Maker != "GlaxoSmithKline Pvt Ltd" {
		t.Errorf("first alert mapped wrong: %+v", alerts[0])
	}
	if alerts[0].Reason != "Assay" {
		t.Errorf("NSQ Result should map to reason, got %q", alerts[0].Reason)
	}
	// The unrecognised month column must be reported, not silently swallowed.
	if len(warnings) == 0 || !strings.Contains(warnings[0], "not recognised") {
		t.Errorf("an unmapped column should warn; got %v", warnings)
	}
}

// An unquoted comma in a maker's address splits that value and shifts every
// later column, so the batch read for the row is wrong text and a recalled batch
// could read as clean. The row still imports, but the operator must be warned.
func TestReadAlertCSVWarnsOnRaggedRow(t *testing.T) {
	in := "Name of Product,Batch No,Manufactured By,NSQ Result\n" +
		"Calpol,A-23,Himalaya Meditek Pvt Ltd, Plot 35, MIDC,Assay\n"
	alerts, warnings, err := ReadAlertCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(alerts))
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "row 2") && strings.Contains(w, "not quoted") {
			found = true
		}
	}
	if !found {
		t.Errorf("a row wider than the header must warn of a probable unquoted comma; got %v", warnings)
	}
}

func TestReadAlertCSVRejectsFileWithoutProduct(t *testing.T) {
	in := "Batch,Maker\nA-1,X Pharma\n"
	if _, _, err := ReadAlertCSV(strings.NewReader(in)); err == nil {
		t.Error("a file with no product/drug-name column must be refused, not half-imported")
	}
}

func TestReadStockCSVParsesBatchesAndQty(t *testing.T) {
	in := "product,molecule,maker,batches,qty\n" +
		"Calpol,Paracetamol,GSK,A-23; B-19,\"1,200\"\n"
	items, _, err := ReadStockCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if len(items[0].Batches) != 2 || items[0].Batches[0] != "A-23" {
		t.Errorf("batches not split on ';': %+v", items[0].Batches)
	}
	if items[0].Qty != 1200 {
		t.Errorf("qty with Indian comma should be 1200, got %d", items[0].Qty)
	}
}

func TestStockCSVRoundTrip(t *testing.T) {
	items := []StockItem{{Product: "Calpol", Molecule: "Paracetamol", Maker: "GSK", Batches: []string{"A-23", "B-19"}, Qty: 120}}
	var buf bytes.Buffer
	if err := WriteStockCSV(&buf, items); err != nil {
		t.Fatal(err)
	}
	back, _, err := ReadStockCSV(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 1 || back[0].Product != "Calpol" || back[0].Qty != 120 || len(back[0].Batches) != 2 {
		t.Errorf("round trip lost data: %+v", back)
	}
}

func TestWriteQuarantineCSVStatesChainStatus(t *testing.T) {
	r := New()
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1))
	var buf bytes.Buffer
	if err := WriteQuarantineCSV(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "chain intact") {
		t.Errorf("export should state the chain verified; got %q", buf.String())
	}
	// Now break it and re-export.
	r.Quarantine[0].Qty = 1
	buf.Reset()
	WriteQuarantineCSV(&buf, r)
	if !strings.Contains(buf.String(), "CHAIN BROKEN at entry 0") {
		t.Errorf("export should flag a broken chain; got %q", buf.String())
	}
}
