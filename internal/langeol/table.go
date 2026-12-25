// Package langeol judges language and base system versions against the end of
// life dates shipped with the program. It calls no service.
package langeol

import (
	_ "embed" // the date table
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed eol.json
var rawTable []byte

// Status of one version. Unknown means "not known", never "fine".
const (
	StatusExpired   = "expired"
	StatusEnding    = "ending"
	StatusUnknown   = "unknown"
	StatusSupported = "supported"
)

// Product ids, stable for clients.
const (
	Node   = "node"
	Python = "python"
	Ruby   = "ruby"
	PHP    = "php"
	Go     = "go"
	Java   = "java"
	DotNet = "dotnet"
	Debian = "debian"
	Alpine = "alpine"
)

// Cycle is one release line. At most one of End, MinEnd and Open is set.
type Cycle struct {
	Cycle string `json:"cycle"`
	// End is YYYY-MM-DD, or YYYY-MM when only the month is published.
	End string `json:"end,omitempty"`
	// MinEnd is a published "at least until": after it the answer is unknown.
	MinEnd   string `json:"min_end,omitempty"`
	Open     bool   `json:"open,omitempty"`
	Expected bool   `json:"expected,omitempty"`
	LTS      bool   `json:"lts,omitempty"`
	Codename string `json:"codename,omitempty"`
}

// Product is one language or base system with its source page and the day it was read.
type Product struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Source    string  `json:"source"`
	CheckedOn string  `json:"checked_on"`
	Base      bool    `json:"base,omitempty"`
	LTSOnly   bool    `json:"lts_targets,omitempty"`
	Cycles    []Cycle `json:"cycles"`
}

// Table is the whole date list.
type Table struct {
	Products []Product `json:"products"`
}

var shipped = mustLoad(rawTable)

func mustLoad(raw []byte) Table {
	// ref: 437f441e5237
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		panic("langeol: embedded table: " + err.Error())
	}
	return t
}

// Shipped returns the table built into this program.
func Shipped() Table { return shipped }

// Product returns one product by id.
func (t Table) Product(id string) (Product, bool) {
	i := slices.IndexFunc(t.Products, func(p Product) bool { return p.ID == id })
	if i < 0 {
		return Product{}, false
	}
	return t.Products[i], true
}

// CheckedOn is the oldest day any product was read.
func (t Table) CheckedOn() string {
	oldest := ""
	for _, p := range t.Products {
		if oldest == "" || p.CheckedOn < oldest {
			oldest = p.CheckedOn
		}
	}
	return oldest
}

// Stale reports whether the dates are older than maxAge days. 0 never is.
func (t Table) Stale(now time.Time, maxAge int) bool {
	day, err := time.Parse(time.DateOnly, t.CheckedOn())
	return maxAge > 0 && (err != nil || now.Sub(day) > time.Duration(maxAge)*24*time.Hour)
}

// Cycle returns one release line of a product.
func (p Product) Cycle(id string) (Cycle, bool) {
	i := slices.IndexFunc(p.Cycles, func(c Cycle) bool { return c.Cycle == id })
	if i < 0 {
		return Cycle{}, false
	}
	return p.Cycles[i], true
}

// lastDay is the last supported day of a date; a month counts to its end.
func lastDay(date string) (time.Time, bool) {
	if d, err := time.Parse(time.DateOnly, date); err == nil {
		return d, true
	}
	m, err := time.Parse("2006-01", date)
	if err != nil {
		return time.Time{}, false
	}
	return m.AddDate(0, 1, -1), true
}

// Judge returns the status of one release line and the published date, if any.
func (t Table) Judge(product, cycle string, now time.Time, warnDays int) (status, ends string) {
	p, ok := t.Product(product)
	if !ok {
		return StatusUnknown, ""
	}
	c, ok := p.Cycle(cycle)
	if !ok {
		return StatusUnknown, ""
	}
	today := now.UTC().Truncate(24 * time.Hour)
	if c.Open {
		return StatusSupported, ""
	}
	if c.MinEnd != "" {
		// "At least until": warn as that day nears, and claim nothing after it.
		d, ok := lastDay(c.MinEnd)
		switch {
		case !ok || today.After(d):
			return StatusUnknown, c.MinEnd
		case d.Sub(today) <= time.Duration(warnDays)*24*time.Hour:
			return StatusEnding, c.MinEnd
		}
		return StatusSupported, c.MinEnd
	}
	d, ok := lastDay(c.End)
	switch {
	case !ok:
		return StatusUnknown, ""
	case today.After(d):
		return StatusExpired, c.End
	case d.Sub(today) <= time.Duration(warnDays)*24*time.Hour:
		return StatusEnding, c.End
	}
	return StatusSupported, c.End
}

// Targets lists the release lines an app can move to from current, lowest first:
// supported, not about to end, and long term only where the product has such lines.
func (t Table) Targets(product, current string, now time.Time, warnDays int) []string {
	p, ok := t.Product(product)
	if !ok {
		return nil
	}
	var out []string
	for _, c := range p.Cycles {
		if p.LTSOnly && !c.LTS {
			continue
		}
		if status, _ := t.Judge(product, c.Cycle, now, warnDays); status != StatusSupported {
			continue
		}
		if Compare(c.Cycle, current) > 0 {
			out = append(out, c.Cycle)
		}
	}
	slices.SortFunc(out, Compare)
	return out
}

// Compare orders two release lines by their numbers.
func Compare(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var n, m int
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n - m
		}
	}
	return 0
}
