package dbadvisor

import (
	"strconv"
	"strings"
)

// Budget verdicts. A budget only informs, nothing blocks on it.
const (
	BudgetOK      = "ok"
	BudgetOver    = "over"
	BudgetUnknown = "unknown"
)

// poolSizeEnv are the plain env vars apps commonly read their per replica pool size from.
var poolSizeEnv = []string{"DATABASE_POOL_SIZE", "DB_POOL_SIZE", "DATABASE_POOL", "DB_POOL", "PGPOOL_SIZE"}

// PoolSizeFromEnv returns the per replica pool size an env declares, 0 when it declares none.
func PoolSizeFromEnv(env map[string]string) int {
	// ref: 804b78cbfa52
	for _, k := range poolSizeEnv {
		if n, err := strconv.Atoi(strings.TrimSpace(env[k])); err == nil && n > 0 && n <= 1_000_000 {
			return n
		}
	}
	return 0
}

// BudgetApp is one linked app. PoolSize 0 means unknown.
type BudgetApp struct {
	Replicas int
	PoolSize int
}

// ConnectionBudget is what the linked apps can open against one database's limit.
type ConnectionBudget struct {
	Database string `json:"database"`
	Engine   string `json:"engine"`
	// Via is "direct" or "pooler". Limit is what that endpoint accepts, 0 when unknown.
	Via         string `json:"via"`
	Limit       int    `json:"limit,omitempty"`
	LimitSource string `json:"limit_source,omitempty"`
	Reserved    int    `json:"reserved,omitempty"`
	// PoolSize is this app's per replica pool, 0 when unknown.
	PoolSize         int    `json:"pool_size,omitempty"`
	ThisApp          int    `json:"this_app"`
	OtherApps        int    `json:"other_apps"`
	OtherConnections int    `json:"other_connections"`
	Total            int    `json:"total"`
	UnknownApps      int    `json:"unknown_apps"`
	Status           string `json:"status"`
	Message          string `json:"message"`
}

// Fill adds up the apps and judges the total. Total counts only apps with a known pool size.
func (b ConnectionBudget) Fill(this BudgetApp, others []BudgetApp) ConnectionBudget {
	b.PoolSize, b.ThisApp, b.OtherApps = this.PoolSize, this.Replicas*this.PoolSize, len(others)
	b.OtherConnections, b.UnknownApps = 0, 0
	if this.PoolSize == 0 {
		b.UnknownApps++
	}
	for _, o := range others {
		if o.PoolSize == 0 && o.Replicas > 0 {
			b.UnknownApps++
		}
		b.OtherConnections += o.Replicas * o.PoolSize
	}
	b.Total = b.ThisApp + b.OtherConnections
	available := b.Limit - b.Reserved
	switch {
	case available > 0 && b.Total > available:
		b.Status = BudgetOver
		b.Message = "linked apps can open " + strconv.Itoa(b.Total) + " connections, " + b.Database + " accepts " + strconv.Itoa(available)
	case available <= 0:
		b.Status = BudgetUnknown
		b.Message = "the connection limit of " + b.Database + " is unknown"
	case b.UnknownApps > 0:
		b.Status = BudgetUnknown
		b.Message = "pool size unknown for " + strconv.Itoa(b.UnknownApps) + " app(s) on " + b.Database + ", set DATABASE_POOL_SIZE to include them"
	default:
		b.Status = BudgetOK
		b.Message = "linked apps can open " + strconv.Itoa(b.Total) + " of " + strconv.Itoa(available) + " connections on " + b.Database
	}
	if b.Status == BudgetOver {
		if b.Via == "direct" && b.Engine == "postgres" {
			b.Message += "; consider the connection pooler: databases pooler enable " + b.Database
		}
		if b.UnknownApps > 0 {
			b.Message += " (" + strconv.Itoa(b.UnknownApps) + " app(s) with unknown pool size not counted)"
		}
	}
	return b
}
