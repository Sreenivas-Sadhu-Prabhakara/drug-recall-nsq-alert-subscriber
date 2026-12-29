package recall

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// quarantineVersion tags the canonical form that each entry is hashed under. It
// is stored on every entry and never changes for an entry once written. If a
// field is ever added to QuarantineEntry, new entries get a new version while
// old ones keep hashing under this one, so an old chain still verifies.
const quarantineVersion = "recall-quar-v1"

// QAction is what a quarantine-log entry records.
type QAction string

const (
	ActionQuarantine QAction = "quarantine" // stock pulled from sale in response to a recall
	ActionRelease    QAction = "release"    // stock returned to sale, with a reason
	ActionNote       QAction = "note"       // an observation recorded against the item, no status change
)

// ParseAction validates an action coming from a form.
func ParseAction(s string) (QAction, error) {
	switch QAction(strings.TrimSpace(s)) {
	case ActionQuarantine:
		return ActionQuarantine, nil
	case ActionRelease:
		return ActionRelease, nil
	case ActionNote:
		return ActionNote, nil
	default:
		return "", fmt.Errorf("%q is not a quarantine action", s)
	}
}

// QuarantineEntry is one line of the append-only quarantine register. The log is
// the pharmacy's evidence that it acted on a recall, so it is never edited and
// never deleted: a correction is a new entry that supersedes an earlier one by
// index, visibly. Recording time (RecordedAt) and the day the physical action
// happened (ActedOn) are separate fields, because they are different facts.
//
// Every entry carries a snapshot of what it concerns — the product, maker and
// batch, and the recall it answers — so that later editing the stock list or
// removing the list cannot rewrite what the log already said. The snapshot is
// inside the hashed content, so it cannot be relaxed afterwards to make a past
// deviation read clean.
type QuarantineEntry struct {
	Index      int     `json:"index"`
	RecordedAt string  `json:"recordedAt"` // RFC3339, set by the tool when the entry is written
	ActedOn    Date    `json:"actedOn"`    // the day the operator says the action happened
	Action     QAction `json:"action"`

	StockID string `json:"stockId"` // which stock item, for grouping; may be blank if the item was since removed
	Product string `json:"product"` // snapshot of the product name at the time
	Maker   string `json:"maker"`   // snapshot of the maker
	Batch   string `json:"batch"`   // the specific batch acted on
	Qty     int    `json:"qty"`     // units affected, whole units

	AlertSource Source `json:"alertSource"` // snapshot of the recall this answers
	AlertRef    string `json:"alertRef"`
	AlertReason string `json:"alertReason"`

	Operator   string `json:"operator"`
	Note       string `json:"note"`
	Supersedes int    `json:"supersedes"` // index of the entry this corrects, or -1

	Version  string `json:"version"`
	PrevHash string `json:"prevHash"`
	Hash     string `json:"hash"`
}

// canonicalContent is the deterministic bytes an entry is hashed over: its
// version, then its content fields in a fixed order, excluding PrevHash and
// Hash. PrevHash is folded in by hashEntry so the chain links; keeping it out of
// the canonical content means the version tag alone governs the field layout.
func (e QuarantineEntry) canonicalContent() []byte {
	payload := struct {
		Index       int
		RecordedAt  string
		ActedOn     string
		Action      QAction
		StockID     string
		Product     string
		Maker       string
		Batch       string
		Qty         int
		AlertSource Source
		AlertRef    string
		AlertReason string
		Operator    string
		Note        string
		Supersedes  int
	}{
		Index: e.Index, RecordedAt: e.RecordedAt, ActedOn: e.ActedOn.String(),
		Action: e.Action, StockID: e.StockID, Product: e.Product, Maker: e.Maker,
		Batch: e.Batch, Qty: e.Qty, AlertSource: e.AlertSource, AlertRef: e.AlertRef,
		AlertReason: e.AlertReason, Operator: e.Operator, Note: e.Note, Supersedes: e.Supersedes,
	}
	raw, _ := json.Marshal(payload)
	return append([]byte(e.Version+"\n"), raw...)
}

func hashEntry(prevHash string, e QuarantineEntry) string {
	h := sha256.New()
	h.Write([]byte(prevHash))
	h.Write([]byte{'\n'})
	h.Write(e.canonicalContent())
	return hex.EncodeToString(h.Sum(nil))
}

// AppendQuarantine writes a new entry to the log, computing its position, its
// recording time, its version and its place in the hash chain. It is the only
// way an entry is ever added; there is no update and no delete.
func (r *Register) AppendQuarantine(e QuarantineEntry) (QuarantineEntry, error) {
	if _, err := ParseAction(string(e.Action)); err != nil {
		return QuarantineEntry{}, err
	}
	e.Product = strings.TrimSpace(e.Product)
	e.Maker = strings.TrimSpace(e.Maker)
	e.Batch = strings.TrimSpace(e.Batch)
	e.Operator = strings.TrimSpace(e.Operator)
	e.Note = strings.TrimSpace(e.Note)
	if e.Product == "" {
		return QuarantineEntry{}, fmt.Errorf("record which product this concerns")
	}
	if e.Qty < 0 {
		return QuarantineEntry{}, fmt.Errorf("a quantity cannot be negative")
	}
	if e.Supersedes < 0 {
		e.Supersedes = -1
	} else {
		if e.Supersedes >= len(r.Quarantine) {
			return QuarantineEntry{}, fmt.Errorf("there is no entry %d to correct", e.Supersedes)
		}
	}
	// A fresh release of fewer units than are quarantined would flip the whole
	// batch to "released" and read as back on sale, hiding the rest (the status
	// of a batch is its latest entry). Refuse it: release the whole quantity, or
	// record the units that stay quarantined as a new quarantine entry. A
	// correction (Supersedes set) is how a mistake is fixed, so it is exempt; an
	// untracked quantity (0) keeps the plain status-only flow.
	if e.Action == ActionRelease && e.Qty > 0 && e.Supersedes < 0 {
		key := stateKey(e)
		for _, st := range r.QuarantineState() {
			if keyOf(st.StockID, st.Product, st.Maker, st.Batch) == key &&
				st.Status == ActionQuarantine && st.Qty > e.Qty {
				return QuarantineEntry{}, fmt.Errorf(
					"batch %q has %d unit(s) in quarantine; releasing only %d would read the whole batch as back on sale — release all %d, or first record the %d that stay quarantined",
					e.Batch, st.Qty, e.Qty, st.Qty, st.Qty-e.Qty)
			}
		}
	}
	e.Index = len(r.Quarantine)
	e.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	e.Version = quarantineVersion
	prev := ""
	if n := len(r.Quarantine); n > 0 {
		prev = r.Quarantine[n-1].Hash
	}
	e.PrevHash = prev
	e.Hash = hashEntry(prev, e)
	r.Quarantine = append(r.Quarantine, e)
	return e, nil
}

// VerifyQuarantine re-walks the chain and returns the index of the first entry
// whose stored hash does not match a recomputation, or -1 if the whole chain is
// intact. A tampered or re-ordered entry is caught here and named.
func (r *Register) VerifyQuarantine() int {
	prev := ""
	for i, e := range r.Quarantine {
		if e.PrevHash != prev || e.Hash != hashEntry(prev, e) {
			return i
		}
		prev = e.Hash
	}
	return -1
}

// QStatus is the derived current state of one stock item + batch.
type QStatus struct {
	StockID   string  `json:"stockId"`
	Product   string  `json:"product"`
	Maker     string  `json:"maker"`
	Batch     string  `json:"batch"`
	Status    QAction `json:"status"` // quarantine, release, or note (last effective action)
	Qty       int     `json:"qty"`    // units stated by that last action
	AsOf      Date    `json:"asOf"`   // the ActedOn date of that action
	AlertRef  string  `json:"alertRef"`
	EntryIdx  int     `json:"entryIdx"`  // the entry that set this state
	Corrected bool    `json:"corrected"` // true if an earlier entry for this key was superseded
}

// QuarantineState derives the current status of every item+batch by replaying
// the log. It is never a stored running value. The replay first collects which
// entries have been superseded, then applies the survivors in index order, so a
// correction appended late gives exactly the state it would have given in
// order. The key is the stock id (or product when the id is blank) together with
// the batch, folded, so "A-23" and "A 23" are one shelf of stock.
func (r *Register) QuarantineState() []QStatus {
	voided := map[int]bool{}
	corrected := map[string]bool{}
	for _, e := range r.Quarantine {
		if e.Supersedes >= 0 && e.Supersedes < len(r.Quarantine) {
			voided[e.Supersedes] = true
		}
	}

	survivors := make([]QuarantineEntry, 0, len(r.Quarantine))
	for _, e := range r.Quarantine {
		if voided[e.Index] {
			corrected[stateKey(e)] = true
			continue
		}
		survivors = append(survivors, e)
	}
	sort.SliceStable(survivors, func(i, j int) bool { return survivors[i].Index < survivors[j].Index })

	latest := map[string]QStatus{}
	order := []string{}
	for _, e := range survivors {
		if e.Action == ActionNote {
			continue
		}
		key := stateKey(e)
		if _, seen := latest[key]; !seen {
			order = append(order, key)
		}
		latest[key] = QStatus{
			StockID: e.StockID, Product: e.Product, Maker: e.Maker, Batch: e.Batch,
			Status: e.Action, Qty: e.Qty, AsOf: e.ActedOn, AlertRef: e.AlertRef,
			EntryIdx: e.Index, Corrected: corrected[key],
		}
	}
	out := make([]QStatus, 0, len(order))
	for _, k := range order {
		st := latest[k]
		st.Corrected = corrected[k]
		out = append(out, st)
	}
	return out
}

// QuarantinedUnits is the total number of units currently held in quarantine,
// derived from the replayed state. A release returns its units to sale and so
// contributes nothing.
func (r *Register) QuarantinedUnits() int {
	total := 0
	for _, st := range r.QuarantineState() {
		if st.Status == ActionQuarantine {
			total += st.Qty
		}
	}
	return total
}

func stateKey(e QuarantineEntry) string {
	return keyOf(e.StockID, e.Product, e.Maker, e.Batch)
}

// keyOf is the shared grouping key for a stock item + batch, so an entry and the
// derived status of the same shelf of stock key the same way.
func keyOf(stockID, product, maker, batch string) string {
	id := stockID
	if id == "" {
		id = "product:" + Norm(product) + "|" + Norm(maker)
	}
	return id + "||" + Norm(batch)
}
