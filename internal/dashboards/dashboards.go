// Package dashboards defines the portable custom dashboard document, its JSON Schema and the starter templates.
package dashboards

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Version is the document format version; export files carry it so imports can reject newer formats.
const Version = 1

// Dashboard scopes, target kinds and widget types, matching schema.json.
const (
	ScopeUser   = "user"
	ScopeShared = "shared"

	TargetApp      = "app"
	TargetDatabase = "database"
	TargetNode     = "node"

	WidgetMetricChart    = "metric_chart"
	WidgetRequestPcts    = "request_percentiles"
	WidgetErrorRate      = "error_rate"
	WidgetLogTail        = "log_tail"
	WidgetDeployTimeline = "deploy_timeline"
	WidgetResourceCounts = "resource_counts"
	WidgetCost           = "cost"
	WidgetAlertStatus    = "alert_status"
	WidgetNodeCapacity   = "node_capacity"
	WidgetLink           = "link"

	// Fleet-wide types read the whole fleet, so they take no target.
	WidgetFleetHealth    = "fleet_health"
	WidgetFleetTraffic   = "fleet_traffic"
	WidgetTopApps        = "top_apps"
	WidgetDeployActivity = "deploy_activity"
	WidgetFleetCapacity  = "fleet_capacity"
	WidgetAttention      = "attention"
	WidgetFleetMap       = "fleet_map"
	WidgetQuietApps      = "quiet_apps"
	WidgetUpNext         = "up_next"

	// Cluster types read every connected Kubernetes cluster, so they take no target either.
	WidgetClusterHealth    = "cluster_health"
	WidgetClusterNodes     = "cluster_nodes"
	WidgetClusterWorkloads = "cluster_workloads"
	WidgetRolloutActivity  = "rollout_activity"
	WidgetAppsOnClusters   = "apps_on_clusters"

	// Summary types read one fleet summary endpoint each and take no target.
	WidgetBackupsSummary   = "backups_summary"
	WidgetSecuritySummary  = "security_summary"
	WidgetSLOSummary       = "slo_summary"
	WidgetCloudSummary     = "cloud_summary"
	WidgetSecurityFindings = "security_findings"
	WidgetCertsExpiring    = "certs_expiring"
	WidgetBackupRuns       = "backup_runs"
	WidgetCloudResources   = "cloud_resources"
	// WidgetSavedQuery charts a saved database query: query is its id, metric the chart style.
	WidgetSavedQuery = "saved_query"
)

// Target names the app, database or node a widget reads from.
type Target struct {
	Kind string `json:"kind" yaml:"kind"`
	Name string `json:"name" yaml:"name"`
}

// Widget is one tile on the dashboard grid.
type Widget struct {
	ID     string  `json:"id" yaml:"id"`
	Type   string  `json:"type" yaml:"type"`
	Title  string  `json:"title,omitempty" yaml:"title,omitempty"`
	Size   string  `json:"size" yaml:"size"`
	Target *Target `json:"target,omitempty" yaml:"target,omitempty"`
	Metric string  `json:"metric,omitempty" yaml:"metric,omitempty"`
	Query  string  `json:"query,omitempty" yaml:"query,omitempty"`
	URL    string  `json:"url,omitempty" yaml:"url,omitempty"`
}

// Pack records where a imported board came from; stored, not enforced yet.
type Pack struct {
	ID      string `json:"id" yaml:"id"`
	Version string `json:"version" yaml:"version"`
}

// Doc is the exportable body of a dashboard.
type Doc struct {
	Version        int      `json:"version" yaml:"version"`
	Name           string   `json:"name" yaml:"name"`
	Description    string   `json:"description,omitempty" yaml:"description,omitempty"`
	TimeRange      string   `json:"time_range,omitempty" yaml:"time_range,omitempty"`
	RefreshSeconds int      `json:"refresh_seconds,omitempty" yaml:"refresh_seconds,omitempty"`
	Requires       []string `json:"requires,omitempty" yaml:"requires,omitempty"`
	RequiresAny    []string `json:"requires_any,omitempty" yaml:"requires_any,omitempty"`
	Pack           *Pack    `json:"pack,omitempty" yaml:"pack,omitempty"`
	Widgets        []Widget `json:"widgets" yaml:"widgets"`
}

// allowedTargets lists the target kinds each widget type can read from; types absent here take no target.
var allowedTargets = map[string][]string{
	WidgetMetricChart:    {TargetApp, TargetDatabase, TargetNode},
	WidgetRequestPcts:    {TargetApp},
	WidgetErrorRate:      {TargetApp},
	WidgetLogTail:        {TargetApp},
	WidgetDeployTimeline: {TargetApp},
	WidgetAlertStatus:    {TargetApp},
	WidgetNodeCapacity:   {TargetNode},
	WidgetSavedQuery:     {TargetDatabase},
}

//go:embed schema.json
var schemaJSON []byte

var (
	schemaOnce sync.Once
	schema     *jsonschema.Schema
	schemaErr  error
)

func compiled() (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
		if err != nil {
			schemaErr = fmt.Errorf("dashboards: parse schema: %w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("dashboard.json", doc); err != nil {
			schemaErr = fmt.Errorf("dashboards: add schema: %w", err)
			return
		}
		schema, schemaErr = c.Compile("dashboard.json")
	})
	return schema, schemaErr
}

// ErrInvalid wraps every validation failure so callers can answer 400.
var ErrInvalid = errors.New("invalid dashboard")

// Parse decodes and validates an exported dashboard document in JSON or YAML, capped at DefaultImportMaxBytes.
func Parse(raw []byte) (Doc, error) { return ParseLimit(raw, DefaultImportMaxBytes) }

// ParseLimit is Parse with an explicit size cap in bytes.
func ParseLimit(raw []byte, maxBytes int) (Doc, error) {
	if len(raw) > maxBytes {
		return Doc{}, fmt.Errorf("%w: document is larger than %d bytes", ErrInvalid, maxBytes)
	}
	if !looksLikeJSON(raw) {
		conv, err := yamlToJSON(raw)
		if err != nil {
			return Doc{}, err
		}
		raw = conv
	}
	sch, err := compiled()
	if err != nil {
		return Doc{}, err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return Doc{}, fmt.Errorf("%w: not valid JSON", ErrInvalid)
	}
	if err := sch.Validate(inst); err != nil {
		return Doc{}, fmt.Errorf("%w: %s", ErrInvalid, firstSchemaIssue(err))
	}
	var d Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		return Doc{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := d.checkWidgets(); err != nil {
		return Doc{}, err
	}
	return d, nil
}

func firstSchemaIssue(err error) string {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err.Error()
	}
	var msg string
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		if msg != "" {
			return
		}
		if u.Error != nil && len(u.Errors) == 0 {
			loc := strings.Trim(strings.ReplaceAll(u.InstanceLocation, "/", "."), ".")
			if loc == "" {
				loc = "document"
			}
			msg = loc + ": " + u.Error.String()
			return
		}
		for _, c := range u.Errors {
			walk(c)
		}
	}
	walk(*ve.BasicOutput())
	if msg == "" {
		return "does not match the dashboard schema"
	}
	return msg
}

// Validate checks an in-memory document the same way Parse checks a file.
func (d Doc) Validate() error {
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("dashboards: encode: %w", err)
	}
	_, err = Parse(raw)
	return err
}

func (d Doc) checkWidgets() error {
	seen := make(map[string]bool, len(d.Widgets))
	for i, w := range d.Widgets {
		if seen[w.ID] {
			return fmt.Errorf("%w: widgets.%d: duplicate id %q", ErrInvalid, i, w.ID)
		}
		seen[w.ID] = true
		if w.Type == WidgetLink {
			if err := checkLink(w); err != nil {
				return fmt.Errorf("%w: widgets.%d: %w", ErrInvalid, i, err)
			}
			continue
		}
		kinds, needs := allowedTargets[w.Type]
		if !needs {
			continue
		}
		if w.Target == nil {
			return fmt.Errorf("%w: widgets.%d: %s needs a target", ErrInvalid, i, w.Type)
		}
		allowed := false
		for _, k := range kinds {
			allowed = allowed || k == w.Target.Kind
		}
		if !allowed {
			return fmt.Errorf("%w: widgets.%d: %s cannot read from a %s", ErrInvalid, i, w.Type, w.Target.Kind)
		}
		if w.Type == WidgetMetricChart && w.Metric == "" {
			return fmt.Errorf("%w: widgets.%d: metric_chart needs a metric", ErrInvalid, i)
		}
		if w.Type == WidgetSavedQuery && w.Query == "" {
			return fmt.Errorf("%w: widgets.%d: saved_query needs a query", ErrInvalid, i)
		}
	}
	return nil
}

// checkLink keeps a link widget to a titled http or https address, so a shared dashboard cannot carry script or data URLs.
func checkLink(w Widget) error {
	if strings.TrimSpace(w.Title) == "" {
		return errors.New("link needs a title")
	}
	u, err := url.Parse(w.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("link needs an http or https address")
	}
	return nil
}
