package recall

import (
	"testing"
	"time"
)

func quarantineEntry(action QAction, batch string, qty, supersedes int) QuarantineEntry {
	return QuarantineEntry{
		ActedOn: NewDate(2025, time.May, 15), Action: action,
		StockID: "stk-0001", Product: "Calpol", Maker: "GlaxoSmithKline", Batch: batch, Qty: qty,
		AlertSource: SourceCDSCOCentral, AlertRef: "NSQ central May 2025", AlertReason: "Assay",
		Operator: "pharmacist", Supersedes: supersedes,
	}
}

func TestAppendBuildsVerifiableChain(t *testing.T) {
	r := New()
	if _, err := r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendQuarantine(quarantineEntry(ActionQuarantine, "B-19", 10, -1)); err != nil {
		t.Fatal(err)
	}
	if broken := r.VerifyQuarantine(); broken != -1 {
		t.Fatalf("a freshly built chain must verify, broke at %d", broken)
	}
	if r.Quarantine[0].PrevHash != "" || r.Quarantine[1].PrevHash != r.Quarantine[0].Hash {
		t.Error("the chain is not linked")
	}
	if r.Quarantine[0].Version != quarantineVersion {
		t.Error("entries must carry the canonical-form version tag")
	}
}

// Trap 5: "tamper-evident" is only claimed because this test proves a mutated
// serialised entry is caught and its index named.
func TestVerifyCatchesMutation(t *testing.T) {
	r := New()
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1))
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "B-19", 10, -1))
	// Someone edits the stored log to reduce the quantity pulled.
	r.Quarantine[0].Qty = 1
	if broken := r.VerifyQuarantine(); broken != 0 {
		t.Fatalf("mutation of entry 0 should be caught at index 0, got %d", broken)
	}
}

func TestReleaseChangesDerivedStatusNotHistory(t *testing.T) {
	r := New()
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1))
	rel := quarantineEntry(ActionRelease, "A-23", 40, -1)
	rel.Note = "manufacturer confirmed false alarm"
	r.AppendQuarantine(rel)
	if len(r.Quarantine) != 2 {
		t.Fatalf("a release is a new entry, not an edit; want 2 entries, got %d", len(r.Quarantine))
	}
	state := r.QuarantineState()
	if len(state) != 1 || state[0].Status != ActionRelease {
		t.Fatalf("derived status should be release, got %+v", state)
	}
	if r.QuarantinedUnits() != 0 {
		t.Errorf("released units should not count as quarantined; got %d", r.QuarantinedUnits())
	}
}

// Trap 16: a correction appended late must give the same state as one in order.
func TestReplayOrderIndependentForCorrections(t *testing.T) {
	// Register A: quarantine, then correct it (supersede index 0) with new qty.
	a := New()
	a.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1))
	corrA := quarantineEntry(ActionQuarantine, "A-23", 25, 0) // corrects entry 0
	a.AppendQuarantine(corrA)

	// Register B: same two facts, but we also interleave an unrelated entry
	// before the correction, so the correction lands "late".
	b := New()
	b.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1)) // index 0
	b.AppendQuarantine(quarantineEntry(ActionQuarantine, "B-19", 5, -1))  // index 1, unrelated
	corrB := quarantineEntry(ActionQuarantine, "A-23", 25, 0)             // corrects index 0, appended later
	b.AppendQuarantine(corrB)

	findA := findStatus(a.QuarantineState(), "A-23")
	findB := findStatus(b.QuarantineState(), "A-23")
	if findA == nil || findB == nil {
		t.Fatal("expected an A-23 status in both registers")
	}
	if findA.Qty != 25 || findB.Qty != 25 {
		t.Errorf("the corrected qty should be 25 regardless of order; A=%d B=%d", findA.Qty, findB.Qty)
	}
	if !findA.Corrected || !findB.Corrected {
		t.Error("a corrected status should be marked corrected in both")
	}
}

func TestQuarantinedUnitsTotals(t *testing.T) {
	r := New()
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 40, -1))
	r.AppendQuarantine(quarantineEntry(ActionQuarantine, "B-19", 10, -1))
	if got := r.QuarantinedUnits(); got != 50 {
		t.Errorf("40 + 10 = 50 units quarantined, got %d", got)
	}
}

func TestAppendRejectsBadSupersedesAndMissingProduct(t *testing.T) {
	r := New()
	if _, err := r.AppendQuarantine(quarantineEntry(ActionQuarantine, "A-23", 1, 5)); err == nil {
		t.Error("superseding a non-existent entry should fail")
	}
	bad := quarantineEntry(ActionQuarantine, "A-23", 1, -1)
	bad.Product = ""
	if _, err := r.AppendQuarantine(bad); err == nil {
		t.Error("an entry with no product should fail")
	}
}

func findStatus(states []QStatus, batch string) *QStatus {
	for i := range states {
		if Norm(states[i].Batch) == Norm(batch) {
			return &states[i]
		}
	}
	return nil
}
