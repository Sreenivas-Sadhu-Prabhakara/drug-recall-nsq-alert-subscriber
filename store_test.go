package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/drug-recall-nsq-alert-subscriber/internal/recall"
)

func TestOpenMissingFileStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Read(func(reg *recall.Register) {
		if len(reg.Stock) != 0 || len(reg.Lists) != 0 {
			t.Error("a missing file should open as an empty register")
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening a missing file must not create it")
	}
}

// Trap 23: an empty or truncated file must be refused, not opened as empty, or
// the quarantine log would be silently discarded.
func TestOpenEmptyFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("an empty data file must be refused")
	}
}

func TestOpenTruncatedFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte(`{"stock":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("a truncated data file must be refused, not read as empty")
	}
}

func TestWritePersistsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(func(reg *recall.Register) error {
		_, err := reg.PutStock(recall.StockItem{Product: "Calpol", Maker: "GSK", Batches: []string{"A-23"}, Qty: 50})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Reopen and confirm the stock survived the round trip to disk.
	s2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2.Read(func(reg *recall.Register) {
		if len(reg.Stock) != 1 || reg.Stock[0].Product != "Calpol" {
			t.Errorf("stock did not persist: %+v", reg.Stock)
		}
	})
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file must be owner-only (0600), got %v", info.Mode().Perm())
	}
}

// A quarantine log restored from backup must still verify end to end.
func TestWritePreservesQuarantineChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, _ := OpenStore(path)
	s.Write(func(reg *recall.Register) error {
		_, err := reg.AppendQuarantine(recall.QuarantineEntry{Action: recall.ActionQuarantine, Product: "Calpol", Batch: "A-23", Qty: 10, Supersedes: -1})
		return err
	})
	s2, _ := OpenStore(path)
	s2.Read(func(reg *recall.Register) {
		if reg.VerifyQuarantine() != -1 {
			t.Error("the chain should verify after a save/reload")
		}
	})
}
