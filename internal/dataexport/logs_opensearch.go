package dataexport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Lowercase names accepted by both engines for an index or data stream.
var openSearchIndex = regexp.MustCompile(`^[a-z0-9.][a-z0-9._-]{0,254}$`)

// bulkResponseLimit bounds the filtered _bulk reply read into memory.
const bulkResponseLimit = 8 << 20

func validateOpenSearch(in Input) error {
	// ref: 2978695cfdba
	i := in.Options.Index
	if !openSearchIndex.MatchString(i) || i == "." || i == ".." {
		return errors.New("options.index is required: lowercase letters, digits, dot, dash and underscore")
	}
	if in.Options.Username == "" {
		return nil
	}
	if in.Headers["Authorization"] == "" {
		return errors.New("username needs a password (api_key)")
	}
	return validateRemoteWriteAuth(in.Options.Username)
}

// openSearchAuthHeaders is basic auth with a username, an API key without.
func openSearchAuthHeaders(username, key string) map[string]string {
	if username != "" {
		return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+key))}
	}
	return map[string]string{"Authorization": "ApiKey " + key}
}

// OpenSearchBulkURL appends /_bulk, keeping any reverse proxy path prefix.
func OpenSearchBulkURL(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	if p := strings.TrimRight(u.Path, "/"); !strings.HasSuffix(p, "/_bulk") {
		u = u.JoinPath("_bulk")
	}
	q := u.Query()
	q.Set("filter_path", "errors,items.*.status,items.*.error")
	u.RawQuery = q.Encode()
	return u.String()
}

type openSearchSender struct {
	url     string
	client  *http.Client
	headers map[string]string
	index   string
	static  map[string]string
	source  string
}

type openSearchDoc struct {
	Timestamp string            `json:"@timestamp"`
	Message   string            `json:"message"`
	Service   string            `json:"service"`
	Stream    string            `json:"stream"`
	Level     string            `json:"level"`
	Kind      string            `json:"kind"`
	Source    string            `json:"source"`
	Labels    map[string]string `json:"labels,omitempty"`
	Fields    map[string]any    `json:"fields,omitempty"`
}

// payload uses "create" so data streams work, with a content derived _id so
// a retried batch does not duplicate the documents already stored.
func (s *openSearchSender) payload(recs []LogRecord) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, r := range recs {
		at := r.Time.UTC().Format(time.RFC3339Nano)
		sum := sha256.Sum256([]byte(strings.Join([]string{r.App, r.Stream, at, r.Message}, "\x00")))
		action := map[string]map[string]string{"create": {"_index": s.index, "_id": hex.EncodeToString(sum[:16])}}
		if err := enc.Encode(action); err != nil {
			return nil, err
		}
		if err := enc.Encode(openSearchDoc{
			Timestamp: at, Message: r.Message, Service: r.App, Stream: r.Stream, Level: r.Level,
			Kind: r.Kind, Source: s.source, Labels: s.static, Fields: fieldsOf(r),
		}); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

func (s *openSearchSender) send(ctx context.Context, recs []LogRecord) error {
	body, err := s.payload(recs)
	if err != nil {
		return permanent(fmt.Errorf("encode opensearch payload: %w", err))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return permanent(fmt.Errorf("build opensearch request: %w", err))
	}
	for k, v := range s.headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("opensearch request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return statusError("opensearch", resp.StatusCode, resp.Body)
	}
	return bulkResult(resp.Body)
}

// bulkResult reads per item failures, which _bulk reports with status 200.
func bulkResult(body io.Reader) error {
	var out struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Status int `json:"status"`
			Error  struct {
				Type   string `json:"type"`
				Reason string `json:"reason"`
			} `json:"error"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(body, bulkResponseLimit)).Decode(&out); err != nil {
		return fmt.Errorf("opensearch: read bulk response: %w", err)
	}
	if !out.Errors {
		return nil
	}
	failed, retry, first := 0, false, ""
	for _, item := range out.Items {
		for _, r := range item {
			// 409 means an earlier attempt already stored this document.
			if r.Status < 300 || r.Status == http.StatusConflict {
				continue
			}
			failed++
			retry = retry || r.Status == http.StatusTooManyRequests || r.Status >= 500
			if first == "" {
				first = strconv.Itoa(r.Status) + " " + r.Error.Type + ": " + r.Error.Reason
			}
		}
	}
	if failed == 0 {
		return nil
	}
	if len(first) > 256 {
		first = first[:256]
	}
	err := fmt.Errorf("opensearch rejected %d documents: %s", failed, first)
	if retry {
		return err
	}
	return permanent(err)
}
