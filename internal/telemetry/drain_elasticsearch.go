package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// ElasticDateToken in an index name becomes the UTC day of each line, so a daily index template can match it.
const ElasticDateToken = "{date}"

const elasticDateLayout = "2006.01.02"

// ElasticBulkURL appends the bulk path unless the endpoint already has one.
func ElasticBulkURL(endpoint string) string {
	trimmed := strings.TrimRight(endpoint, "/")
	idx := strings.Index(trimmed, "://")
	if idx >= 0 && !strings.Contains(trimmed[idx+3:], "/") {
		return trimmed + "/_bulk"
	}
	return endpoint
}

// DefaultElasticIndex is the index name used when the operator sets none.
func DefaultElasticIndex(programTag string) string {
	if programTag == "" {
		programTag = "logs"
	}
	return strings.ToLower(programTag) + "-logs-" + ElasticDateToken
}

// ValidElasticIndex reports whether name is a legal index or data stream name once the date token is filled in.
func ValidElasticIndex(name string) bool {
	name = strings.ReplaceAll(name, ElasticDateToken, "2006.01.02")
	if name == "" || len(name) > 255 || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name[:1], "-_+") {
		return false
	}
	for _, c := range name {
		if c >= 'A' && c <= 'Z' || c <= ' ' || strings.ContainsRune(`\/*?"<>|,#:`, c) {
			return false
		}
	}
	return true
}

// ElasticRetryDelay is the wait before retry number attempt (1 is the first retry): base doubled each time.
func ElasticRetryDelay(attempt int, base time.Duration) time.Duration {
	if attempt < 1 || base <= 0 {
		return 0
	}
	return base << (attempt - 1)
}

// elasticRetryable says whether a failed bulk request is worth sending again.
func elasticRetryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

type elasticLogDoc struct {
	Timestamp   string          `json:"@timestamp"`
	Message     string          `json:"message"`
	Stream      string          `json:"stream"`
	ResourceID  string          `json:"resource_id"`
	ContainerID string          `json:"container_id,omitempty"`
	Fields      json.RawMessage `json:"fields,omitempty"`
}

// ElasticsearchSink posts log lines to the bulk API of Elasticsearch or OpenSearch.
type ElasticsearchSink struct {
	URL   string
	Index string
	// Username set means basic auth with Secret as the password; empty means Secret is an API key.
	Username string
	Secret   string
	Client   *http.Client
	// Attempts counts the first try; Backoff is the wait before the first retry.
	Attempts int
	Backoff  time.Duration
}

// NewElasticsearchSink builds a sink; client defaults to the guarded drain client.
func NewElasticsearchSink(endpoint, index, username, secret string, attempts int, backoff time.Duration, client *http.Client) *ElasticsearchSink {
	if client == nil {
		client = netguard.NewClient()
		client.Timeout = httpSinkTimeout
	}
	return &ElasticsearchSink{URL: ElasticBulkURL(endpoint), Index: index, Username: username, Secret: secret, Client: client, Attempts: max(attempts, 1), Backoff: backoff}
}

func (s *ElasticsearchSink) body(entries []LogEntry) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range entries {
		idx := strings.ReplaceAll(s.Index, ElasticDateToken, e.Timestamp.UTC().Format(elasticDateLayout))
		if err := enc.Encode(map[string]map[string]string{"create": {"_index": idx}}); err != nil {
			return nil, fmt.Errorf("telemetry: encode elasticsearch drain action: %w", err)
		}
		doc := elasticLogDoc{Timestamp: e.Timestamp.UTC().Format(time.RFC3339Nano), Message: e.Message, Stream: e.Stream, ResourceID: e.ResourceID, ContainerID: e.ContainerID}
		if e.FieldsJSON != "" && json.Valid([]byte(e.FieldsJSON)) {
			doc.Fields = json.RawMessage(e.FieldsJSON)
		}
		if err := enc.Encode(doc); err != nil {
			return nil, fmt.Errorf("telemetry: encode elasticsearch drain document: %w", err)
		}
	}
	return buf.Bytes(), nil
}

// Send implements DrainSink: one bulk request per batch, retried with doubling backoff on a network error, 429 or 5xx.
func (s *ElasticsearchSink) Send(ctx context.Context, entries []LogEntry) error {
	payload, err := s.body(entries)
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt < s.Attempts; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(ElasticRetryDelay(attempt, s.Backoff))
			select {
			case <-ctx.Done():
				t.Stop()
				return fmt.Errorf("telemetry: elasticsearch drain retry cancelled: %w", ctx.Err())
			case <-t.C:
			}
		}
		retry, err := s.post(ctx, payload)
		if err == nil {
			return nil
		}
		last = err
		if !retry {
			break
		}
	}
	return last
}

// post sends one bulk request and reports whether a failure may be retried.
func (s *ElasticsearchSink) post(ctx context.Context, payload []byte) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("telemetry: build elasticsearch drain request: %w", err)
	}
	q := req.URL.Query()
	q.Set("filter_path", "errors,items.*.error")
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Content-Type", "application/x-ndjson")
	if s.Username != "" {
		req.SetBasicAuth(s.Username, s.Secret)
	} else if s.Secret != "" {
		req.Header.Set("Authorization", "ApiKey "+s.Secret)
	}

	resp, err := s.Client.Do(req)
	if err != nil {
		return ctx.Err() == nil, fmt.Errorf("telemetry: elasticsearch drain request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return elasticRetryable(resp.StatusCode), fmt.Errorf("telemetry: elasticsearch drain receiver returned status %d", resp.StatusCode)
	}
	return false, elasticBulkError(raw)
}

// elasticBulkError turns an errors:true bulk answer into one error naming the first failure.
func elasticBulkError(raw []byte) error {
	var out struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		} `json:"items"`
	}
	if json.Unmarshal(raw, &out) != nil || !out.Errors {
		return nil
	}
	failed, first := 0, ""
	for _, item := range out.Items {
		for _, r := range item {
			if r.Error.Type != "" {
				failed++
				if first == "" {
					first = r.Error.Type
				}
			}
		}
	}
	return fmt.Errorf("telemetry: elasticsearch drain rejected %d documents, first error %q", failed, first)
}
