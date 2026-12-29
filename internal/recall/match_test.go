package recall

import (
	"strings"
	"testing"
	"time"
)

// buildRegister is a small fixture: one pharmacy's stock, no lists yet.
func stockedRegister() *Register {
	r := New()
	r.PutStock(StockItem{Product: "Calpol", Molecule: "Paracetamol", Maker: "GlaxoSmithKline", Batches: []string{"A-23", "B-19"}, Qty: 120})
	r.PutStock(StockItem{Product: "Amoxil", Molecule: "Amoxicillin", Maker: "Cipla", Qty: 40})
	return r
}

func addList(t *testing.T, r *Register, src Source, ref string, issued Date, supersedes string, entries ...Alert) RecallList {
	t.Helper()
	l, err := r.AddList(RecallList{Source: src, Reference: ref, Issued: issued, Supersedes: supersedes, Entries: entries})
	if err != nil {
		t.Fatalf("AddList(%q): %v", ref, err)
	}
	return l
}

// WAY 1: a clean worklist must never read as "your stock is safe".
func TestNoMatchIsNotAClearance(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOCentral, "NSQ central May 2025", NewDate(2025, time.May, 10), "",
		Alert{Product: "Metformin 500", Maker: "Some Other Pharma", Batch: "Z-99", Reason: "Dissolution"})
	if ms := r.Matches(); len(ms) != 0 {
		t.Fatalf("expected no match, got %d", len(ms))
	}
	cov := r.CoverageAt(NewDate(2025, time.May, 20))
	if !strings.Contains(cov.Message, "not that your stock is safe") {
		t.Errorf("coverage message must refuse to imply safety; got %q", cov.Message)
	}
	if cov.Entries != 1 || cov.StockItems != 2 {
		t.Errorf("coverage counts wrong: %+v", cov)
	}
}

func TestEmptyListsSaysNothingToCheckAgainst(t *testing.T) {
	r := stockedRegister()
	cov := r.CoverageAt(Today())
	if !strings.Contains(cov.Message, "nothing to check") {
		t.Errorf("with no lists the message must say there is nothing to check; got %q", cov.Message)
	}
}

// WAY 2: a confirmed batch hit despite spelling/punctuation/address differences.
func TestBatchMatchIsCriticalDespiteNameVariants(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOCentral, "NSQ central May 2025", NewDate(2025, time.May, 10), "",
		Alert{Product: "CALPOL (Para-cetamol)", Maker: "GlaxoSmithKline Pvt Ltd, Nashik", Batch: "A 23", Reason: "Assay"})
	ms := r.Matches()
	if len(ms) != 1 {
		t.Fatalf("expected 1 match, got %d: %+v", len(ms), ms)
	}
	if ms[0].Level != LevelBatch {
		t.Fatalf("expected batch-level match, got %q", ms[0].Level)
	}
	if ms[0].Lookalike {
		t.Error("a confirmed batch+maker hit is not a look-alike")
	}
	if !strings.Contains(strings.ToLower(ms[0].Caution), "quarantine") {
		t.Errorf("batch hit must tell the operator to quarantine; got %q", ms[0].Caution)
	}
}

// WAY 3: a batch number that collides across makers must not be a confirmed hit.
func TestBatchCollisionAcrossMakersIsWatchNotConfirmed(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOState, "NSQ state May 2025", NewDate(2025, time.May, 10), "",
		Alert{Product: "Zincovit", Maker: "Apex Labs", Batch: "A-23", Reason: "Label"}) // same batch string, unrelated product
	ms := r.Matches()
	if len(ms) != 1 {
		t.Fatalf("expected 1 watch match, got %d: %+v", len(ms), ms)
	}
	if ms[0].Level != LevelWatch || !ms[0].Lookalike {
		t.Errorf("a batch collision must be a look-alike watch, got level=%q lookalike=%v", ms[0].Level, ms[0].Lookalike)
	}
	if !strings.Contains(ms[0].Caution, "repeat across makers") {
		t.Errorf("caution must explain batch numbers repeat across makers; got %q", ms[0].Caution)
	}
}

// WAY 4 (part): product recalled, but the recalled batch is not one you recorded.
func TestProductMatchWhenBatchNotHeld(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOCentral, "NSQ central Jun 2025", NewDate(2025, time.June, 10), "",
		Alert{Product: "Calpol", Molecule: "Paracetamol", Maker: "GlaxoSmithKline", Batch: "C-77", Reason: "Assay"})
	ms := r.Matches()
	if len(ms) != 1 || ms[0].Level != LevelProduct {
		t.Fatalf("expected one product-level match, got %+v", ms)
	}
	if !strings.Contains(ms[0].Caution, "not among the batches you recorded") {
		t.Errorf("caution must flag that the recalled batch is not one recorded; got %q", ms[0].Caution)
	}
}

func TestProductMatchWhenNoBatchesRecorded(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOCentral, "NSQ Jun 2025", NewDate(2025, time.June, 10), "",
		Alert{Product: "Amoxil", Molecule: "Amoxicillin", Maker: "Cipla", Batch: "D-11", Reason: "Water"})
	ms := r.Matches()
	if len(ms) != 1 || ms[0].Level != LevelProduct {
		t.Fatalf("expected product match, got %+v", ms)
	}
	if !strings.Contains(ms[0].Caution, "no batch numbers") {
		t.Errorf("caution must say the pharmacy recorded no batches; got %q", ms[0].Caution)
	}
}

// WAY 5: molecule-only is a low watch, not an alarm — guards against fatigue.
func TestMoleculeOnlyMatchIsWatch(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOState, "NSQ state Jul 2025", NewDate(2025, time.July, 10), "",
		Alert{Product: "Dolo 650", Molecule: "Paracetamol", Maker: "Micro Labs", Batch: "E-01", Reason: "Assay"})
	ms := r.Matches()
	if len(ms) != 1 || ms[0].Level != LevelWatch {
		t.Fatalf("expected a molecule-only watch, got %+v", ms)
	}
	if ms[0].Lookalike {
		t.Error("a molecule match from a different maker is a watch, not a look-alike confusion")
	}
}

// WAY 2 (part): a spelling near-miss surfaces rather than disappearing.
func TestNearMissSurfacesAsLookalike(t *testing.T) {
	r := New()
	r.PutStock(StockItem{Product: "Amoxil", Molecule: "Amoxicillin", Maker: "Cipla"})
	addList(t, r, SourceCDSCOCentral, "NSQ", NewDate(2025, time.May, 1), "",
		Alert{Product: "Amoxycillin Cap", Molecule: "Amoxycillin", Maker: "Unknown Pharma", Batch: "Q-1"})
	ms := r.Matches()
	if len(ms) != 1 || !ms[0].Lookalike {
		t.Fatalf("a near-miss molecule spelling should surface as a look-alike, got %+v", ms)
	}
}

// WAY 6: a superseded list must drop out of matching but stay visible.
func TestSupersededListDropsOutOfMatching(t *testing.T) {
	r := stockedRegister()
	old := addList(t, r, SourceCDSCOCentral, "NSQ central May 2025 (first)", NewDate(2025, time.May, 10), "",
		Alert{Product: "Calpol", Maker: "GlaxoSmithKline", Batch: "A-23", Reason: "Assay"})
	// A revised list removes that batch (corrected) and names a different one.
	addList(t, r, SourceCDSCOCentral, "NSQ central May 2025 (revised)", NewDate(2025, time.May, 25), old.ID,
		Alert{Product: "Calpol", Maker: "GlaxoSmithKline", Batch: "B-19", Reason: "Assay"})

	if got := len(r.ActiveLists()); got != 1 {
		t.Fatalf("expected 1 active list after supersession, got %d", got)
	}
	ms := r.Matches()
	if len(ms) != 1 {
		t.Fatalf("expected 1 match from the revised list, got %+v", ms)
	}
	if ms[0].Alert.Batch != "B-19" {
		t.Errorf("match should come from the revised list (batch B-19), got %q", ms[0].Alert.Batch)
	}
	// The superseded list is still stored (visible), just inactive.
	if len(r.Lists) != 2 {
		t.Errorf("the superseded list must remain stored, found %d lists", len(r.Lists))
	}
}

func TestMatchesSortedWorstFirst(t *testing.T) {
	r := stockedRegister()
	addList(t, r, SourceCDSCOState, "NSQ", NewDate(2025, time.May, 1), "",
		Alert{Product: "Dolo", Molecule: "Paracetamol", Maker: "Micro", Batch: "E-01"}, // molecule watch
		Alert{Product: "Calpol", Maker: "GlaxoSmithKline", Batch: "A-23"},              // batch critical
		Alert{Product: "Amoxil", Molecule: "Amoxicillin", Maker: "Cipla", Batch: "X"},  // product
	)
	ms := r.Matches()
	if len(ms) != 3 {
		t.Fatalf("expected 3 matches, got %d", len(ms))
	}
	if ms[0].Level != LevelBatch || ms[1].Level != LevelProduct || ms[2].Level != LevelWatch {
		t.Errorf("matches not ordered worst-first: %q %q %q", ms[0].Level, ms[1].Level, ms[2].Level)
	}
}
