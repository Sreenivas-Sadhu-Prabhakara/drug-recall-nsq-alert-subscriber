package recall

import "fmt"

// Level is how strongly a recall entry is tied to a pharmacy's own stock.
type Level string

const (
	// LevelBatch: a batch number on your shelf is named by the list, and the
	// product or maker agrees. This is your stock. Pull it.
	LevelBatch Level = "batch"
	// LevelProduct: the list names a product you stock from the same maker, but
	// its batch is not among the ones you recorded (or you recorded none). A
	// batch of what you sell was recalled — you must check your own batch
	// numbers against the list before you can say you are clear.
	LevelProduct Level = "product"
	// LevelWatch: a weaker tie — the same molecule from a different maker, a
	// look-alike spelling, or a batch number that collides across makers.
	// Usually not your stock, but shown so you confirm rather than assume.
	LevelWatch Level = "watch"
)

// Match is one recall entry tied to one stock item, with the reasons it was
// tied and how certain the tie is. The interface never shows a bare verdict:
// every match carries Why, the exact alert it came from and the list it was on.
type Match struct {
	StockID   string   `json:"stockId"`
	Product   string   `json:"product"`  // the stock item's product, as recorded
	Molecule  string   `json:"molecule"` // the stock item's molecule
	Maker     string   `json:"maker"`
	Level     Level    `json:"level"`
	Why       []string `json:"why"`       // which fields matched, in words
	Lookalike bool     `json:"lookalike"` // true when the tie is a possible confusion, not a confirmed one
	Caution   string   `json:"caution"`   // what the operator must do or check; never blank for batch/product

	Alert   Alert  `json:"alert"`   // the exact recall row
	Source  Source `json:"source"`  // where that row came from
	ListRef string `json:"listRef"` // the list's reference label
}

func (m Match) rank() int {
	switch m.Level {
	case LevelBatch:
		return 3
	case LevelProduct:
		return 2
	default:
		return 1
	}
}

// Matches runs every active (non-superseded) list against every stock item and
// returns the ties, worst first. A stock item and an alert produce at most one
// match — the strongest tie found between them — so the worklist is one row per
// real concern, not a pile of duplicates.
func (r *Register) Matches() []Match {
	out := []Match{}
	for _, list := range r.ActiveLists() {
		for _, a := range list.Entries {
			for _, s := range r.Stock {
				if m, ok := matchOne(s, a); ok {
					m.Source = list.Source
					m.ListRef = list.Reference
					out = append(out, m)
				}
			}
		}
	}
	sortMatchesWorstFirst(out)
	return out
}

// matchOne decides the tie between one stock item and one alert. The order of
// the tests is the order of certainty: a confirmed batch hit wins over a
// product hit, which wins over a molecule-only or look-alike watch. The first
// branch that fires is the result, so a weaker tie never masks a stronger one.
func matchOne(s StockItem, a Alert) (Match, bool) {
	m := Match{
		StockID:  s.ID,
		Product:  s.Product,
		Molecule: s.Molecule,
		Maker:    s.Maker,
		Alert:    a,
	}

	makerHit := Same(s.Maker, a.Maker)
	// The list's product name can carry the brand, the molecule, or both; test
	// the stock item's brand and molecule against it either way round.
	brandHit := Same(s.Product, a.Product)
	moleculeHit := Same(s.Molecule, a.Molecule) ||
		Same(s.Molecule, a.Product) ||
		Same(s.Product, a.Molecule)
	batchHit := batchMatch(s.Batches, a.Batch)

	switch {
	case batchHit && (makerHit || brandHit):
		m.Level = LevelBatch
		m.Why = append(m.Why, fmt.Sprintf("batch %q is named by this list", a.Batch))
		addProductWhy(&m, makerHit, brandHit, moleculeHit)
		m.Caution = "This is your stock. Quarantine this batch now; do not dispense it."
		return m, true

	case batchHit:
		// The batch number matches but neither maker nor brand does. Batch
		// numbers are reused across makers, so this is a possible confusion,
		// never a confirmed hit — but it is shown, loudly, not dropped.
		m.Level = LevelWatch
		m.Lookalike = true
		m.Why = append(m.Why, fmt.Sprintf("batch %q matches, but the maker/brand do not", a.Batch))
		m.Caution = "A batch number matches but the manufacturer and brand differ. Batch numbers repeat across makers — confirm whether this is really your product before acting."
		return m, true

	case makerHit && (brandHit || moleculeHit):
		m.Level = LevelProduct
		addProductWhy(&m, makerHit, brandHit, moleculeHit)
		if a.Batch != "" {
			if len(s.Batches) == 0 {
				m.Caution = fmt.Sprintf("A product you stock was recalled (batch %q). You have recorded no batch numbers, so the tool cannot tell whether you hold it — check your shelf against the batch on the list.", a.Batch)
			} else {
				m.Caution = fmt.Sprintf("A product you stock was recalled, but batch %q is not among the batches you recorded. Confirm you do not hold that batch — a batch you simply have not entered would still be missed.", a.Batch)
			}
		} else {
			m.Caution = "A product you stock was named, but the list gives no batch number. Treat the whole product as suspect until you can confirm which batches are affected."
		}
		return m, true

	case brandHit && !makerHit:
		m.Level = LevelWatch
		m.Lookalike = true
		m.Why = append(m.Why, "same brand name, different maker")
		m.Caution = "The brand name matches but the manufacturer differs. Confirm whether this is the same product before acting."
		return m, true

	case moleculeHit:
		m.Level = LevelWatch
		m.Why = append(m.Why, "same molecule, different brand/maker")
		m.Caution = "Same molecule, a different brand or maker. Usually not your stock, but a list that names only the molecule would affect you too — confirm."
		return m, true
	}

	// No firm or molecule tie. Offer a look-alike only, so a mis-spelling does
	// not quietly read as "not recalled".
	if Near(s.Product, a.Product) || Near(s.Molecule, a.Molecule) || Near(s.Molecule, a.Product) {
		m.Level = LevelWatch
		m.Lookalike = true
		m.Why = append(m.Why, "a name on the list looks like one you stock (possible spelling difference)")
		m.Caution = "A name on the list is spelled almost like one you stock. Check it is not the same thing written differently."
		return m, true
	}
	return Match{}, false
}

func addProductWhy(m *Match, makerHit, brandHit, moleculeHit bool) {
	if brandHit {
		m.Why = append(m.Why, "brand matches")
	}
	if moleculeHit {
		m.Why = append(m.Why, "molecule matches")
	}
	if makerHit {
		m.Why = append(m.Why, "maker matches")
	}
}

// batchMatch reports whether any recorded batch equals the alert's batch under
// the normal name folding, so "A-23" on the carton matches "A 23" on the list.
func batchMatch(have []string, want string) bool {
	nw := Norm(want)
	if nw == "" {
		return false
	}
	for _, b := range have {
		if Norm(b) == nw {
			return true
		}
	}
	return false
}

// Coverage describes what the match result was computed against, so the "no
// matches" state can be read honestly. A clean worklist means "nothing you
// stock appears in the lists you have imported" — never "your stock is safe".
type Coverage struct {
	StockItems  int    `json:"stockItems"`
	ActiveLists int    `json:"activeLists"`
	TotalLists  int    `json:"totalLists"`
	Entries     int    `json:"entries"`  // alert rows across active lists
	Earliest    Date   `json:"earliest"` // oldest issue date among active lists
	Latest      Date   `json:"latest"`   // newest issue date among active lists
	Stale       bool   `json:"stale"`    // newest list older than StaleDays
	StaleDays   int    `json:"staleDays"`
	Message     string `json:"message"` // the honest one-line summary
}

// CoverageAt describes the match basis as of a given day.
func (r *Register) CoverageAt(asOf Date) Coverage {
	active := r.ActiveLists()
	c := Coverage{
		StockItems:  len(r.Stock),
		ActiveLists: len(active),
		TotalLists:  len(r.Lists),
		StaleDays:   r.Params.OrDefault().StaleDays,
	}
	for _, l := range active {
		c.Entries += len(l.Entries)
		if l.Issued.Zero() {
			continue
		}
		if c.Earliest.Zero() || l.Issued.Before(c.Earliest) {
			c.Earliest = l.Issued
		}
		if c.Latest.Zero() || c.Latest.Before(l.Issued) {
			c.Latest = l.Issued
		}
	}
	if !c.Latest.Zero() && c.Latest.DaysSince(asOf) > c.StaleDays {
		c.Stale = true
	}
	c.Message = coverageMessage(c)
	return c
}

func coverageMessage(c Coverage) string {
	switch {
	case c.ActiveLists == 0:
		return "No recall lists are imported, so the tool has nothing to check your stock against. Import the CDSCO NSQ lists and any FDA-PH advisory first."
	case c.StockItems == 0:
		return "No stock is recorded, so nothing can be matched. Add the medicines you carry under \"Your stock\"."
	default:
		span := "of unknown dates"
		if !c.Earliest.Zero() {
			span = "issued " + c.Earliest.String() + " to " + c.Latest.String()
		}
		return fmt.Sprintf("Checked %d stock item(s) against %d active list(s) (%d rows, %s). A clean result means none of your stock is named in these lists — not that your stock is safe. A recall in a list you have not imported, or a medicine named differently from how you recorded it, would not appear here.", c.StockItems, c.ActiveLists, c.Entries, span)
	}
}
