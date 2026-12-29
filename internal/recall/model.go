package recall

import (
	"fmt"
	"sort"
	"strings"
)

// Source names where a recall or NSQ entry came from. The wording the
// regulators use differs, so the tool keeps the source on every entry and shows
// it beside every match: "a central CDSCO lab declared this NSQ" is a different
// fact from "a state lab did" or "the FDA-PH recalled it".
type Source string

const (
	SourceCDSCOCentral  Source = "cdsco-central"  // CDSCO monthly NSQ, central laboratories
	SourceCDSCOState    Source = "cdsco-state"    // CDSCO monthly NSQ, state laboratories
	SourceCDSCOSpurious Source = "cdsco-spurious" // CDSCO spurious / adulterated list
	SourceFDAPH         Source = "fda-ph"         // FDA Philippines recall advisory
	SourceOther         Source = "other"
)

// SourceLabel is the human name shown in the interface.
func (s Source) Label() string {
	switch s {
	case SourceCDSCOCentral:
		return "CDSCO NSQ — central lab (India)"
	case SourceCDSCOState:
		return "CDSCO NSQ — state lab (India)"
	case SourceCDSCOSpurious:
		return "CDSCO spurious / adulterated (India)"
	case SourceFDAPH:
		return "FDA recall advisory (Philippines)"
	default:
		return "Other source"
	}
}

// AllSources is the fixed set, for the import form.
func AllSources() []Source {
	return []Source{SourceCDSCOCentral, SourceCDSCOState, SourceCDSCOSpurious, SourceFDAPH, SourceOther}
}

// ParseSource validates a source code coming from a form. An unknown value is
// rejected rather than stored, so a mistyped or blank option cannot become a
// silent "other".
func ParseSource(s string) (Source, error) {
	switch Source(strings.TrimSpace(s)) {
	case SourceCDSCOCentral:
		return SourceCDSCOCentral, nil
	case SourceCDSCOState:
		return SourceCDSCOState, nil
	case SourceCDSCOSpurious:
		return SourceCDSCOSpurious, nil
	case SourceFDAPH:
		return SourceFDAPH, nil
	case SourceOther:
		return SourceOther, nil
	default:
		return "", fmt.Errorf("%q is not one of the recall sources this tool knows", s)
	}
}

// StockItem is one medicine the pharmacy carries. Product is the brand or trade
// name on the pack; Molecule is the generic / INN; Maker is who makes or markets
// it; Batches are the batch or lot numbers currently on the shelf. All but the
// product are optional, but the more that is recorded the more certain a match
// can be: without a batch number the tool can only say "a batch of this was
// recalled, check yours", never "this exact stock is recalled".
type StockItem struct {
	ID       string   `json:"id"`
	Product  string   `json:"product"`
	Molecule string   `json:"molecule"`
	Maker    string   `json:"maker"`
	Batches  []string `json:"batches"`
	Qty      int      `json:"qty"` // units on hand, 0 means not tracked
	Note     string   `json:"note"`
}

// Alert is one row of a recall or NSQ list. The fields mirror what the CDSCO
// monthly lists actually print — product/drug name, batch number, the maker and
// the reason the batch failed — plus the day the list was issued. Not every row
// carries every field; the tool matches on what is present.
type Alert struct {
	Product   string `json:"product"`
	Molecule  string `json:"molecule"`
	Maker     string `json:"maker"`
	Batch     string `json:"batch"`
	Reason    string `json:"reason"`
	Published Date   `json:"published"`
}

// RecallList is one imported list, kept whole so the operator can see exactly
// what the tool is checking against and remove a list that was imported wrong.
// Supersedes names an earlier list this one revises: CDSCO reissues a month's
// list, and the superseded one must drop out of matching while staying visible.
type RecallList struct {
	ID         string  `json:"id"`
	Source     Source  `json:"source"`
	Reference  string  `json:"reference"` // the operator's label, e.g. "NSQ central May 2025"
	Issued     Date    `json:"issued"`
	ImportedAt string  `json:"importedAt"` // RFC3339, when it was imported
	Supersedes string  `json:"supersedes"` // ID of the list this one replaces, or ""
	Entries    []Alert `json:"entries"`
}

// Register is the whole saved state: what is stocked, the lists imported, the
// append-only quarantine log and the editable parameters. It is the one thing
// written to disk.
type Register struct {
	Stock      []StockItem       `json:"stock"`
	Lists      []RecallList      `json:"lists"`
	Quarantine []QuarantineEntry `json:"quarantine"`
	Params     Params            `json:"params"`
}

// New starts an empty register with the default parameters.
func New() *Register {
	return &Register{
		Stock:      []StockItem{},
		Lists:      []RecallList{},
		Quarantine: []QuarantineEntry{},
		Params:     DefaultParams(),
	}
}

// Normalise fixes anything a hand-edited or imported file might be missing:
// nil slices become empty, parameters below their floor are reset, and the
// quarantine log is left exactly as stored because its order is its meaning.
func (r *Register) Normalise() {
	if r.Stock == nil {
		r.Stock = []StockItem{}
	}
	if r.Lists == nil {
		r.Lists = []RecallList{}
	}
	if r.Quarantine == nil {
		r.Quarantine = []QuarantineEntry{}
	}
	r.Params = r.Params.OrDefault()
	for i := range r.Stock {
		if r.Stock[i].Batches == nil {
			r.Stock[i].Batches = []string{}
		}
	}
	for i := range r.Lists {
		if r.Lists[i].Entries == nil {
			r.Lists[i].Entries = []Alert{}
		}
	}
}

// supersededIDs returns the set of list IDs that some other list replaces.
func (r *Register) supersededIDs() map[string]string {
	by := map[string]string{}
	for _, l := range r.Lists {
		if l.Supersedes != "" {
			by[l.Supersedes] = l.ID
		}
	}
	return by
}

// ActiveLists are the lists that matching runs against: every imported list
// except those a later list supersedes.
func (r *Register) ActiveLists() []RecallList {
	superseded := r.supersededIDs()
	out := []RecallList{}
	for _, l := range r.Lists {
		if _, gone := superseded[l.ID]; !gone {
			out = append(out, l)
		}
	}
	return out
}

// PutStock adds or updates a stock item. An item with an existing ID replaces
// it; one without gets a fresh ID. Stock is ordinary editable master data — it
// is what you hold today — so unlike the quarantine log it may be changed; the
// snapshot stored inside each quarantine entry is what protects past records
// from an edit here (see quarantine.go).
func (r *Register) PutStock(item StockItem) (StockItem, error) {
	item.Product = strings.TrimSpace(item.Product)
	item.Molecule = strings.TrimSpace(item.Molecule)
	item.Maker = strings.TrimSpace(item.Maker)
	item.Note = strings.TrimSpace(item.Note)
	if item.Product == "" && item.Molecule == "" {
		return StockItem{}, fmt.Errorf("a stock item needs at least a brand or a molecule name")
	}
	if item.Qty < 0 {
		return StockItem{}, fmt.Errorf("a quantity cannot be negative")
	}
	item.Batches = cleanBatches(item.Batches)
	if item.ID == "" {
		used := make(map[string]bool, len(r.Stock))
		for _, s := range r.Stock {
			used[s.ID] = true
		}
		item.ID = freshID("stk", used)
		r.Stock = append(r.Stock, item)
		return item, nil
	}
	for i := range r.Stock {
		if r.Stock[i].ID == item.ID {
			r.Stock[i] = item
			return item, nil
		}
	}
	// An ID that is not here is treated as a new item rather than an error, so
	// an import that carries its own IDs just works.
	r.Stock = append(r.Stock, item)
	return item, nil
}

// RemoveStock deletes a stock item. The quarantine log keeps its own snapshot,
// so removing stock never rewrites what the log already recorded.
func (r *Register) RemoveStock(id string) bool {
	for i := range r.Stock {
		if r.Stock[i].ID == id {
			r.Stock = append(r.Stock[:i], r.Stock[i+1:]...)
			return true
		}
	}
	return false
}

// FindStock returns the stock item with the given ID.
func (r *Register) FindStock(id string) (StockItem, bool) {
	for _, s := range r.Stock {
		if s.ID == id {
			return s, true
		}
	}
	return StockItem{}, false
}

// AddList stores an imported list and returns it with its assigned ID.
func (r *Register) AddList(l RecallList) (RecallList, error) {
	if _, err := ParseSource(string(l.Source)); err != nil {
		return RecallList{}, err
	}
	l.Reference = strings.TrimSpace(l.Reference)
	if l.Reference == "" {
		return RecallList{}, fmt.Errorf("give the list a reference so you can tell it apart from the others (e.g. \"NSQ central May 2025\")")
	}
	if len(l.Entries) == 0 {
		return RecallList{}, fmt.Errorf("that list has no readable rows")
	}
	if l.Supersedes != "" {
		found := false
		for _, e := range r.Lists {
			if e.ID == l.Supersedes {
				found = true
				break
			}
		}
		if !found {
			return RecallList{}, fmt.Errorf("the list it is said to replace is not here")
		}
	}
	if l.ID == "" {
		used := make(map[string]bool, len(r.Lists))
		for _, e := range r.Lists {
			used[e.ID] = true
		}
		l.ID = freshID("lst", used)
	}
	r.Lists = append(r.Lists, l)
	return l, nil
}

// RemoveList deletes an imported list. A list that others supersede can still
// be removed; the ones it replaced simply become active again, which is the
// honest result of undoing a bad import.
func (r *Register) RemoveList(id string) bool {
	for i := range r.Lists {
		if r.Lists[i].ID == id {
			r.Lists = append(r.Lists[:i], r.Lists[i+1:]...)
			// Any list that claimed to supersede this one now points at
			// nothing; clear the dangling link so it does not look broken.
			for j := range r.Lists {
				if r.Lists[j].Supersedes == id {
					r.Lists[j].Supersedes = ""
				}
			}
			return true
		}
	}
	return false
}

func cleanBatches(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, b := range in {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		key := Norm(b)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, b)
	}
	return out
}

// freshID makes a short, human-sortable id that no current item uses. It counts
// up from 1 and skips ids already taken, so removing an item and adding another
// never hands out a second copy of a live id — a reused id would let the wrong
// item be edited, removed, or named in the quarantine log.
func freshID(prefix string, used map[string]bool) string {
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s-%04d", prefix, n)
		if !used[id] {
			return id
		}
	}
}

// sortMatchesWorstFirst is defined here so both the engine and its tests share
// one ordering.
func sortMatchesWorstFirst(ms []Match) {
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].rank() != ms[j].rank() {
			return ms[i].rank() > ms[j].rank()
		}
		if ms[i].Product != ms[j].Product {
			return ms[i].Product < ms[j].Product
		}
		return ms[i].ListRef < ms[j].ListRef
	})
}
