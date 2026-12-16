package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/kit/netguard"
)

// SplunkHECURL appends the HEC event path when the endpoint has none.
func SplunkHECURL(endpoint string) string {
	// ref: 46ef17258659
	trimmed := strings.TrimRight(endpoint, "/")
	idx := strings.Index(trimmed, "://")
	if idx >= 0 && !strings.Contains(trimmed[idx+3:], "/") {
		return trimmed + "/services/collector/event"
	}
	return endpoint
}

// SplunkAuthHeader is the HEC authorization header value for a token.
func SplunkAuthHeader(token string) string { return "Splunk " + token }

type splunkLogEvent struct {
	Stream      string          `json:"stream"`
	Message     string          `json:"message"`
	ContainerID string          `json:"container_id,omitempty"`
	Fields      json.RawMessage `json:"fields,omitempty"`
}

type splunkLogEnvelope struct {
	Time       string         `json:"time"`
	Source     string         `json:"source"`
	SourceType string         `json:"sourcetype"`
	Index      string         `json:"index,omitempty"`
	Event      splunkLogEvent `json:"event"`
}

// splunkSourceType tags container lines so one Splunk search finds them all.
const splunkSourceType = "container:log"

// SplunkSink posts container log lines to a Splunk HTTP Event Collector, one event per line.
type SplunkSink struct {
	URL    string
	Token  string
	Index  string
	Client *http.Client
}

// NewSplunkSink builds a SplunkSink; client defaults to the guarded drain client.
func NewSplunkSink(endpoint, token, index string, client *http.Client) *SplunkSink {
	if client == nil {
		client = netguard.NewClient()
		client.Timeout = httpSinkTimeout
	}
	return &SplunkSink{URL: SplunkHECURL(endpoint), Token: token, Index: index, Client: client}
}

// Send implements DrainSink.
func (s *SplunkSink) Send(ctx context.Context, entries []LogEntry) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range entries {
		ev := splunkLogEvent{Stream: e.Stream, Message: e.Message, ContainerID: e.ContainerID}
		if e.FieldsJSON != "" && json.Valid([]byte(e.FieldsJSON)) {
			ev.Fields = json.RawMessage(e.FieldsJSON)
		}
		ts := strconv.FormatFloat(float64(e.Timestamp.UnixNano())/1e9, 'f', 6, 64)
		if err := enc.Encode(splunkLogEnvelope{Time: ts, Source: e.ResourceID, SourceType: splunkSourceType, Index: s.Index, Event: ev}); err != nil {
			return fmt.Errorf("telemetry: encode splunk drain event: %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, &buf)
	if err != nil {
		return fmt.Errorf("telemetry: build splunk drain request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", SplunkAuthHeader(s.Token))

	resp, err := s.Client.Do(req)
	if err != nil {
		return fmt.Errorf("telemetry: splunk drain request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telemetry: splunk drain receiver returned status %d", resp.StatusCode)
	}
	return nil
}
