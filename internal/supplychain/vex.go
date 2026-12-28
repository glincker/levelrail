package supplychain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"time"
)

// VEX statuses a caller may assert for accepted findings. An exception accepts a
// risk, it does not prove the code is unaffected, so "affected" is the default.
const (
	VEXAffected    = "affected"
	VEXNotAffected = "not_affected"
)

// VEXDocument is an OpenVEX v0.2.0 document.
type VEXDocument struct {
	Context    string         `json:"@context"`
	ID         string         `json:"@id"`
	Author     string         `json:"author"`
	Timestamp  time.Time      `json:"timestamp"`
	Version    int            `json:"version"`
	Statements []VEXStatement `json:"statements"`
}

// VEXStatement says what one accepted finding means for one product.
type VEXStatement struct {
	Vulnerability   VEXVulnerability `json:"vulnerability"`
	Products        []VEXProduct     `json:"products"`
	Status          string           `json:"status"`
	ImpactStatement string           `json:"impact_statement,omitempty"`
	ActionStatement string           `json:"action_statement,omitempty"`
	StatusNotes     string           `json:"status_notes,omitempty"`
}

// VEXVulnerability names the finding.
type VEXVulnerability struct {
	Name string `json:"name"`
}

// VEXProduct identifies what the statement is about.
type VEXProduct struct {
	ID string `json:"@id"`
}

// BuildVEX turns the live exceptions of app into a document. An empty product
// falls back to a generic package URL of the app name.
func BuildVEX(app, product, status string, list []Exception, now time.Time) (VEXDocument, error) {
	// ref: e29131f5e5d2
	switch status {
	case "":
		status = VEXAffected
	case VEXAffected, VEXNotAffected:
	default:
		return VEXDocument{}, fmt.Errorf("%w: status must be %s or %s", ErrInvalid, VEXAffected, VEXNotAffected)
	}
	if product == "" {
		product = "pkg:generic/" + url.PathEscape(app)
	}
	live := make([]Exception, 0, len(list))
	for _, e := range list {
		if !e.Expired(now) {
			live = append(live, e)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].VulnID < live[j].VulnID })
	doc := VEXDocument{
		Context: "https://openvex.dev/ns/v0.2.0", Author: "Levelrail", Timestamp: now.UTC(), Version: 1,
		Statements: make([]VEXStatement, 0, len(live)),
	}
	for _, e := range live {
		st := VEXStatement{
			Vulnerability: VEXVulnerability{Name: e.VulnID}, Products: []VEXProduct{{ID: product}}, Status: status,
			StatusNotes: "accepted by " + e.Owner + " until " + e.ExpiresAt.UTC().Format(time.RFC3339),
		}
		if status == VEXNotAffected {
			st.ImpactStatement = e.Reason
		} else {
			st.ActionStatement = "Risk accepted: " + e.Reason
		}
		doc.Statements = append(doc.Statements, st)
	}
	body, err := json.Marshal(doc.Statements)
	if err != nil {
		return VEXDocument{}, fmt.Errorf("supplychain: encode vex statements: %w", err)
	}
	sum := sha256.Sum256(body)
	doc.ID = "https://openvex.dev/docs/public/vex-" + hex.EncodeToString(sum[:])
	return doc, nil
}
