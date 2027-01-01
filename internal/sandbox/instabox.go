package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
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
)

const (
	instaBoxBaseURL  = "https://api.instabox.sh"
	responseLimit    = 4 << 20
	callTimeout      = 40 * time.Second
	execSlack        = 30 * time.Second
	createWaitBudget = 60 * time.Second
	listPageSize     = "100"
	listPageCeiling  = 20
	errTextLimit     = 300
)

// InstaBox talks to one InstaBox account.
type InstaBox struct {
	base string
	key  string
	http *http.Client
}

// NewInstaBox builds an adapter; an empty base means the public API.
func NewInstaBox(base, key string) *InstaBox {
	// ref: 07ab78d6b4dc
	if base == "" {
		base = instaBoxBaseURL
	}
	// Redirects are not followed, so the key only ever reaches the configured host.
	return &InstaBox{base: strings.TrimRight(base, "/"), key: key, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// listBudget bounds a whole listing, not just each page; a variable so tests can shorten it.
var listBudget = 60 * time.Second

type call struct {
	method  string
	path    string
	body    any
	out     any
	headers map[string]string
	timeout time.Duration
	// idempotent adds the Idempotency-Key InstaBox requires on writes other than exec.
	idempotent bool
	// retry sends an idempotent write once more, with the same key, when the answer was lost.
	retry bool
}

func (c *InstaBox) do(ctx context.Context, in call) error {
	if in.timeout == 0 {
		in.timeout = callTimeout
	}
	var raw []byte
	if in.body != nil {
		b, err := json.Marshal(in.body)
		if err != nil {
			return fmt.Errorf("sandbox: encode request: %w", err)
		}
		raw = b
	}
	key := ""
	if in.idempotent {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return fmt.Errorf("sandbox: idempotency key: %w", err)
		}
		key = hex.EncodeToString(b[:])
	}
	err := c.send(ctx, in, raw, key)
	if in.retry && key != "" && errors.Is(err, ErrUnreachable) {
		first := err
		// A refused retry says nothing about the lost attempt, so the outcome stays unknown.
		if err = c.send(ctx, in, raw, key); err != nil && !errors.Is(err, ErrUnreachable) {
			err = fmt.Errorf("%w (an earlier attempt: %w)", err, first)
		}
	}
	return err
}

func (c *InstaBox) send(ctx context.Context, in call, payload []byte, key string) error {
	ctx, cancel := context.WithTimeout(ctx, in.timeout)
	defer cancel()
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, in.method, c.base+in.path, body)
	if err != nil {
		return fmt.Errorf("sandbox: build request: %w", ErrUnreachable)
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	for k, v := range in.headers {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, responseLimit+1))
	if err != nil || len(raw) > responseLimit {
		return fmt.Errorf("%w: unreadable or oversized answer", ErrUnreachable)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return c.apiError(res.StatusCode, raw, res.Header.Get("Retry-After"))
	}
	if in.out != nil {
		if err := json.Unmarshal(raw, in.out); err != nil {
			return fmt.Errorf("%w: unexpected answer", ErrUnreachable)
		}
	}
	return nil
}

// scrub removes the key from provider text before it can reach a response or a log.
func (c *InstaBox) scrub(s string) string {
	if c.key != "" {
		s = strings.ReplaceAll(s, c.key, "[redacted]")
	}
	if len(s) > errTextLimit {
		s = s[:errTextLimit]
	}
	return s
}

type instaError struct {
	Code              string `json:"code"`
	Message           string `json:"message"`
	RetryAfterSeconds int    `json:"retryAfterSeconds"`
}

// codeError maps the provider codes a person can act on; nil when the code is not one of them.
func (c *InstaBox) codeError(e instaError) error {
	out := &ProviderError{Code: e.Code, RetryAfter: e.RetryAfterSeconds}
	switch e.Code {
	case "card_required":
		out.Err = ErrCardRequired
	case "template_not_allowed":
		out.Err = ErrTemplateNotAllowed
	case "rate_limited":
		out.Err = ErrRateLimited
	case "concurrency_limit":
		out.Err = ErrConcurrency
	case "operation_conflict":
		out.Err = ErrConflict
	case "early_allowance_ended":
		out.Err = ErrAllowanceEnded
	case "quota_exceeded":
		out.Err, out.Detail = ErrQuota, c.scrub(e.Message)
	case "fork_unavailable":
		out.Err = ErrForkUnavailable
	default:
		return nil
	}
	return out
}

func (c *InstaBox) apiError(status int, raw []byte, retryAfter string) error {
	var body struct {
		Error instaError `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	e := body.Error
	if e.RetryAfterSeconds == 0 {
		e.RetryAfterSeconds, _ = strconv.Atoi(retryAfter)
	}
	if err := c.codeError(e); err != nil {
		return err
	}
	switch {
	case status == http.StatusUnauthorized:
		return ErrKeyRejected
	case status == http.StatusForbidden && e.Code == "missing_scope":
		return ErrForbidden
	case status == http.StatusNotFound:
		return ErrNotFound
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case status >= http.StatusInternalServerError || status < http.StatusBadRequest:
		return ErrUnreachable
	}
	return fmt.Errorf("%w: %s", ErrRejected, c.scrub(e.Code+" "+e.Message))
}

// boxState names InstaBox's suspend states the way a person says them.
func boxState(s string) string {
	switch s {
	case "suspended":
		return "paused"
	case "suspending":
		return "pausing"
	}
	return s
}

type instaMachine struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	State     string            `json:"state"`
	CreatedAt time.Time         `json:"createdAt"`
	DeleteAt  *time.Time        `json:"deleteAt"`
	Metadata  map[string]string `json:"metadata"`
}

func (m instaMachine) box() Box {
	b := Box{ID: m.ID, Name: m.Name, State: boxState(m.State), CreatedAt: m.CreatedAt, Managed: m.Metadata[ManagedKey] == ManagedValue}
	if m.DeleteAt != nil {
		b.DeleteAt = *m.DeleteAt
	}
	return b
}

// Verify checks the key and returns the account's login.
func (c *InstaBox) Verify(ctx context.Context) (string, error) {
	var me struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/me", out: &me}); err != nil {
		return "", err
	}
	return c.scrub(me.Login), nil
}

// Plan reads the account's plan and usage; fields the provider leaves out stay zero.
func (c *InstaBox) Plan(ctx context.Context) (Plan, error) {
	var me struct {
		CardRequired bool `json:"cardRequired"`
		Org          struct {
			Tier string `json:"tier"`
		} `json:"org"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/me", out: &me}); err != nil {
		return Plan{}, err
	}
	var u struct {
		Machines int `json:"machines"`
		Limits   struct {
			MaxMachines int `json:"maxMachines"`
			MachineSpec struct {
				VCPUs             int `json:"vcpus"`
				MemMiB            int `json:"memMiB"`
				PersistentDiskGiB int `json:"persistentDiskGiB"`
			} `json:"machineSpec"`
		} `json:"limits"`
		Cost struct {
			PeriodEnd    string  `json:"periodEnd"`
			CostUSD      float64 `json:"costUSD"`
			CreditsUSD   float64 `json:"creditsUSD"`
			RemainingUSD float64 `json:"remainingUSD"`
			Starts       struct {
				Windows []struct {
					Included int `json:"included"`
					Used     int `json:"used"`
				} `json:"windows"`
			} `json:"starts"`
		} `json:"cost"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/usage", out: &u}); err != nil {
		return Plan{}, err
	}
	spec := u.Limits.MachineSpec
	p := Plan{Tier: c.scrub(me.Org.Tier), CardRequired: me.CardRequired, BoxesInUse: u.Machines,
		MaxBoxes: u.Limits.MaxMachines, MaxBoxVCPUs: spec.VCPUs, MaxBoxMemMiB: spec.MemMiB, MaxBoxDiskGiB: spec.PersistentDiskGiB,
		CostUSD: u.Cost.CostUSD, CreditsUSD: u.Cost.CreditsUSD, RemainingUSD: u.Cost.RemainingUSD, PeriodEnd: c.scrub(u.Cost.PeriodEnd)}
	// The first window is the one shown.
	if w := u.Cost.Starts.Windows; len(w) > 0 {
		p.StartsIncl, p.StartsUsed = w[0].Included, w[0].Used
	}
	return p, nil
}

// List returns every box of the account, ours or not.
func (c *InstaBox) List(ctx context.Context) ([]Box, error) {
	ctx, cancel := context.WithTimeout(ctx, listBudget)
	defer cancel()
	out := []Box{}
	cursor := ""
	for range listPageCeiling {
		q := url.Values{"limit": {listPageSize}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Machines   []instaMachine `json:"machines"`
			NextCursor string         `json:"nextCursor"`
		}
		if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/machines?" + q.Encode(), out: &page}); err != nil {
			return nil, err
		}
		for _, m := range page.Machines {
			out = append(out, m.box())
		}
		if cursor = page.NextCursor; cursor == "" {
			return out, nil
		}
	}
	// A partial list would let the box limit be passed, so it is an error.
	return nil, fmt.Errorf("%w: too many boxes to list", ErrRejected)
}

// Get returns one box.
func (c *InstaBox) Get(ctx context.Context, id string) (Box, error) {
	var m instaMachine
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/machines/" + url.PathEscape(id), out: &m}); err != nil {
		return Box{}, err
	}
	return m.box(), nil
}

type instaOperation struct {
	ID        string      `json:"id"`
	MachineID string      `json:"machineId"`
	State     string      `json:"state"`
	Error     *instaError `json:"error"`
}

// Create asks for a box with a delete time and our tag, then waits a bounded time for it.
func (c *InstaBox) Create(ctx context.Context, spec CreateSpec) (Box, error) {
	body := map[string]any{"deleteAfterSeconds": spec.TTLSeconds, "metadata": map[string]string{ManagedKey: ManagedValue}}
	if spec.Name != "" {
		body["name"] = spec.Name
	}
	if spec.TemplateID != "" {
		body["templateId"] = spec.TemplateID
	}
	if spec.SnapshotID != "" {
		body["snapshotId"] = spec.SnapshotID
	}
	return c.start(ctx, "/v1/machines", body, spec.Name, spec.TTLSeconds)
}

// Fork copies a box's disks into a new box with our tag and its own delete time.
func (c *InstaBox) Fork(ctx context.Context, id string, spec ForkSpec) (Box, error) {
	body := map[string]any{"deleteAfterSeconds": spec.TTLSeconds, "metadata": map[string]string{ManagedKey: ManagedValue}}
	if spec.Name != "" {
		body["name"] = spec.Name
	}
	return c.start(ctx, "/v1/machines/"+url.PathEscape(id)+"/fork", body, spec.Name, spec.TTLSeconds)
}

// start sends a request that makes a box, then waits a bounded time for it.
func (c *InstaBox) start(ctx context.Context, path string, body map[string]any, name string, ttl int) (Box, error) {
	if err := ctx.Err(); err != nil {
		return Box{}, err
	}
	var op instaOperation
	// Once sent, the answer is awaited even if the caller leaves: a lost one could end in a second paid box.
	if err := c.do(context.WithoutCancel(ctx), call{method: http.MethodPost, path: path, body: body, out: &op, idempotent: true, retry: true}); err != nil {
		return Box{}, err
	}
	unclear := fmt.Errorf("%w: unexpected answer to the create, check the box list before trying again", ErrUnreachable)
	if op.MachineID == "" {
		return Box{}, unclear
	}
	pending := Box{ID: op.MachineID, Name: name, State: "creating", Managed: true,
		CreatedAt: time.Now().UTC(), DeleteAt: time.Now().UTC().Add(time.Duration(ttl) * time.Second)}
	op, ok := c.await(ctx, op)
	if !ok {
		// The create was accepted, so report the box rather than invite a second one.
		return pending, nil
	}
	switch op.State {
	case "queued", "running", "succeeded":
	case "failed":
		return Box{}, c.failed(op, "the box could not be created")
	default:
		return Box{}, unclear
	}
	b, err := c.Get(ctx, pending.ID)
	if err != nil {
		return pending, nil
	}
	return b, nil
}

// await follows an operation for a bounded time; false means it could not be read.
func (c *InstaBox) await(ctx context.Context, op instaOperation) (instaOperation, bool) {
	deadline := time.Now().Add(createWaitBudget)
	for (op.State == "queued" || op.State == "running") && time.Now().Before(deadline) {
		next := instaOperation{}
		if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/operations/" + url.PathEscape(op.ID) + "?wait=25s", out: &next}); err != nil {
			return op, false
		}
		op = next
	}
	return op, true
}

func (c *InstaBox) failed(op instaOperation, reason string) error {
	if op.Error != nil {
		if err := c.codeError(*op.Error); err != nil {
			return err
		}
		reason = c.scrub(op.Error.Code + " " + op.Error.Message)
	}
	return fmt.Errorf("%w: %s", ErrRejected, reason)
}

// Pause suspends a box, keeping its memory.
func (c *InstaBox) Pause(ctx context.Context, id string) (Box, error) {
	return c.change(ctx, id, "suspend", "pausing")
}

// Resume wakes a paused box.
func (c *InstaBox) Resume(ctx context.Context, id string) (Box, error) {
	return c.change(ctx, id, "resume", "resuming")
}

func (c *InstaBox) change(ctx context.Context, id, verb, pending string) (Box, error) {
	var op instaOperation
	if err := c.do(ctx, call{method: http.MethodPost, path: "/v1/machines/" + url.PathEscape(id) + "/" + verb, out: &op, idempotent: true, retry: true}); err != nil {
		return Box{}, err
	}
	if done, ok := c.await(ctx, op); ok && done.State == "failed" {
		return Box{}, c.failed(done, "the box could not "+verb)
	}
	b, err := c.Get(ctx, id)
	if err != nil {
		return Box{ID: id, State: pending}, nil
	}
	return b, nil
}

// Logs reads the end of a box's console and its recent operations.
func (c *InstaBox) Logs(ctx context.Context, id string, tail int) (Logs, error) {
	var r struct {
		State              string `json:"state"`
		Console            string `json:"console"`
		ConsoleTruncated   bool   `json:"consoleTruncated"`
		ConsoleUnavailable string `json:"consoleUnavailable"`
		Operations         []struct {
			Type      string      `json:"type"`
			State     string      `json:"state"`
			Trigger   string      `json:"trigger"`
			Error     *instaError `json:"error"`
			CreatedAt time.Time   `json:"createdAt"`
		} `json:"operations"`
	}
	path := "/v1/machines/" + url.PathEscape(id) + "/logs?tail=" + strconv.Itoa(tail)
	if err := c.do(ctx, call{method: http.MethodGet, path: path, out: &r}); err != nil {
		return Logs{}, err
	}
	if c.key != "" {
		r.Console = strings.ReplaceAll(r.Console, c.key, "[redacted]")
	}
	out := Logs{State: boxState(r.State), Console: r.Console, ConsoleTruncated: r.ConsoleTruncated,
		ConsoleUnavailable: c.scrub(r.ConsoleUnavailable), Operations: make([]Operation, 0, len(r.Operations))}
	for _, o := range r.Operations {
		op := Operation{Type: o.Type, State: o.State, Trigger: o.Trigger, CreatedAt: o.CreatedAt}
		if o.Error != nil {
			op.ErrorCode = c.scrub(o.Error.Code)
		}
		out.Operations = append(out.Operations, op)
	}
	return out, nil
}

// Tier returns the plan's name.
func (c *InstaBox) Tier(ctx context.Context) (string, error) {
	var me struct {
		Org struct {
			Tier string `json:"tier"`
		} `json:"org"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/me", out: &me}); err != nil {
		return "", err
	}
	return c.scrub(me.Org.Tier), nil
}

// Templates lists what the provider offers.
func (c *InstaBox) Templates(ctx context.Context) ([]Template, error) {
	var r struct {
		Templates []struct {
			ID          string `json:"id"`
			Version     string `json:"version"`
			Description string `json:"description"`
			OS          string `json:"os"`
			Default     bool   `json:"default"`
			Latest      bool   `json:"latest"`
			Creatable   *bool  `json:"creatable"`
			Hidden      bool   `json:"hidden"`
			Restricted  bool   `json:"restricted"`
		} `json:"templates"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/templates", out: &r}); err != nil {
		return nil, err
	}
	out := make([]Template, 0, len(r.Templates))
	for _, t := range r.Templates {
		// Older servers leave creatable out: anything not hidden can be created.
		creatable := !t.Hidden
		if t.Creatable != nil {
			creatable = *t.Creatable
		}
		out = append(out, Template{ID: t.ID, Version: t.Version, Description: c.scrub(t.Description), OS: t.OS,
			Default: t.Default, Latest: t.Latest, Creatable: creatable, Hidden: t.Hidden, Restricted: t.Restricted})
	}
	return out, nil
}

// Exec runs one shell command in the box.
func (c *InstaBox) Exec(ctx context.Context, id, command string, timeoutSeconds int) (ExecResult, error) {
	var r struct {
		Stdout    string `json:"stdout"`
		Stderr    string `json:"stderr"`
		ExitCode  int    `json:"exitCode"`
		TimedOut  bool   `json:"timedOut"`
		Truncated bool   `json:"truncated"`
	}
	err := c.do(ctx, call{method: http.MethodPost, path: "/v1/machines/" + url.PathEscape(id) + "/exec",
		body: map[string]any{"cmd": command, "timeoutSeconds": timeoutSeconds}, out: &r,
		timeout: time.Duration(timeoutSeconds)*time.Second + execSlack})
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Stdout: r.Stdout, Stderr: r.Stderr, ExitCode: r.ExitCode, TimedOut: r.TimedOut, Truncated: r.Truncated}, nil
}

// ExposePort publishes an HTTP port of the box.
func (c *InstaBox) ExposePort(ctx context.Context, id string, port int, access string) (Port, error) {
	var r struct {
		URL      string `json:"url"`
		Access   string `json:"access"`
		TokenURL string `json:"tokenUrl"`
	}
	if err := ctx.Err(); err != nil {
		return Port{}, err
	}
	// Once sent, the answer is awaited even if the caller leaves: it decides whether the port must be closed.
	err := c.do(context.WithoutCancel(ctx), call{method: http.MethodPost, path: "/v1/machines/" + url.PathEscape(id) + "/ports", idempotent: true, retry: true,
		body: map[string]any{"port": port, "protocol": "http", "access": access}, out: &r})
	if err != nil {
		return Port{}, err
	}
	return Port{URL: r.URL, Access: c.scrub(r.Access), TokenURL: r.TokenURL}, nil
}

// ClosePort unpublishes a port of the box.
func (c *InstaBox) ClosePort(ctx context.Context, id string, port int) error {
	return c.do(ctx, call{method: http.MethodDelete, path: "/v1/machines/" + url.PathEscape(id) + "/ports/" + strconv.Itoa(port), idempotent: true, retry: true})
}

// Delete removes the box.
func (c *InstaBox) Delete(ctx context.Context, id string) error {
	return c.do(ctx, call{method: http.MethodDelete, path: "/v1/machines/" + url.PathEscape(id), idempotent: true,
		headers: map[string]string{"X-Confirm-Delete": id}})
}

type instaSnapshot struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Status          string    `json:"status"`
	SourceMachineID string    `json:"sourceMachineId"`
	RootSizeBytes   int64     `json:"rootSizeBytes"`
	DataSizeBytes   int64     `json:"dataSizeBytes"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (c *InstaBox) snapshot(s instaSnapshot) Snapshot {
	return Snapshot{ID: s.ID, Name: c.scrub(s.Name), Status: c.scrub(s.Status), SourceBoxID: s.SourceMachineID,
		CreatedAt: s.CreatedAt, RootSizeBytes: s.RootSizeBytes, DataSizeBytes: s.DataSizeBytes}
}

// SaveSnapshot saves a box; a running one answers with a pending snapshot.
func (c *InstaBox) SaveSnapshot(ctx context.Context, box, name string) (Snapshot, error) {
	var s instaSnapshot
	if err := c.do(ctx, call{method: http.MethodPost, path: "/v1/machines/" + url.PathEscape(box) + "/snapshots",
		body: map[string]any{"name": name}, out: &s, idempotent: true, retry: true}); err != nil {
		return Snapshot{}, err
	}
	return c.snapshot(s), nil
}

// Snapshots lists the account's snapshots, oldest first.
func (c *InstaBox) Snapshots(ctx context.Context) ([]Snapshot, error) {
	var r struct {
		Snapshots []instaSnapshot `json:"snapshots"`
	}
	if err := c.do(ctx, call{method: http.MethodGet, path: "/v1/snapshots", out: &r}); err != nil {
		return nil, err
	}
	out := make([]Snapshot, 0, len(r.Snapshots))
	for _, s := range r.Snapshots {
		out = append(out, c.snapshot(s))
	}
	return out, nil
}

// DeleteSnapshot removes a snapshot; boxes made from it stay.
func (c *InstaBox) DeleteSnapshot(ctx context.Context, id string) error {
	return c.do(ctx, call{method: http.MethodDelete, path: "/v1/snapshots/" + url.PathEscape(id), idempotent: true,
		headers: map[string]string{"X-Confirm-Delete": id}})
}
