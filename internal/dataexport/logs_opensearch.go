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
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// Lowercase names accepted by both engines for an index or data stream.
var openSearchIndex = lazyre.New(`^[a-z0-9.][a-z0-9._-]{0,254}$`)

// bulkResponseLimit bounds the filtered _bulk reply read into memory.
const bulkResponseLimit = 8 << 20

const bulkReasonLimit = 64

func truncateRunes(v string, n int) string {
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}

func validateOpenSearch(in Input) error {
	// ref: 2978695cfdba
	i := in.Options.Index
	if !openSearchIndex.MatchString(i) || i == "." || i == ".." {
		return errors.New("options.index is required: lowercase letters, digits, dot, dash and underscore")
	}
	auth, user := openSearchScheme(in.Options), in.Options.Username
	switch {
	case auth != openSearchBasic && auth != openSearchAPIKey && auth != openSearchBearer:
		return errors.New("options.auth must be basic, apikey or bearer")
	case auth != openSearchBasic && user != "":
		return errors.New("username applies to basic auth only")
	case in.Options.Auth == openSearchBasic && user == "":
		return errors.New("basic auth needs a username")
	case (user != "" || in.Options.Auth != "") && in.Headers["Authorization"] == "":
		return fmt.Errorf("%s auth needs a password or key (api_key)", auth)
	}
	return validateRemoteWriteAuth(user)
}

const (
	openSearchBasic  = "basic"
	openSearchAPIKey = "apikey"
	openSearchBearer = "bearer"
)

// openSearchScheme resolves the effective auth scheme of the options.
func openSearchScheme(o store.ExportOptions) string {
	switch {
	case o.Auth != "":
		return o.Auth
	case o.Username != "":
		return openSearchBasic
	}
	return openSearchAPIKey
}

func openSearchAuthHeaders(o store.ExportOptions, key string) map[string]string {
	v := "ApiKey " + key
	switch openSearchScheme(o) {
	case openSearchBasic:
		v = "Basic " + base64.StdEncoding.EncodeToString([]byte(o.Username+":"+key))
	case openSearchBearer:
		v = "Bearer " + key
	}
	return map[string]string{"Authorization": v}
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
		sum := sha256.Sum256([]byte(strings.Join([]string{r.App, r.Stream, at, strconv.FormatUint(r.Seq, 10), r.Message}, "\x00")))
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
				// Reasons can quote log content, so only a short prefix is stored.
				first = fmt.Sprintf("%d %s: %s", r.Status, r.Error.Type, truncateRunes(r.Error.Reason, bulkReasonLimit))
			}
		}
	}
	if len(out.Items) == 0 {
		return errors.New("opensearch reported errors without item results")
	}
	if failed == 0 {
		return nil
	}
	err := fmt.Errorf("opensearch rejected %d documents: %s", failed, first)
	if retry {
		return err
	}
	return permanent(err)
}
