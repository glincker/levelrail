package api

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

//go:embed queue_retry.js
var queueRetryScript string

const (
	auditActionQueueRetry = "apps.queue.retry"
	queueRetryNameMax     = 256
	queueRetryCapMax      = 1000
	// Read by queue_retry.js.
	queueRetryCAEnv      = "LR_QUEUE_CA"
	queueRetryTLSNameEnv = "LR_QUEUE_TLS_NAME"
)

type appQueueRetryRequest struct {
	JobID   string `json:"job_id"`
	All     bool   `json:"all"`
	Prefix  string `json:"prefix"`
	Preview bool   `json:"preview"`
}

type appQueueRetryResource struct {
	Preview       bool     `json:"preview"`
	RunID         string   `json:"run_id,omitempty"`
	Database      string   `json:"database"`
	Queue         string   `json:"queue"`
	Prefix        string   `json:"prefix"`
	All           bool     `json:"all"`
	Cap           int      `json:"cap"`
	ConnectionEnv []string `json:"connection_env"`
	Command       []string `json:"command"`
}

func queueRetryCap() int {
	// ref: a96f6b1a7ec9
	return min(max(envInt("APP_QUEUES_RETRY_CAP", 100), 1), queueRetryCapMax)
}

// queueConnectionEnv names the app's variables that reach database: a url, or else host and its siblings.
// The result is the argument list url, host, port, username, password, empty where absent.
func queueConnectionEnv(svc *store.DesiredService, database string) (args, used []string) {
	refs := databaseEnvRefs(svc)
	names := make([]string, 0, len(refs))
	for name := range refs {
		names = append(names, name)
	}
	slices.Sort(names)
	byField := map[string]string{}
	for _, name := range names {
		if ref := refs[name]; ref.Database == database && byField[ref.Field] == "" {
			byField[ref.Field] = name
		}
	}
	fields := []string{"url"}
	if byField["url"] == "" {
		if byField["host"] == "" {
			return nil, nil
		}
		fields = []string{"host", "port", "username", "password"}
	}
	for _, f := range fields {
		if byField[f] != "" {
			used = append(used, byField[f])
		}
	}
	return []string{byField["url"], byField["host"], byField["port"], byField["username"], byField["password"]}, used
}

// queueTLSEnv gives the job d's certificate, its own trust anchor, when the app's connection uses TLS.
// The certificate is public; the key is never read here.
func (rt *Router) queueTLSEnv(ctx context.Context, d *store.DesiredDatabase) (map[string]string, error) {
	if rt.secrets == nil || !database.SupportsTLS(d.Engine) || rt.databaseTLSOptional(ctx, d.Name) {
		return nil, nil
	}
	if err := secrets.AppNamespace(d.Name); err != nil {
		return nil, fmt.Errorf("api: queue job certificate of %q: %w", d.Name, err)
	}
	exists, err := rt.secrets.Exists(ctx, d.Name, database.TLSCertEnvKey)
	if err != nil || !exists {
		return nil, err
	}
	ca, err := rt.secrets.Resolve(ctx, d.Name, database.TLSCertEnvKey)
	if err != nil {
		return nil, err
	}
	return map[string]string{queueRetryCAEnv: ca, queueRetryTLSNameEnv: database.ContainerName(d.Name)}, nil
}

// handleAppQueueRetry retries failed jobs by running the app's installed BullMQ as a one-off job.
// It never writes queue keys itself, and takes the same access as running a one-off command.
func (rt *Router) handleAppQueueRetry(w http.ResponseWriter, r *http.Request) {
	oneShotInit()
	req, ok := decodeJSON[appQueueRetryRequest](w, r, 1<<16)
	if !ok {
		return
	}
	dbName, queue := r.PathValue("database"), r.PathValue("queue")
	if req.Prefix == "" {
		req.Prefix = queuesDefaultPrefix
	}
	if req.All == (req.JobID != "") {
		writeError(w, http.StatusBadRequest, "send exactly one of job_id or all")
		return
	}
	if len(req.JobID) > queueRetryNameMax || len(req.Prefix) > queueRetryNameMax || len(queue) > queueRetryNameMax {
		writeError(w, http.StatusBadRequest, "job_id, prefix and queue may be at most 256 bytes")
		return
	}
	app := r.PathValue("name")
	if !rt.authorizeOneShot(w, r, app) {
		return
	}
	svc, ok := rt.loadQueueApp(w, r)
	if !ok {
		return
	}
	managed, _, err := rt.appQueueDatabases(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: queue retry: load databases failed", err, slog.String("name", app))
		return
	}
	if managed[dbName] == nil || !rt.stillAuthorized(r.Context(), r, AbilityRead, dbauthz.ResourcePrefix+dbName) {
		writeError(w, http.StatusNotFound, "no readable queue database of that name is linked to this app")
		return
	}
	connArgs, used := queueConnectionEnv(svc, dbName)
	if connArgs == nil {
		writeCodedError(w, http.StatusConflict, "no_connection_env", "the app gets no url or host variable from this database")
		return
	}
	mode, limit := "one", queueRetryCap()
	if req.All {
		mode = "all"
	}
	command := append([]string{"node", "-e", queueRetryScript, "--", mode, req.Prefix, queue, req.JobID, strconv.Itoa(limit)}, connArgs...)
	out := appQueueRetryResource{
		Preview: req.Preview, Database: dbName, Queue: queue, Prefix: req.Prefix, All: req.All,
		Cap: limit, ConnectionEnv: used, Command: command,
	}
	if req.Preview {
		writeJSON(w, http.StatusOK, out)
		return
	}
	env, err := rt.queueTLSEnv(r.Context(), managed[dbName])
	if err != nil {
		rt.internalError(w, "api: queue retry: load database certificate failed", err, slog.String("name", app))
		return
	}
	// Never rerun on failure: a second attempt would retry more jobs.
	noBackoff := 0
	job, ok := rt.startOneShot(w, r, oneShotRequest{App: app, Command: command, BackoffLimit: &noBackoff, Env: env}, nil)
	if !ok {
		return
	}
	out.RunID = job.ID
	rt.auditQueueRetry(r, app, fmt.Sprintf("app=%s database=%s queue=%q mode=%s job_run=%s", app, dbName, queue, mode, job.ID))
	writeJSON(w, http.StatusAccepted, out)
}

func (rt *Router) auditQueueRetry(r *http.Request, app, detail string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: queue retry audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: http.MethodPost, Path: r.URL.Path, StatusCode: http.StatusAccepted,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: auditActionQueueRetry, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: queue retry audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}
