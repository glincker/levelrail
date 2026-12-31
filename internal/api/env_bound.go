package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	boundSourceDatabase = "database"
	boundSourceBucket   = "bucket"
	envTypeBound        = "bound"

	// headerExportStepUp marks an export that masked a database only because no step-up was given.
	headerExportStepUp = "X-Step-Up-Required"

	auditActionBucketRevealed = "storage_bucket.key_revealed"
	bucketRotateKeyPattern    = "POST /api/v1/storage/buckets/{id}/rotate-key"
)

// boundEnvEntry is one variable injected at container start from a database link or bucket binding.
type boundEnvEntry struct {
	Key        string `json:"key"`
	Source     string `json:"source"`
	SourceName string `json:"source_name"`
	Field      string `json:"field"`
	Value      string `json:"value,omitempty"`
	Masked     bool   `json:"masked"`
	// note says why a value stayed masked although a reveal was asked for.
	note     string
	bucketID string
}

func (e *boundEnvEntry) showsDatabaseSecret() bool {
	return e.Source == boundSourceDatabase && !e.Masked && isSecretDatabaseField(e.Field)
}

type revealDecision struct {
	ok   bool
	note string
}

// boundReveal says which secret values may be shown, by database name and bucket id. The zero value
// shows none and a source absent here stays masked, so a caller must decide per source.
type boundReveal struct {
	buckets   map[string]revealDecision
	databases map[string]revealDecision
}

func isSecretDatabaseField(field string) bool {
	return field == "password" || field == "url" || field == "read_url"
}

func isSecretBucketSuffix(suffix string) bool {
	return suffix == "ACCESS_KEY_ID" || suffix == "SECRET_ACCESS_KEY"
}

// boundEnvEntries lists the injected variables of svc. Secret values are blank and Masked unless
// reveal covers them; a value that cannot be resolved here stays masked.
func (rt *Router) boundEnvEntries(ctx context.Context, svc *store.DesiredService, reveal boundReveal) []boundEnvEntry {
	out := []boundEnvEntry{}
	for key, ref := range databaseEnvRefs(svc) {
		e := boundEnvEntry{Key: key, Source: boundSourceDatabase, SourceName: ref.Database, Field: ref.Field}
		value, ok := rt.boundDatabaseValue(ctx, ref, reveal.databases[ref.Database].ok)
		e.Value, e.Masked = value, !ok
		if isSecretDatabaseField(ref.Field) {
			e.note = reveal.databases[ref.Database].note
		}
		out = append(out, e)
	}
	if rt.storage != nil && rt.storage.Buckets != nil {
		bindings, err := rt.storage.Buckets.ListStorageBucketBindings(ctx, svc.Name)
		if err != nil {
			rt.logger.Warn("api: bound env: list bucket bindings failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		}
		for _, b := range bindings {
			out = append(out, rt.boundBucketEntries(ctx, b, reveal.buckets[b.Bucket.ID])...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// databaseEnvRefs is every database variable of svc, the legacy attachment included.
func databaseEnvRefs(svc *store.DesiredService) map[string]store.DatabaseEnvRef {
	refs := make(map[string]store.DatabaseEnvRef, len(svc.DatabaseEnv)+1)
	for k, ref := range svc.DatabaseEnv {
		refs[k] = ref
	}
	if att := svc.DatabaseAttachment; att != nil {
		refs[att.EnvVar] = store.DatabaseEnvRef{Database: att.DatabaseName, Field: att.Field}
	}
	return refs
}

// revealedBoundEntries lists svc's injected variables with every secret the caller may also reveal at
// its source. The rest stay masked with a note. It writes the refusal itself when a sent proof is wrong.
func (rt *Router) revealedBoundEntries(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, actor envAuditActor, proof *stepUpProof) ([]boundEnvEntry, bool) {
	databases, err := rt.databaseRevealDecisions(r, svc)
	if err != nil {
		rt.internalError(w, "api: export env: authorize linked databases", err, slog.String("name", svc.Name))
		return nil, false
	}
	buckets, names, err := rt.bucketRevealDecisions(r, svc)
	if err != nil {
		rt.internalError(w, "api: export env: authorize bound buckets", err, slog.String("name", svc.Name))
		return nil, false
	}
	userID, err := rt.requireDatabaseStepUp(w, r, svc.Name, databases, actor, proof)
	if err != nil {
		writeStepUpError(w, err)
		return nil, false
	}
	bound := rt.boundEnvEntries(r.Context(), svc, boundReveal{buckets: buckets, databases: databases})
	rt.limitDatabaseReveals(bound, userID)
	rt.auditBoundReveals(r, bound, userID, names)
	return bound, true
}

// databaseRevealDecisions answers, per linked database whose secret svc carries, whether r could
// also call that database's own credentials reveal.
func (rt *Router) databaseRevealDecisions(r *http.Request, svc *store.DesiredService) (map[string]revealDecision, error) {
	out := map[string]revealDecision{}
	for _, ref := range databaseEnvRefs(svc) {
		if _, done := out[ref.Database]; done || !isSecretDatabaseField(ref.Field) {
			continue
		}
		ok, err := rt.mayRevealDatabase(r, ref.Database)
		if err != nil {
			return nil, err
		}
		d := revealDecision{ok: ok}
		if !ok {
			d.note = "you may not reveal the credentials of database " + ref.Database
		}
		out[ref.Database] = d
	}
	return out, nil
}

// bucketRevealDecisions answers, per bucket id bound to svc, whether r may read its keys, plus the bucket names.
func (rt *Router) bucketRevealDecisions(r *http.Request, svc *store.DesiredService) (map[string]revealDecision, map[string]string, error) {
	out, names := map[string]revealDecision{}, map[string]string{}
	if rt.storage == nil || rt.storage.Buckets == nil {
		return out, names, nil
	}
	bindings, err := rt.storage.Buckets.ListStorageBucketBindings(r.Context(), "")
	if err != nil {
		return nil, nil, fmt.Errorf("list bucket bindings: %w", err)
	}
	apps := bucketAppsByID(bindings)
	for _, b := range bindings {
		if _, done := out[b.Bucket.ID]; done || b.AppName != svc.Name {
			continue
		}
		ok, err := rt.mayRevealBucket(r, b.Bucket, apps[b.Bucket.ID])
		if err != nil {
			return nil, nil, err
		}
		d := revealDecision{ok: ok}
		if !ok {
			d.note = "you may not reveal the access keys of bucket " + b.Bucket.Name
		}
		out[b.Bucket.ID], names[b.Bucket.ID] = d, b.Bucket.Name
	}
	return out, names, nil
}

// mayRevealBucket asks for the right that manages the bucket's key: write:sensitive on every app that
// shares it. A bucket on a storage destination carries that destination's instance wide key.
func (rt *Router) mayRevealBucket(r *http.Request, b store.StorageBucket, apps []bucketAppRef) (bool, error) {
	ok, err := rt.bucketAllowed(r, apps, AbilityWriteSensitive)
	if err != nil {
		return false, fmt.Errorf("authorize bucket reveal: %w", err)
	}
	if ok && b.BackendBucket == "" {
		if ok, err = rt.callerIsInstanceMember(r); err != nil {
			return false, fmt.Errorf("authorize bucket reveal: %w", err)
		}
	}
	if !ok {
		return false, nil
	}
	return rt.agentMayReveal(r, AbilityWriteSensitive, bucketRotateKeyPattern, "{id}", b.ID, "")
}

// requireDatabaseStepUp holds linked databases to the direct reveal's step-up: the reveal policy cannot
// waive it. Databases without one turn into masked entries, and a response header tells the dashboard to
// ask. It returns the user the reveal limit counts.
func (rt *Router) requireDatabaseStepUp(w http.ResponseWriter, r *http.Request, app string, databases map[string]revealDecision, actor envAuditActor, proof *stepUpProof) (string, error) {
	userID := actor.id
	if actor.kind == envAuditActorToken {
		raw, _ := bearerToken(r)
		rec, err := rt.lookupBearerToken(r.Context(), raw)
		if err != nil {
			return "", fmt.Errorf("load token owner: %w", err)
		}
		userID = rec.OwnerUserID
	}
	if actor.method != stepUpMethodPolicy {
		return userID, nil
	}
	proven := rt.hasStepUpGrant(r, actor, stepUpActionExport, app)
	for name, d := range databases {
		if !d.ok || proven || rt.hasStepUpGrant(r, actor, stepUpActionManage, dbRevealStepUpApp+":"+name) {
			continue
		}
		if !proof.empty() {
			if err := rt.verifyPasswordProof(r, userID, *proof); err != nil {
				return "", err
			}
			proven = true
			continue
		}
		w.Header().Set(headerExportStepUp, "true")
		databases[name] = revealDecision{note: "confirm it's you (send step_up) to reveal the credentials of database " + name}
	}
	return userID, nil
}

func (rt *Router) hasStepUpGrant(r *http.Request, actor envAuditActor, action, scopeApp string) bool {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || actor.kind != envAuditActorSession {
		return false
	}
	_, ok := rt.envProtect.grants.check(c.Value, actor.id, action, scopeApp, time.Now())
	return ok
}

// limitDatabaseReveals spends one unit of the direct reveal's per minute limit per database shown and
// masks the databases over it. bound is sorted, so the same databases win each time.
func (rt *Router) limitDatabaseReveals(bound []boundEnvEntry, userID string) {
	allowed := map[string]bool{}
	for i := range bound {
		b := &bound[i]
		if !b.showsDatabaseSecret() {
			continue
		}
		ok, seen := allowed[b.SourceName]
		if !seen {
			ok, _ = rt.dbRevealLimit.allow(userID)
			allowed[b.SourceName] = ok
		}
		if !ok {
			b.Value, b.Masked = "", true
			b.note = "the per minute limit for revealing database credentials is reached, try again later for database " + b.SourceName
		}
	}
}

// mayRevealDatabase mirrors the gate on POST /databases/{name}/credentials/reveal for a caller whose
// step-up already passed: root on the database (deny, visibility and team included) and the agent limits.
func (rt *Router) mayRevealDatabase(r *http.Request, name string) (bool, error) {
	denied, err := rt.firstDeniedRef(r, AbilityRoot, []resourceRef{databaseRef(name)})
	if err != nil {
		return false, fmt.Errorf("authorize database reveal: %w", err)
	}
	if denied != nil || name == "" {
		return false, nil
	}
	return rt.agentMayReveal(r, AbilityRoot, dbRevealPattern, "{name}", name, "database")
}

// agentMayReveal applies the agent limits a direct call to pattern would meet. Other callers pass.
func (rt *Router) agentMayReveal(r *http.Request, ability, pattern, param, id, kind string) (bool, error) {
	rec, isToken := r.Context().Value(tokenIdentityKey{}).(*store.APIToken)
	if !isToken || rec == nil {
		return true, nil
	}
	// An allow policy never lifts an agent above its capped abilities.
	if rec.AgentID != "" && !hasAbility(rec.Abilities, ability) {
		return false, nil
	}
	if rec.AgentName == "" || rt.aiControl == nil {
		return true, nil
	}
	req := agentRequest{Ability: ability, Method: http.MethodPost, Pattern: pattern, Path: strings.Replace(routePath(pattern), param, id, 1)}
	if kind != "" {
		req.ResourceKind, req.ResourceName = kind, id
	}
	reason, err := rt.agentAccessRefusal(r.Context(), rec, req)
	if err != nil {
		return false, fmt.Errorf("authorize agent reveal: %w", err)
	}
	return reason == "", nil
}

// auditBoundReveals writes one audit row per database and per bucket whose secret is in bound.
func (rt *Router) auditBoundReveals(r *http.Request, bound []boundEnvEntry, userID string, bucketNames map[string]string) {
	databases, buckets := map[string]bool{}, map[string]bool{}
	for i := range bound {
		b := &bound[i]
		switch {
		case b.showsDatabaseSecret() && !databases[b.SourceName]:
			databases[b.SourceName] = true
			rt.recordDBRevealAudit(r, b.SourceName, userID)
		case b.bucketID != "" && !b.Masked && isSecretBucketSuffix(b.Field) && !buckets[b.bucketID]:
			buckets[b.bucketID] = true
			rt.auditStorage(r, auditActionBucketRevealed, http.StatusOK, map[string]string{"bucket_id": b.bucketID, "name": bucketNames[b.bucketID]})
		}
	}
}

// boundDatabaseValue returns the value and whether it may be shown.
func (rt *Router) boundDatabaseValue(ctx context.Context, ref store.DatabaseEnvRef, reveal bool) (string, bool) {
	if isSecretDatabaseField(ref.Field) && !reveal {
		return "", false
	}
	if ref.Login != "" && (ref.Field == "username" || ref.Field == "password" || ref.Field == "url") {
		return rt.boundLoginValue(ctx, ref)
	}
	d, external, err := rt.lookupAppDatabase(ctx, ref.Database)
	if err != nil || external {
		return "", false
	}
	switch ref.Field {
	case "database", "username":
		return d.Name, true
	case "host":
		return database.ContainerName(d.Name), d.NodeID == ""
	case "port":
		p, ok := database.ContainerPort(d.Engine)
		return strconv.Itoa(p), ok && d.NodeID == ""
	case "password":
		if rt.secrets == nil {
			return "", false
		}
		if database.SupportsRedisPassword(d.Engine) {
			return rt.boundRedisPassword(ctx, d.Name)
		}
		key, ok := database.PasswordSecretKey(d.Engine)
		if !ok {
			return "", false
		}
		v, err := rt.secrets.Resolve(ctx, d.Name, key)
		return v, err == nil
	case "url":
		return rt.boundDatabaseURL(ctx, d)
	}
	return "", false
}

// boundDatabaseURL only resolves for same-node, TLS-free password databases; anything else resolves at container start.
func (rt *Router) boundDatabaseURL(ctx context.Context, d *store.DesiredDatabase) (string, bool) {
	if d.NodeID != "" || rt.secrets == nil || rt.meshZone != "" || rt.databaseTLSEnabled(ctx, *d) {
		return "", false
	}
	key, ok := database.PasswordSecretKey(d.Engine)
	port, okPort := database.ContainerPort(d.Engine)
	if okPort && database.SupportsRedisPassword(d.Engine) {
		pw, found := rt.boundRedisPassword(ctx, d.Name)
		if !found {
			return "", false
		}
		u := url.URL{Scheme: "redis", Host: database.ContainerName(d.Name) + ":" + strconv.Itoa(port)}
		if pw != "" {
			u.User = url.UserPassword("", pw)
		}
		return u.String(), true
	}
	if !ok || !okPort || store.IsRedisFamily(d.Engine) || d.Engine == store.EngineMemcached || d.Engine == store.EngineDynamoDB || d.Engine == store.EngineNATS || d.Engine == store.EngineRabbitMQ || store.IsSearchEngine(d.Engine) {
		return "", false
	}
	pw, err := rt.secrets.Resolve(ctx, d.Name, key)
	if err != nil {
		return "", false
	}
	u := url.URL{Scheme: database.ClientScheme(d.Engine), User: url.UserPassword(d.Name, pw), Host: database.ContainerName(d.Name) + ":" + strconv.Itoa(port), Path: "/" + d.Name}
	if d.Engine == store.EngineDocumentDB {
		u.RawQuery = database.DocumentDBClientQuery
	}
	if d.Engine == store.EngineMongoDB {
		u.RawQuery = "authSource=admin"
	}
	return u.String(), true
}

// boundRedisPassword is "" and shown for a database created without a password, as the app sees it.
func (rt *Router) boundRedisPassword(ctx context.Context, dbName string) (string, bool) {
	if secrets.AppNamespace(dbName) != nil {
		return "", false
	}
	exists, err := rt.secrets.Exists(ctx, dbName, database.RedisPasswordEnvKey)
	if err != nil || !exists {
		return "", err == nil
	}
	v, err := rt.secrets.Resolve(ctx, dbName, database.RedisPasswordEnvKey)
	return v, err == nil
}

// boundBucketEntries keeps the key masked unless the target loads and speaks S3: the app is only ever given an S3 key.
func (rt *Router) boundBucketEntries(ctx context.Context, b store.StorageBucketBinding, reveal revealDecision) []boundEnvEntry {
	var target store.BackupTarget
	var haveTarget bool
	if rt.backupTargets != nil {
		if t, err := rt.backupTargets.GetBackupTarget(ctx, b.Bucket.TargetID); err == nil && store.NonS3TargetKind(t.Endpoint) == "" {
			target, haveTarget = t, true
		}
	}
	out := make([]boundEnvEntry, 0, len(application.BucketEnvSuffixes))
	for _, s := range application.BucketEnvSuffixes {
		e := boundEnvEntry{Key: b.EnvPrefix + "_" + s, Source: boundSourceBucket, SourceName: b.Bucket.Name, Field: s, bucketID: b.Bucket.ID}
		switch {
		case s == "PREFIX":
			e.Value = b.Bucket.Prefix
		case isSecretBucketSuffix(s):
			e.Masked, e.note = true, reveal.note
			if reveal.ok && haveTarget && rt.secrets != nil {
				field := "access_key_id"
				if s == "SECRET_ACCESS_KEY" {
					field = "secret_access_key"
				}
				if v, err := rt.secrets.Resolve(ctx, store.BackupTargetSecretsKey(b.Bucket.TargetID), field); err == nil {
					e.Value, e.Masked = v, false
				}
			}
		case !haveTarget:
			e.Masked = true
		case s == "BUCKET":
			e.Value = target.Bucket
		case s == "ENDPOINT":
			e.Value = target.Endpoint
		case s == "REGION":
			e.Value = target.Region
		}
		out = append(out, e)
	}
	return out
}

// handleListBoundEnv handles GET /api/v1/apps/{name}/env/bound: read-only injected variables with secrets masked.
func (rt *Router) handleListBoundEnv(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadRevealApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	noStore(w)
	out := rt.boundEnvEntries(r.Context(), svc, boundReveal{})
	for i := range out {
		if out[i].Masked {
			out[i].Value = envredact.Placeholder
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// restartAppsUsingDatabase recreates every running app linked to dbName so it picks up new credentials.
func (rt *Router) restartAppsUsingDatabase(ctx context.Context, dbName string) []string {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: restart linked apps: list apps failed", slog.String("database", dbName), slog.String("error", err.Error()))
		return nil
	}
	var restarted []string
	for i := range svcs {
		s := &svcs[i]
		if !usesDatabase(s, dbName) {
			continue
		}
		if rt.restartForBoundChange(ctx, s) {
			restarted = append(restarted, s.Name)
		}
	}
	return restarted
}

func usesDatabase(s *store.DesiredService, dbName string) bool {
	for _, ref := range s.DatabaseEnv {
		if ref.Database == dbName {
			return true
		}
	}
	return s.DatabaseAttachment != nil && s.DatabaseAttachment.DatabaseName == dbName
}

// restartForBoundChange recreates one app so its injected env is rebuilt. Suspended apps pick the change up when started.
func (rt *Router) restartForBoundChange(ctx context.Context, s *store.DesiredService) bool {
	if s.Suspended {
		return false
	}
	if err := rt.restartKeepingPending(ctx, s.Name); err != nil {
		if !errors.Is(err, store.ErrServiceNotFound) {
			rt.logger.Warn("api: restart after bound env change failed", slog.String("name", s.Name), slog.String("error", err.Error()))
		}
		return false
	}
	return true
}

// restartAppForBucketChange restarts one app after a bucket bind or unbind.
func (rt *Router) restartAppForBucketChange(ctx context.Context, app string) bool {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false
	}
	return rt.restartForBoundChange(ctx, svc)
}
