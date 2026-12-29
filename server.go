package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/drug-recall-nsq-alert-subscriber/internal/recall"
)

// maxBodyBytes caps every request body. A recall list of a few thousand rows is
// well inside this.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no outbound request of any
// kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/stock.csv", s.handleExportStock)
	s.mux.HandleFunc("GET /api/quarantine.csv", s.handleExportQuarantine)
	s.mux.HandleFunc("GET /api/register.json", s.handleExportRegister)

	s.mux.HandleFunc("PUT /api/stock", s.handlePutStock)
	s.mux.HandleFunc("DELETE /api/stock", s.handleDeleteStock)
	s.mux.HandleFunc("POST /api/stock.csv", s.handleImportStock)

	s.mux.HandleFunc("POST /api/list", s.handleImportList)
	s.mux.HandleFunc("DELETE /api/list", s.handleDeleteList)

	s.mux.HandleFunc("POST /api/quarantine", s.handleAppendQuarantine)
	s.mux.HandleFunc("PUT /api/params", s.handlePutParams)
	s.mux.HandleFunc("POST /api/register.json", s.handleImportRegister)
}

// ---------- state ----------

type listInfo struct {
	recall.RecallList
	Active       bool   `json:"active"`
	SupersededBy string `json:"supersededBy"` // ID of a list that replaces this one, or ""
}

type stateResponse struct {
	Today      recall.Date              `json:"today"`
	DataFile   string                   `json:"dataFile"`
	Stock      []recall.StockItem       `json:"stock"`
	Lists      []listInfo               `json:"lists"`
	Sources    []sourceInfo             `json:"sources"`
	Actions    []actionInfo             `json:"actions"`
	Params     recall.Params            `json:"params"`
	Matches    []recall.Match           `json:"matches"`
	Coverage   recall.Coverage          `json:"coverage"`
	Quarantine []recall.QuarantineEntry `json:"quarantine"`
	QState     []recall.QStatus         `json:"qState"`
	QUnits     int                      `json:"qUnits"`
	ChainBreak int                      `json:"chainBreak"` // -1 if intact, else the index
}

type sourceInfo struct {
	Code  recall.Source `json:"code"`
	Label string        `json:"label"`
}

type actionInfo struct {
	Code  recall.QAction `json:"code"`
	Label string         `json:"label"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:      recall.Today(),
		DataFile:   s.store.Path(),
		Stock:      []recall.StockItem{},
		Lists:      []listInfo{},
		Matches:    []recall.Match{},
		Quarantine: []recall.QuarantineEntry{},
		QState:     []recall.QStatus{},
	}
	for _, src := range recall.AllSources() {
		out.Sources = append(out.Sources, sourceInfo{Code: src, Label: src.Label()})
	}
	out.Actions = []actionInfo{
		{recall.ActionQuarantine, "Quarantine — pull this stock from sale"},
		{recall.ActionRelease, "Release — return this stock to sale"},
		{recall.ActionNote, "Note — record an observation, no status change"},
	}
	s.store.Read(func(reg *recall.Register) {
		out.Stock = append(out.Stock, reg.Stock...)
		out.Params = reg.Params.OrDefault()
		superseded := map[string]string{}
		for _, l := range reg.Lists {
			if l.Supersedes != "" {
				superseded[l.Supersedes] = l.ID
			}
		}
		for _, l := range reg.Lists {
			by, gone := superseded[l.ID]
			out.Lists = append(out.Lists, listInfo{RecallList: l, Active: !gone, SupersededBy: by})
		}
		out.Matches = append(out.Matches, reg.Matches()...)
		out.Coverage = reg.CoverageAt(recall.Today())
		out.Quarantine = append(out.Quarantine, reg.Quarantine...)
		out.QState = append(out.QState, reg.QuarantineState()...)
		out.QUnits = reg.QuarantinedUnits()
		out.ChainBreak = reg.VerifyQuarantine()
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- stock ----------

// stockRequest carries the stock form. Qty is a string so that a grouped
// number ("1,200") is read by the one count parser the whole tool shares,
// rather than a second copy of that logic in the browser.
type stockRequest struct {
	ID       string   `json:"id"`
	Product  string   `json:"product"`
	Molecule string   `json:"molecule"`
	Maker    string   `json:"maker"`
	Batches  []string `json:"batches"`
	Qty      string   `json:"qty"`
	Note     string   `json:"note"`
}

func (s *Server) handlePutStock(w http.ResponseWriter, r *http.Request) {
	var in stockRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	qty, err := recall.ParseCount(in.Qty)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	item := recall.StockItem{
		ID: in.ID, Product: in.Product, Molecule: in.Molecule, Maker: in.Maker,
		Batches: in.Batches, Qty: qty, Note: in.Note,
	}
	var saved recall.StockItem
	if err := s.store.Write(func(reg *recall.Register) error {
		var err error
		saved, err = reg.PutStock(item)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteStock(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *recall.Register) error {
		if !reg.RemoveStock(id) {
			return fmt.Errorf("no stock item with that id")
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handleImportStock(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	items, warnings, err := recall.ReadStockCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if err := s.store.Write(func(reg *recall.Register) error {
		if mode == "replace" {
			reg.Stock = []recall.StockItem{}
		}
		for _, it := range items {
			it.ID = "" // imported rows are new items, not overwrites by id
			if _, err := reg.PutStock(it); err != nil {
				warnings = append(warnings, err.Error())
			}
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": len(items), "warnings": orEmpty(warnings)})
}

func (s *Server) handleExportStock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="stock.csv"`)
	s.store.Read(func(reg *recall.Register) { _ = recall.WriteStockCSV(w, reg.Stock) })
}

// ---------- recall lists ----------

type importListRequest struct {
	Source     string `json:"source"`
	Reference  string `json:"reference"`
	Issued     string `json:"issued"`
	Supersedes string `json:"supersedes"`
	CSV        string `json:"csv"`
}

func (s *Server) handleImportList(w http.ResponseWriter, r *http.Request) {
	var in importListRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	source, err := recall.ParseSource(in.Source)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	issued, err := recall.ParseDate(in.Issued)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	entries, warnings, err := recall.ReadAlertCSV(strings.NewReader(in.CSV))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	list := recall.RecallList{
		Source:     source,
		Reference:  in.Reference,
		Issued:     issued,
		Supersedes: strings.TrimSpace(in.Supersedes),
		ImportedAt: recall.Today().String(),
		Entries:    entries,
	}
	var saved recall.RecallList
	if err := s.store.Write(func(reg *recall.Register) error {
		var err error
		saved, err = reg.AddList(list)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": saved, "rows": len(entries), "warnings": orEmpty(warnings)})
}

func (s *Server) handleDeleteList(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *recall.Register) error {
		if !reg.RemoveList(id) {
			return fmt.Errorf("no list with that id")
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

// ---------- quarantine ----------

// quarantineRequest carries the quarantine form. Qty is a string for the same
// one-parser reason as stockRequest; Supersedes is -1 when the entry corrects
// nothing.
type quarantineRequest struct {
	Action      string      `json:"action"`
	ActedOn     recall.Date `json:"actedOn"`
	StockID     string      `json:"stockId"`
	Product     string      `json:"product"`
	Maker       string      `json:"maker"`
	Batch       string      `json:"batch"`
	Qty         string      `json:"qty"`
	AlertSource string      `json:"alertSource"`
	AlertRef    string      `json:"alertRef"`
	AlertReason string      `json:"alertReason"`
	Operator    string      `json:"operator"`
	Note        string      `json:"note"`
	Supersedes  int         `json:"supersedes"`
}

func (s *Server) handleAppendQuarantine(w http.ResponseWriter, r *http.Request) {
	var in quarantineRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	qty, err := recall.ParseCount(in.Qty)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	source := recall.Source(in.AlertSource)
	if in.AlertSource != "" {
		if source, err = recall.ParseSource(in.AlertSource); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	entry := recall.QuarantineEntry{
		Action: recall.QAction(in.Action), ActedOn: in.ActedOn, StockID: in.StockID,
		Product: in.Product, Maker: in.Maker, Batch: in.Batch, Qty: qty,
		AlertSource: source, AlertRef: in.AlertRef, AlertReason: in.AlertReason,
		Operator: in.Operator, Note: in.Note, Supersedes: in.Supersedes,
	}
	var saved recall.QuarantineEntry
	if err := s.store.Write(func(reg *recall.Register) error {
		// Fill the snapshot from the live stock item if an id was given and the
		// caller left the product fields blank.
		if entry.StockID != "" && entry.Product == "" {
			if it, ok := reg.FindStock(entry.StockID); ok {
				entry.Product = it.Product
				if entry.Maker == "" {
					entry.Maker = it.Maker
				}
			}
		}
		var err error
		saved, err = reg.AppendQuarantine(entry)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleExportQuarantine(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="quarantine-register.csv"`)
	s.store.Read(func(reg *recall.Register) { _ = recall.WriteQuarantineCSV(w, reg) })
}

// ---------- params ----------

type paramsRequest struct {
	StaleDays string `json:"staleDays"`
}

func (s *Server) handlePutParams(w http.ResponseWriter, r *http.Request) {
	var in paramsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	days, err := recall.ParseCount(in.StaleDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *recall.Register) error {
		reg.Params = recall.Params{StaleDays: days}.OrDefault()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- whole-register backup ----------

func (s *Server) handleExportRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="drug-recall-register.json"`)
	s.store.Read(func(reg *recall.Register) {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(reg)
	})
}

func (s *Server) handleImportRegister(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	next := recall.New()
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(next); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("that backup file is not a register this tool wrote: %w", err))
		return
	}
	if err := s.store.Replace(next); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// A restored quarantine log is only trustworthy if its chain still verifies.
	s.handleState(w, r)
}

// ---------- plumbing ----------

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
