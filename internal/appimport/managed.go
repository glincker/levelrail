package appimport

import (
	"strings"

	"github.com/glincker/levelrail/internal/platformimport"
)

// EnvLink is an app variable answered by a managed database instead of a copied value.
type EnvLink struct {
	Key      string
	Database string
	Field    string
}

// ManagedEngine reports the engines a compose import creates on its own.
func ManagedEngine(engine string) bool {
	// ref: 884f60765117
	switch engine {
	case "postgres", "mysql", "mariadb", "redis", "valkey", "mongodb":
		return true
	}
	return false
}

// SplitManaged takes out the variables holding a connection URL or a bare hostname
// of a service in hosts (source host to database name here).
func SplitManaged(env []platformimport.Env, hosts map[string]string) (kept []platformimport.Env, links []EnvLink) {
	for _, e := range env {
		link := EnvLink{Key: e.Key}
		for host, db := range hosts {
			switch {
			case strings.EqualFold(strings.TrimSpace(e.Value), host):
				link.Database, link.Field = db, "host"
			case strings.Contains(e.Value, "://") && ReferencesHost(e.Value, host):
				link.Database, link.Field = db, "url"
			}
		}
		if link.Database == "" {
			kept = append(kept, e)
			continue
		}
		links = append(links, link)
	}
	return kept, links
}

func notMovedReason(name string) string {
	return "connects to the source database " + name + ", which is not moved here yet"
}

func verdictFor(attention, notes int) string {
	switch {
	case attention > 0:
		return VerdictAttention
	case notes > 0:
		return VerdictNotes
	}
	return VerdictReady
}

// ApplyManaged rewrites the inventory for the databases the import will create
// (source id to name here) and marks every creatable one.
func ApplyManaged(inv *Inventory, managed []DBRef) {
	byID := map[string]DBRef{}
	for _, r := range managed {
		byID[r.SourceID] = r
	}
	for i, r := range inv.Databases {
		if m, ok := byID[r.SourceID]; ok {
			inv.Databases[i] = m
		}
	}
	for g := range inv.Groups {
		for i := range inv.Groups[g].Entries {
			applyManagedEntry(&inv.Groups[g].Entries[i], byID)
		}
	}
	inv.Counts = count(inv.Entries())
}

func applyManagedEntry(e *Entry, byID map[string]DBRef) {
	var created []DBRef
	for i, r := range e.Databases {
		m, ok := byID[r.SourceID]
		if !ok {
			continue
		}
		e.Databases[i] = m
		if m.Create {
			created = append(created, m)
		}
	}
	if len(created) == 0 {
		return
	}
	var attention, notes []Finding
	for _, f := range e.Findings {
		replaced := false
		for _, m := range created {
			replaced = replaced || f.Reason == notMovedReason(m.Name) || strings.HasPrefix(f.Reason, "connects to "+m.Name+", already moved to ") || strings.Contains(f.Reason, " points at the "+m.Name+" service")
		}
		if replaced {
			continue
		}
		if e.attention[f.Reason] {
			attention = append(attention, f)
		} else {
			notes = append(notes, f)
		}
	}
	for _, m := range created {
		notes = append(notes, Finding{Reason: "connects to " + m.Name + ", created here as the managed database " + m.NewName + " and linked for you",
			Next: "check any separate username, password or database name variables, the data is not copied"})
	}
	e.Findings = append(attention, notes...)
	e.Verdict = verdictFor(len(attention), len(notes))
}
