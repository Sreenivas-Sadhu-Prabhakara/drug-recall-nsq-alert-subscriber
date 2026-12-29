package recall

import "testing"

// A removed item's id must never be handed to a later item. Reusing it would put
// two different medicines under one id, so FindStock (used to snapshot the
// quarantine entry) and RemoveStock would act on the wrong one — naming the
// wrong drug in the recall evidence, or deleting the wrong stock.
func TestStockIDsStayUniqueAfterRemoval(t *testing.T) {
	r := New()
	a, _ := r.PutStock(StockItem{Product: "Alpha"})
	_, _ = r.PutStock(StockItem{Product: "Beta"})
	c, _ := r.PutStock(StockItem{Product: "Gamma"})
	r.RemoveStock(a.ID) // free the first id
	d, err := r.PutStock(StockItem{Product: "Delta"})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == c.ID {
		t.Fatalf("the new item reused a live id %q", d.ID)
	}
	seen := map[string]int{}
	for _, s := range r.Stock {
		seen[s.ID]++
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("id %q is shared by %d items", id, n)
		}
	}
	// The id must resolve to the item it was actually given to.
	got, ok := r.FindStock(d.ID)
	if !ok || got.Product != "Delta" {
		t.Errorf("FindStock(%q) = %q, want Delta", d.ID, got.Product)
	}
}

func TestListIDsStayUniqueAfterRemoval(t *testing.T) {
	r := New()
	one := RecallList{Source: SourceCDSCOCentral, Reference: "L1", Entries: []Alert{{Product: "X"}}}
	l1, _ := r.AddList(one)
	l2, _ := r.AddList(RecallList{Source: SourceCDSCOCentral, Reference: "L2", Entries: []Alert{{Product: "Y"}}})
	l3, _ := r.AddList(RecallList{Source: SourceCDSCOCentral, Reference: "L3", Entries: []Alert{{Product: "Z"}}})
	r.RemoveList(l1.ID)
	l4, err := r.AddList(RecallList{Source: SourceCDSCOCentral, Reference: "L4", Entries: []Alert{{Product: "W"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{l2.ID, l3.ID} {
		if l4.ID == other {
			t.Fatalf("the new list reused a live id %q", l4.ID)
		}
	}
}
