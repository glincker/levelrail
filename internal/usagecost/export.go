package usagecost

import (
	"encoding/csv"
	"io"
	"strconv"
)

// ExportRow is one chargeback line: a group's cost for the period against the previous one.
type ExportRow struct {
	Group    string  `json:"group"`
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Total    float64 `json:"total"`
	Previous float64 `json:"previous"`
	Currency string  `json:"currency"`
	From     string  `json:"from"`
	To       string  `json:"to"`
}

// ExportRows flattens an exploration for billing: labels fall back to the key.
func ExportRows(exp Exploration, labels map[string]string, currency string, p Period) []ExportRow {
	// ref: 42bc7e64667f
	rows := make([]ExportRow, 0, len(exp.Series))
	for _, s := range exp.Series {
		label := labels[exp.GroupBy+":"+s.Key]
		if label == "" {
			label = s.Key
		}
		rows = append(rows, ExportRow{Group: exp.GroupBy, Key: s.Key, Label: label, Total: s.Total, Previous: s.Previous,
			Currency: currency, From: DayKey(p.From), To: DayKey(p.To.AddDate(0, 0, -1))})
	}
	return rows
}

// WriteExportCSV writes a header and one line per row; names that start like a formula are neutralised.
func WriteExportCSV(w io.Writer, rows []ExportRow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"group", "key", "label", "total", "previous", "currency", "from", "to"}); err != nil {
		return err
	}
	for _, r := range rows {
		rec := []string{r.Group, csvSafe(r.Key), csvSafe(r.Label), strconv.FormatFloat(r.Total, 'f', 2, 64), strconv.FormatFloat(r.Previous, 'f', 2, 64), r.Currency, r.From, r.To}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
