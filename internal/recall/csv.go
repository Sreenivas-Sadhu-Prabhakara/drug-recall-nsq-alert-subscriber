package recall

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
)

// The CSV layouts here are THIS TOOL'S OWN working layouts, not a published
// government format. A CDSCO NSQ PDF or an FDA-PH advisory has no machine
// format you can download; the operator copies its rows into a spreadsheet with
// these column headings and imports that. The headings are matched leniently —
// "Product/Drug Name", "Name of Product" and "product" all map to the product
// column — because CDSCO itself changes them between months. Always check an
// import against the original list; a column that did not map is reported, never
// guessed.

// headerAliases maps a normalised column heading to the field it fills.
var headerAliases = map[string]string{
	"product": "product", "drugname": "product", "productdrugname": "product",
	"nameofproduct": "product", "brand": "product", "brandname": "product",
	"molecule": "molecule", "generic": "molecule", "genericname": "molecule", "composition": "molecule",
	"maker": "maker", "manufacturer": "maker", "manufacturedby": "maker", "marketedby": "maker", "company": "maker",
	"batch": "batch", "batchno": "batch", "batchnumber": "batch", "lot": "batch", "lotno": "batch", "batchlot": "batch",
	"reason": "reason", "nsqresult": "reason", "result": "reason", "defect": "reason", "recallreason": "reason",
	"published": "published", "issued": "published", "date": "published", "alertdate": "published",
	// stock-only columns
	"batches": "batches", "qty": "qty", "quantity": "qty", "unitsonhand": "qty", "note": "note", "notes": "note",
}

func headerIndex(header []string) map[string]int {
	idx := map[string]int{}
	for i, h := range header {
		key := Norm(h)
		if field, ok := headerAliases[key]; ok {
			if _, already := idx[field]; !already {
				idx[field] = i
			}
		}
	}
	return idx
}

func cell(row []string, idx map[string]int, field string) string {
	if i, ok := idx[field]; ok && i < len(row) {
		return strings.TrimSpace(row[i])
	}
	return ""
}

// ReadAlertCSV parses the rows of one recall/NSQ list. It returns the alerts and
// a list of warnings — rows it skipped and columns it could not place — so a
// half-understood file is never imported silently.
func ReadAlertCSV(r io.Reader) ([]Alert, []string, error) {
	rows, header, err := readRows(r)
	if err != nil {
		return nil, nil, err
	}
	idx := headerIndex(header)
	warnings := unmappedColumns(header, idx)
	if _, ok := idx["product"]; !ok {
		return nil, nil, fmt.Errorf("the file has no product or drug-name column; its headings are: %s", strings.Join(header, ", "))
	}

	out := []Alert{}
	for n, row := range rows {
		if len(row) > len(header) {
			warnings = append(warnings, raggedRowWarning(n, len(row), len(header)))
		}
		a := Alert{
			Product:  cell(row, idx, "product"),
			Molecule: cell(row, idx, "molecule"),
			Maker:    cell(row, idx, "maker"),
			Batch:    cell(row, idx, "batch"),
			Reason:   cell(row, idx, "reason"),
		}
		if pub := cell(row, idx, "published"); pub != "" {
			if d, err := ParseDate(pub); err == nil {
				a.Published = d
			} else {
				warnings = append(warnings, fmt.Sprintf("row %d: %v — left the published date blank", n+2, err))
			}
		}
		if a.Product == "" && a.Batch == "" {
			warnings = append(warnings, fmt.Sprintf("row %d: no product and no batch, skipped", n+2))
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, warnings, fmt.Errorf("no usable rows were found in that file")
	}
	return out, warnings, nil
}

// ReadStockCSV parses the pharmacy's stock list. Batch numbers come in one cell
// separated by semicolons, so a comma inside the file never splits a batch.
func ReadStockCSV(r io.Reader) ([]StockItem, []string, error) {
	rows, header, err := readRows(r)
	if err != nil {
		return nil, nil, err
	}
	idx := headerIndex(header)
	warnings := unmappedColumns(header, idx)
	if _, ok := idx["product"]; !ok {
		if _, ok := idx["molecule"]; !ok {
			return nil, nil, fmt.Errorf("the file has no product/brand or molecule column; its headings are: %s", strings.Join(header, ", "))
		}
	}
	out := []StockItem{}
	for n, row := range rows {
		if len(row) > len(header) {
			warnings = append(warnings, raggedRowWarning(n, len(row), len(header)))
		}
		it := StockItem{
			Product:  cell(row, idx, "product"),
			Molecule: cell(row, idx, "molecule"),
			Maker:    cell(row, idx, "maker"),
			Note:     cell(row, idx, "note"),
			Batches:  splitBatches(firstNonEmpty(cell(row, idx, "batches"), cell(row, idx, "batch"))),
		}
		if q := cell(row, idx, "qty"); q != "" {
			qty, err := ParseCount(q)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("row %d: %v — left the quantity at 0", n+2, err))
			} else {
				it.Qty = qty
			}
		}
		if it.Product == "" && it.Molecule == "" {
			warnings = append(warnings, fmt.Sprintf("row %d: no product and no molecule, skipped", n+2))
			continue
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return nil, warnings, fmt.Errorf("no usable rows were found in that file")
	}
	return out, warnings, nil
}

func readRows(r io.Reader) (rows [][]string, header []string, err error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1 // ragged rows are tolerated; missing cells read as blank
	reader.TrimLeadingSpace = true
	all, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("that file is not readable as CSV: %w", err)
	}
	// Skip blank leading lines, then take the first non-empty row as the header.
	for len(all) > 0 && rowBlank(all[0]) {
		all = all[1:]
	}
	if len(all) == 0 {
		return nil, nil, fmt.Errorf("the file is empty")
	}
	header = all[0]
	body := [][]string{}
	for _, row := range all[1:] {
		if !rowBlank(row) {
			body = append(body, row)
		}
	}
	return body, header, nil
}

func rowBlank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func unmappedColumns(header []string, idx map[string]int) []string {
	used := map[int]bool{}
	for _, i := range idx {
		used[i] = true
	}
	var unmapped []string
	for i, h := range header {
		if !used[i] && strings.TrimSpace(h) != "" {
			unmapped = append(unmapped, h)
		}
	}
	if len(unmapped) == 0 {
		return []string{}
	}
	return []string{"these columns were not recognised and were ignored: " + strings.Join(unmapped, ", ")}
}

// raggedRowWarning flags a data row with more cells than the heading row. The
// usual cause is a comma inside an unquoted value — a CDSCO "Manufactured By"
// cell often carries the factory address — which splits that value and shifts
// every later column, so the batch read for the row could be the wrong text and
// a recalled batch could silently read as clean. The import still goes ahead; the
// operator is told to check the row against the original list.
func raggedRowWarning(n, rowLen, headerLen int) string {
	return fmt.Sprintf("row %d has %d columns but the heading row has %d — a comma inside a value (for example a maker's address) was probably not quoted, so the columns may be shifted and the batch read wrongly; put quotes around that value and check this row against the original list", n+2, rowLen, headerLen)
}

func splitBatches(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '|' })
	out := []string{}
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// WriteStockCSV writes the stock list in the layout ReadStockCSV reads, so a
// round trip loses nothing. Batch numbers go in one semicolon-separated cell.
func WriteStockCSV(w io.Writer, items []StockItem) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"product", "molecule", "maker", "batches", "qty", "note"})
	for _, it := range items {
		_ = cw.Write([]string{it.Product, it.Molecule, it.Maker, strings.Join(it.Batches, "; "), fmt.Sprintf("%d", it.Qty), it.Note})
	}
	cw.Flush()
	return cw.Error()
}

// WriteQuarantineCSV exports the whole append-only log, with its hashes and a
// final line stating whether the chain verified, so a regulator or auditor has
// the evidence and can check it has not been altered.
func WriteQuarantineCSV(w io.Writer, reg *Register) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"index", "recordedAt", "actedOn", "action", "product", "maker", "batch", "qty", "alertSource", "alertRef", "alertReason", "operator", "note", "supersedes", "version", "prevHash", "hash"})
	for _, e := range reg.Quarantine {
		sup := ""
		if e.Supersedes >= 0 {
			sup = fmt.Sprintf("%d", e.Supersedes)
		}
		_ = cw.Write([]string{
			fmt.Sprintf("%d", e.Index), e.RecordedAt, e.ActedOn.String(), string(e.Action),
			e.Product, e.Maker, e.Batch, fmt.Sprintf("%d", e.Qty),
			string(e.AlertSource), e.AlertRef, e.AlertReason, e.Operator, e.Note, sup,
			e.Version, e.PrevHash, e.Hash,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	broken := reg.VerifyQuarantine()
	status := "chain intact: every entry verifies"
	if broken >= 0 {
		status = fmt.Sprintf("CHAIN BROKEN at entry %d: the log has been altered outside this tool", broken)
	}
	_, err := fmt.Fprintf(w, "# %s\n", status)
	return err
}

// Sources returns the set of sources present across active lists, sorted, for
// the coverage display.
func (r *Register) Sources() []Source {
	seen := map[Source]bool{}
	for _, l := range r.ActiveLists() {
		seen[l.Source] = true
	}
	out := make([]Source, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
