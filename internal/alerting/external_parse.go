package alerting

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const (
	externalMaxSignals = 50
	externalMaxTitle   = 140
	externalMaxKey     = 120
	externalMaxMessage = 2000
)

// ErrExternalPayload means a posted alert body cannot be understood.
var ErrExternalPayload = errors.New("alerting: payload needs a title or an alerts list")

// ExternalSignal is one firing or resolved alert from another tool.
type ExternalSignal struct {
	Key, Title, Message, Severity string
	Firing                        bool
}

type externalPayload struct {
	Status   string `json:"status"`
	State    string `json:"state"`
	Title    string `json:"title"`
	Name     string `json:"name"`
	Subject  string `json:"subject"`
	Key      string `json:"key"`
	DedupKey string `json:"dedup_key"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	// Alertmanager and Grafana send a list.
	Alerts []struct {
		Status      string            `json:"status"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
		Fingerprint string            `json:"fingerprint"`
	} `json:"alerts"`
}

// ParseExternal reads a JSON body (generic or Alertmanager shaped), with query parameters filling gaps
// so a cron job can post with no body at all.
func ParseExternal(body []byte, query url.Values, fallbackSeverity string) ([]ExternalSignal, error) {
	// ref: b99f5f12f6d0
	var p externalPayload
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, ErrExternalPayload
		}
	}
	var out []ExternalSignal
	if len(p.Alerts) > 0 {
		for i, a := range p.Alerts {
			if i == externalMaxSignals {
				break
			}
			title := firstText(a.Annotations["summary"], a.Labels["alertname"])
			if title == "" {
				continue
			}
			key := firstText(a.Fingerprint, a.Labels["alertname"]+"/"+a.Labels["instance"])
			out = append(out, newExternalSignal(key, title, a.Annotations["description"],
				firstText(a.Labels["severity"], fallbackSeverity), firstText(a.Status, p.Status)))
		}
	} else {
		title := firstText(p.Title, p.Name, p.Subject, query.Get("title"))
		if title != "" {
			out = append(out, newExternalSignal(
				firstText(p.Key, p.DedupKey, query.Get("key"), title), title,
				firstText(p.Message, query.Get("message")),
				firstText(p.Severity, query.Get("severity"), fallbackSeverity),
				firstText(p.Status, p.State, query.Get("status"))))
		}
	}
	if len(out) == 0 {
		return nil, ErrExternalPayload
	}
	return out, nil
}

func newExternalSignal(key, title, message, severity, status string) ExternalSignal {
	if len(key) > externalMaxKey {
		sum := sha256.Sum256([]byte(key))
		key = hex.EncodeToString(sum[:])
	}
	s := ExternalSignal{Key: key, Title: clip(title, externalMaxTitle), Message: clip(message, externalMaxMessage), Firing: true}
	switch strings.ToLower(status) {
	case "resolved", "ok", "recovery", "up", "normal":
		s.Firing = false
	}
	switch strings.ToLower(severity) {
	case SeverityCritical, "page", "error", "fatal":
		s.Severity = SeverityCritical
	case SeverityInfo, "notice":
		s.Severity = SeverityInfo
	default:
		s.Severity = SeverityWarning
	}
	return s
}

func firstText(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && v != "/" {
			return v
		}
	}
	return ""
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
