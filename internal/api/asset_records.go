package api

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/store"
)

const maxAssetFieldRunes = 120

var assetCSVHeader = []string{"kind", "id", "name", "serial", "purchased_on", "warranty_until", "rack", "owner", "cost"}

type assetRecordStore interface {
	SaveAssetRecords(ctx context.Context, records []store.AssetRecord) error
	ListAssetRecords(ctx context.Context) ([]store.AssetRecord, error)
}

type assetFields struct {
	Serial        string `json:"serial,omitempty"`
	PurchasedOn   string `json:"purchased_on,omitempty"`
	WarrantyUntil string `json:"warranty_until,omitempty"`
	Rack          string `json:"rack,omitempty"`
	Owner         string `json:"owner,omitempty"`
	Cost          string `json:"cost,omitempty"`
}

type assetRecord struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	assetFields
	UpdatedAt string `json:"updated_at,omitempty"`
	// ended or ending, omitted otherwise.
	WarrantyStatus string `json:"warranty_status,omitempty"`
}

func newAssetRecord(a store.AssetRecord, name string, lead time.Duration) assetRecord {
	// ref: 453d990de4e5
	return assetRecord{
		Kind: a.Kind, ID: a.ID, Name: name, UpdatedAt: a.UpdatedAt,
		WarrantyStatus: warrantyStatus(a.WarrantyUntil, time.Now(), lead),
		assetFields:    assetFields{Serial: a.Serial, PurchasedOn: a.PurchasedOn, WarrantyUntil: a.WarrantyUntil, Rack: a.Rack, Owner: a.Owner, Cost: a.Cost},
	}
}

type assetRecordListResponse struct {
	Items []assetRecord `json:"items"`
}

type assetImportResponse struct {
	Imported int      `json:"imported"`
	Errors   []string `json:"errors,omitempty"`
}

func (f assetFields) record(kind, id, at string) (store.AssetRecord, error) {
	a := store.AssetRecord{
		Kind: kind, ID: id, UpdatedAt: at,
		Serial: strings.TrimSpace(f.Serial), PurchasedOn: strings.TrimSpace(f.PurchasedOn),
		WarrantyUntil: strings.TrimSpace(f.WarrantyUntil), Rack: strings.TrimSpace(f.Rack),
		Owner: strings.TrimSpace(f.Owner), Cost: strings.TrimSpace(f.Cost),
	}
	for _, v := range []string{a.Serial, a.Rack, a.Owner, a.Cost} {
		if utf8.RuneCountInString(v) > maxAssetFieldRunes {
			return a, errors.New("each field is at most " + strconv.Itoa(maxAssetFieldRunes) + " characters")
		}
	}
	for _, v := range []string{a.PurchasedOn, a.WarrantyUntil} {
		if _, err := time.Parse(time.DateOnly, v); v != "" && err != nil {
			return a, errors.New("dates must be YYYY-MM-DD")
		}
	}
	return a, nil
}

// assetRecords lists every server and device, with what is recorded for each.
func (rt *Router) assetRecords(ctx context.Context, records assetRecordStore) ([]assetRecord, error) {
	saved, err := records.ListAssetRecords(ctx)
	if err != nil {
		return nil, err
	}
	byKey := map[string]store.AssetRecord{}
	for _, a := range saved {
		byKey[a.Kind+"/"+a.ID] = a
	}
	out := []assetRecord{}
	lead := rt.runtimeSettings.AssetWarrantyLead(ctx)
	add := func(kind, id, name string) {
		a := byKey[kind+"/"+id]
		a.Kind, a.ID = kind, id
		out = append(out, newAssetRecord(a, name, lead))
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		add(store.AssetServer, nodes[i].ID, nodes[i].Name)
	}
	if rt.networkDevices != nil {
		devices, err := rt.networkDevices.ListNetworkDevices(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range devices {
			add(store.AssetDevice, d.ID, d.Name)
		}
	}
	return out, nil
}

func (rt *Router) assetStore(w http.ResponseWriter) (assetRecordStore, bool) {
	records, ok := rt.nodes.(assetRecordStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "asset records are not available")
	}
	return records, ok
}

// handleListAssetRecords handles GET /api/v1/asset-records, as CSV with ?format=csv.
func (rt *Router) handleListAssetRecords(w http.ResponseWriter, r *http.Request) {
	records, ok := rt.assetStore(w)
	if !ok {
		return
	}
	items, err := rt.assetRecords(r.Context(), records)
	if err != nil {
		rt.internalError(w, "api: list asset records failed", err)
		return
	}
	if r.URL.Query().Get("format") != "csv" {
		writeJSON(w, http.StatusOK, assetRecordListResponse{Items: items})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="asset-records.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write(assetCSVHeader)
	for _, it := range items {
		row := []string{it.Kind, it.ID, it.Name, it.Serial, it.PurchasedOn, it.WarrantyUntil, it.Rack, it.Owner, it.Cost}
		for i := range row {
			row[i] = csvSafeField(row[i])
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		rt.logger.Warn("api: asset records: write csv failed", slog.String("error", err.Error()))
	}
}

// handleSaveAssetRecord saves the asset record of one server or device (PUT /api/v1/asset-records/{kind}/{id}).
func (rt *Router) handleSaveAssetRecord(w http.ResponseWriter, r *http.Request) {
	records, ok := rt.assetStore(w)
	if !ok {
		return
	}
	var req assetFields
	if !decodeReq(w, r, &req) {
		return
	}
	a, err := req.record(r.PathValue("kind"), r.PathValue("id"), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := rt.assetRecords(r.Context(), records)
	if err != nil {
		rt.internalError(w, "api: save asset record: load failed", err)
		return
	}
	i := slices.IndexFunc(items, func(it assetRecord) bool { return it.Kind == a.Kind && it.ID == a.ID })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no such server or device")
		return
	}
	if err := records.SaveAssetRecords(r.Context(), []store.AssetRecord{a}); err != nil {
		rt.internalError(w, "api: save asset record failed", err)
		return
	}
	writeJSON(w, http.StatusOK, newAssetRecord(a, items[i].Name, rt.runtimeSettings.AssetWarrantyLead(r.Context())))
}

// parseAssetCSV reads an export back. known maps kind/id to whether it exists.
func parseAssetCSV(src io.Reader, known map[string]bool, at string) (records []store.AssetRecord, problems []string, err error) {
	cr := csv.NewReader(src)
	header, err := cr.Read()
	// Excel writes a byte order mark before the first column name.
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	if err != nil || !slices.Equal(header, assetCSVHeader) {
		return nil, nil, errors.New("the first line must be: " + strings.Join(assetCSVHeader, ","))
	}
	for line := 2; ; line++ {
		row, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return records, problems, nil
		}
		if err != nil {
			return nil, nil, errors.New("line " + strconv.Itoa(line) + " is not valid CSV")
		}
		for i, v := range row {
			// Undo the export's formula guard.
			if rest, ok := strings.CutPrefix(v, "'"); ok && csvSafeField(rest) != rest {
				row[i] = rest
			}
		}
		fields := assetFields{Serial: row[3], PurchasedOn: row[4], WarrantyUntil: row[5], Rack: row[6], Owner: row[7], Cost: row[8]}
		a, err := fields.record(row[0], row[1], at)
		if err == nil && !known[a.Kind+"/"+a.ID] {
			err = errors.New("no such server or device")
		}
		if err != nil {
			problems = append(problems, "line "+strconv.Itoa(line)+": "+err.Error())
			continue
		}
		records = append(records, a)
	}
}

// handleImportAssetRecords imports asset records from a CSV body, all rows or none (POST /api/v1/asset-records/import).
func (rt *Router) handleImportAssetRecords(w http.ResponseWriter, r *http.Request) {
	records, ok := rt.assetStore(w)
	if !ok {
		return
	}
	items, err := rt.assetRecords(r.Context(), records)
	if err != nil {
		rt.internalError(w, "api: import asset records: load failed", err)
		return
	}
	known := map[string]bool{}
	for _, it := range items {
		known[it.Kind+"/"+it.ID] = true
	}
	rows, problems, err := parseAssetCSV(http.MaxBytesReader(w, r.Body, maxDecodeBodyBytes), known, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, assetImportResponse{Errors: problems})
		return
	}
	if err := records.SaveAssetRecords(r.Context(), rows); err != nil {
		rt.internalError(w, "api: import asset records failed", err)
		return
	}
	writeJSON(w, http.StatusOK, assetImportResponse{Imported: len(rows)})
}
