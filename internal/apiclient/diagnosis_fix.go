package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DiagnosisFact is one piece of a cause's evidence; At is nil when unknown.
type DiagnosisFact struct {
	Source  string     `json:"source"`
	Excerpt string     `json:"excerpt"`
	At      *time.Time `json:"at,omitempty"`
}

// DiagnosisChange is one field edit a fix proposes, on the app resource's
// own JSON paths ("port", "health.readiness.path", "resources.memory_bytes",
// "env.NAME").
type DiagnosisChange struct {
	Field      string `json:"field"`
	From       string `json:"from"`
	To         string `json:"to"`
	NeedsInput bool   `json:"needs_input,omitempty"`
}

// DiagnosisFix is one remedy for a cause. Kind is "patch", "input" or
// "manual"; only the first two carry changes.
type DiagnosisFix struct {
	N        int               `json:"n"`
	Label    string            `json:"label"`
	Kind     string            `json:"kind"`
	Changes  []DiagnosisChange `json:"changes"`
	Hint     string            `json:"hint,omitempty"`
	Redeploy bool              `json:"redeploy,omitempty"`
}

// DiagnosisCause is one typed, evidence-backed reason for a failure.
type DiagnosisCause struct {
	Code        string          `json:"code"`
	Title       string          `json:"title"`
	Explanation string          `json:"explanation"`
	Confidence  string          `json:"confidence"`
	Evidence    []DiagnosisFact `json:"evidence"`
	Fixes       []DiagnosisFix  `json:"fixes"`
	Missing     []string        `json:"missing,omitempty"`
}

// FindDiagnosisFix returns fix number n across every cause.
func FindDiagnosisFix(d DiagnosisResource, n int) (DiagnosisFix, bool) {
	for _, c := range d.Causes {
		for _, f := range c.Fixes {
			if f.N == n {
				return f, true
			}
		}
	}
	return DiagnosisFix{}, false
}

// ErrFixStale means the app no longer holds the value the fix was computed
// from, so applying it could overwrite a newer edit.
var ErrFixStale = errors.New("app changed since the diagnosis, run it again")

// PreflightCheck is one preflight result.
type PreflightCheck struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
	Fix    string `json:"fix,omitempty"`
	// ImagePorts are the ports the image declares, set on the image check.
	ImagePorts []int `json:"image_ports,omitempty"`
}

// PreflightReport mirrors internal/preflight.Report.
type PreflightReport struct {
	Status string           `json:"status"`
	Checks []PreflightCheck `json:"checks"`
}

// PreflightApp calls POST /api/v1/apps/{name}/preflight. requiredEnv names
// variables the app must have set, since that set is not stored.
func (c *Client) PreflightApp(ctx context.Context, name string, requiredEnv []string) (PreflightReport, error) {
	var out PreflightReport
	body := map[string][]string{"required_env": requiredEnv}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/preflight", body, &out)
	return out, err
}

// NewAppPreflightRequest describes an app that does not exist yet.
type NewAppPreflightRequest struct {
	Name     string   `json:"name,omitempty"`
	NodeID   string   `json:"node_id,omitempty"`
	Image    string   `json:"image,omitempty"`
	Port     int      `json:"port,omitempty"`
	HostPort int      `json:"host_port,omitempty"`
	Domains  []string `json:"domains,omitempty"`
	EnvKeys  []string `json:"env_keys,omitempty"`
}

// PreflightNewApp calls POST /api/v1/preflight, the checks for an app before it is created.
func (c *Client) PreflightNewApp(ctx context.Context, req NewAppPreflightRequest) (PreflightReport, error) {
	var out PreflightReport
	err := c.do(ctx, http.MethodPost, "/api/v1/preflight", req, &out)
	return out, err
}

// ApplyDiagnosisFix applies a patch or input fix to the app through the
// ordinary GET then PUT path, so the caller's own permissions and the audit
// log apply. inputs supplies values for changes marked NeedsInput, keyed by
// field. It returns the fields changed. The app is round-tripped as raw JSON
// so fields this client does not model are never dropped. deployID is the attempt the
// fix was diagnosed for, empty for the latest.
func (c *Client) ApplyDiagnosisFix(ctx context.Context, name, deployID string, fix DiagnosisFix, inputs map[string]string, redeploy bool) ([]string, error) {
	if fix.Kind == "manual" || len(fix.Changes) == 0 {
		return nil, errors.New("this fix is manual: " + fix.Hint)
	}
	if err := c.recheckEnvFix(ctx, name, deployID, fix); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name), nil, &raw); err != nil {
		return nil, fmt.Errorf("apiclient: load app for fix: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var app map[string]any
	if err := dec.Decode(&app); err != nil {
		return nil, fmt.Errorf("apiclient: decode app for fix: %w", err)
	}
	fields, err := PatchAppMap(app, fix.Changes, inputs)
	if err != nil {
		return nil, err
	}
	// GET shows the serving image after a failed rollout, the desired one is pending_image.
	// The PUT omits image so the server keeps the stored one.
	image, _ := app["pending_image"].(string)
	if image == "" {
		image, _ = app["image"].(string)
	}
	delete(app, "image")
	var saved json.RawMessage
	if err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name), app, &saved); err != nil {
		return nil, fmt.Errorf("apiclient: save app fix: %w", err)
	}
	if redeploy && fix.Redeploy {
		if _, err := c.DeployApp(ctx, name, image, false); err != nil {
			return fields, fmt.Errorf("apiclient: fix applied but redeploy failed: %w", err)
		}
	}
	return fields, nil
}

// recheckEnvFix diagnoses again before a ready-made env value is written: a shared value
// added since is not on the app, and an app value would shadow it.
func (c *Client) recheckEnvFix(ctx context.Context, name, deployID string, fix DiagnosisFix) error {
	var ready []DiagnosisChange
	for _, ch := range fix.Changes {
		if strings.HasPrefix(ch.Field, "env.") && !ch.NeedsInput {
			ready = append(ready, ch)
		}
	}
	if len(ready) == 0 {
		return nil
	}
	now, err := c.DiagnoseApp(ctx, name, deployID)
	if err != nil {
		return fmt.Errorf("apiclient: check the fix again: %w", err)
	}
	for _, ch := range ready {
		if !offersChange(now, ch) {
			return fmt.Errorf("%w: %s is no longer suggested", ErrFixStale, ch.Field)
		}
	}
	return nil
}

func offersChange(d DiagnosisResource, ch DiagnosisChange) bool {
	for _, c := range d.Causes {
		for _, f := range c.Fixes {
			if slices.Contains(f.Changes, ch) {
				return true
			}
		}
	}
	return false
}

// PatchAppMap applies changes to a decoded app resource (numbers as
// json.Number). It refuses a change whose current value differs from From.
func PatchAppMap(app map[string]any, changes []DiagnosisChange, inputs map[string]string) ([]string, error) {
	var fields []string
	for _, ch := range changes {
		to := ch.To
		if ch.NeedsInput {
			v, ok := inputs[ch.Field]
			if !ok || v == "" {
				return nil, fmt.Errorf("a value is required for %s", ch.Field)
			}
			to = v
		}
		if err := patchField(app, ch, to); err != nil {
			return nil, err
		}
		fields = append(fields, ch.Field)
	}
	return fields, nil
}

func patchField(app map[string]any, ch DiagnosisChange, to string) error {
	switch {
	case ch.Field == "port":
		return setNumber(app, "port", ch.From, to)
	case ch.Field == "resources.memory_bytes":
		res, _ := app["resources"].(map[string]any)
		if res == nil {
			return fmt.Errorf("%w: no resources block", ErrFixStale)
		}
		return setNumber(res, "memory_bytes", ch.From, to)
	case ch.Field == "health.readiness.path":
		probe, ok := nested(app, "health", "readiness")
		if !ok {
			return fmt.Errorf("%w: no readiness probe configured", ErrFixStale)
		}
		if cur, _ := probe["path"].(string); cur != ch.From {
			return fmt.Errorf("%w: readiness path is %q", ErrFixStale, cur)
		}
		probe["path"] = to
		return nil
	case ch.Field == "command":
		if strings.TrimSpace(to) == "" {
			return errors.New("a start command is required")
		}
		if cur, _ := app["command"].([]any); len(cur) > 0 {
			return fmt.Errorf("%w: a start command is already set", ErrFixStale)
		}
		// Shell form so the user's own quoting and arguments work as typed.
		app["command"] = []any{"sh", "-c", to}
		return nil
	case strings.HasPrefix(ch.Field, "env."):
		key := strings.TrimPrefix(ch.Field, "env.")
		for _, source := range []string{"vault_env", "database_env"} {
			refs, _ := app[source].(map[string]any)
			if _, linked := refs[key]; linked {
				return fmt.Errorf("%w: %s now comes from %s", ErrFixStale, key, source)
			}
		}
		if att, _ := app["database_attachment"].(map[string]any); att["env_var"] == key {
			return fmt.Errorf("%w: %s now comes from database_attachment", ErrFixStale, key)
		}
		env, _ := app["env"].(map[string]any)
		if env == nil {
			env = map[string]any{}
			app["env"] = env
		}
		if cur, _ := env[key].(string); cur != ch.From {
			return fmt.Errorf("%w: %s changed since the diagnosis", ErrFixStale, key)
		}
		env[key] = to
		return nil
	}
	return fmt.Errorf("unsupported fix field %q", ch.Field)
}

func nested(m map[string]any, keys ...string) (map[string]any, bool) {
	cur := m
	for _, k := range keys {
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func setNumber(m map[string]any, key, from, to string) error {
	if from != "" {
		cur, _ := m[key].(json.Number)
		if cur.String() != from {
			return fmt.Errorf("%w: %s is %s", ErrFixStale, key, cur.String())
		}
	}
	if _, err := strconv.ParseInt(to, 10, 64); err != nil {
		return fmt.Errorf("invalid number %q for %s", to, key)
	}
	m[key] = json.Number(to)
	return nil
}
