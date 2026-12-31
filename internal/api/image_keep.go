package api

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/diskpressure"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagekeep"
	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionImageKept        = "images.kept"
	auditActionImageKeptRemoved = "images.kept_removed"

	keepReady    = "ready"
	keepExists   = "already_kept"
	keepCopying  = "copying"
	keepDone     = "kept"
	keepBlocked  = "blocked"
	keepFailed   = "failed"
	keepNotFound = "not_found"

	codeImagePlanChanged = "plan_changed"
	codeKeptImageInUse   = "kept_image_in_use"
	codeImageKeepBusy    = "image_keep_busy"

	imageKeepRunning  = "running"
	imageKeepFinished = "done"

	imageKeepKeyPurpose = "image-keep-plan-v1"
	imageKeepSaveWait   = 30 * time.Second

	warnOnePlatform = "Only the platform of the image on this server is copied. Servers with another processor type are not covered."
)

type imageKeepRequest struct {
	Apps []string `json:"apps,omitempty"`
	All  bool     `json:"all,omitempty"`
	// RegistryID is a saved registry login; empty means the built-in registry.
	RegistryID string `json:"registry_id,omitempty"`
	Namespace  string `json:"namespace,omitempty"`
	DryRun     bool   `json:"dry_run,omitempty"`
	PlanHash   string `json:"plan_hash,omitempty"`
}

type imageKeepItem struct {
	App         string `json:"app"`
	Image       string `json:"image,omitempty"`
	Digest      string `json:"digest,omitempty"`
	Destination string `json:"destination,omitempty"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
	SizeKnown   bool   `json:"size_known"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`

	source outsideImage
}

type imageKeepResponse struct {
	// State is set once the copies started; poll the job until it is done.
	State      string          `json:"state,omitempty"`
	DryRun     bool            `json:"dry_run"`
	PlanHash   string          `json:"plan_hash"`
	Registry   string          `json:"registry"`
	Items      []imageKeepItem `json:"items"`
	TotalBytes int64           `json:"total_bytes"`
	Kept       int             `json:"kept"`
	Failed     int             `json:"failed"`
	Warnings   []string        `json:"warnings"`
}

// count sets the totals from the items. An image several apps run is copied, and counted, once.
func (p *imageKeepResponse) count() {
	// ref: 81246462be1b
	p.TotalBytes, p.Kept, p.Failed = 0, 0, 0
	counted := map[string]bool{}
	for _, it := range p.Items {
		switch it.Status {
		case keepDone:
			p.Kept++
		case keepFailed:
			p.Failed++
		case keepReady, keepCopying:
		default:
			continue
		}
		if key := it.source.repo + "@" + it.Digest; !counted[key] {
			counted[key] = true
			p.TotalBytes += it.SizeBytes
		}
	}
}

type keepTarget struct {
	credentialID string
	host         string
	username     string
	namespace    string
}

var errKeepRefused = errors.New("image copy refused")

func keepRefusal(msg string) error { return fmt.Errorf("%w: %s", errKeepRefused, msg) }

func refusalText(err error) string {
	return strings.TrimPrefix(err.Error(), errKeepRefused.Error()+": ")
}

func (rt *Router) registryTokenMode() bool {
	return rt.registryToken != nil && rt.registryTokenActive != nil && rt.registryTokenActive()
}

func (rt *Router) keepTargetFor(ctx context.Context, registryID, namespace string) (keepTarget, error) {
	if registryID != "" {
		if rt.registryCredentials == nil || rt.registryCredentialSecrets == nil {
			return keepTarget{}, keepRefusal("saved registry logins are not configured")
		}
		c, err := rt.registryCredentials.GetRegistryCredential(ctx, registryID)
		if errors.Is(err, store.ErrRegistryCredentialNotFound) {
			return keepTarget{}, keepRefusal("registry login not found")
		}
		if err != nil {
			return keepTarget{}, fmt.Errorf("get registry credential: %w", err)
		}
		return keepTarget{credentialID: c.ID, host: c.RegistryHost, username: c.Username, namespace: namespace}, nil
	}
	if rt.registry == nil {
		return keepTarget{}, keepRefusal("the built-in registry is not available, choose a saved registry login")
	}
	s, err := rt.registry.GetRegistrySettings(ctx)
	if err != nil {
		return keepTarget{}, fmt.Errorf("get registry settings: %w", err)
	}
	switch {
	case !s.Enabled || s.Host == "":
		return keepTarget{}, keepRefusal("the built-in registry is off or has no host, enable it or choose a saved registry login")
	case s.ProxyRemoteURL != "":
		return keepTarget{}, keepRefusal("the built-in registry runs as a cache and cannot take a push, choose a saved registry login")
	case rt.registryTokenMode():
		return keepTarget{}, keepRefusal("the built-in registry uses token sign in, choose a saved registry login")
	}
	return keepTarget{host: s.Host, username: s.Username, namespace: namespace}, nil
}

// KeptImageLogin is the login for a kept copy at ref; credentialID "" is the built-in registry.
func (rt *Router) KeptImageLogin(ctx context.Context, credentialID, ref string) (*docker.RegistryAuth, error) {
	if credentialID != "" {
		auth, err := rt.registryAuthFor(ctx, credentialID, ref)
		if err != nil {
			return nil, err
		}
		if auth == nil {
			return nil, errors.New("the saved registry login no longer belongs to the copy's registry")
		}
		return auth, nil
	}
	if rt.registry == nil || rt.registryCatalogSecrets == nil {
		return nil, errors.New("the built-in registry is not configured")
	}
	s, err := rt.registry.GetRegistrySettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("get registry settings: %w", err)
	}
	// The password never goes to a host the built-in registry no longer has.
	if docker.NormalizeImage(docker.RegistryHost(ref)) != docker.Normalize(s.Host) {
		return nil, errors.New("the built-in registry host changed since the copy was made")
	}
	if rt.registryTokenMode() {
		tok, ok, err := rt.registryToken.MintPullForImage(ref)
		if err != nil || !ok {
			return nil, fmt.Errorf("mint registry pull token: %w", err)
		}
		return &docker.RegistryAuth{Bearer: tok}, nil
	}
	password, err := rt.registryCatalogPassword(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve built-in registry password: %w", err)
	}
	return &docker.RegistryAuth{Username: s.Username, Password: password}, nil
}

// planMAC keys a plan hash with the master key where there is one, else a per process key.
func (rt *Router) planMAC(parts any) (string, error) {
	raw, err := json.Marshal(parts)
	if err != nil {
		return "", fmt.Errorf("encode plan: %w", err)
	}
	key := rt.sec.alertKey
	if d, ok := rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		if derived := d.DeriveKey(imageKeepKeyPurpose); derived != nil {
			key = derived
		}
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(imageKeepKeyPurpose))
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// keepPlan lists what a copy would do for each named app. A hidden app reads like one that does not exist.
func (rt *Router) keepPlan(ctx context.Context, st keptImageStore, p bulkPrincipal, req imageKeepRequest, target keepTarget) (imageKeepResponse, error) {
	resp := imageKeepResponse{Registry: target.host, Items: []imageKeepItem{}, Warnings: []string{warnOnePlatform}}
	records := rt.localImageRecords(ctx)
	all, err := rt.outsideImages(ctx, records)
	if err != nil {
		return resp, err
	}
	kept, err := st.ListKeptImages(ctx)
	if err != nil {
		return resp, err
	}
	states, err := rt.upstreamStates(ctx, st)
	if err != nil {
		return resp, err
	}
	usable := rt.keptCopyCheck(ctx)
	names := slices.Clone(req.Apps)
	if req.All {
		names = names[:0]
		for _, o := range visibleImages(p, AbilityWriteSensitive, all, nil) {
			names = append(names, o.svc.Name)
		}
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		item := imageKeepItem{App: name}
		i := slices.IndexFunc(all, func(o outsideImage) bool { return o.svc.Name == name })
		if i < 0 || !p.allowed(AbilityWriteSensitive, name) {
			item.Status, item.Reason = keepNotFound, "no app with an outside image has this name"
			resp.Items = append(resp.Items, item)
			continue
		}
		img := all[i]
		item.source, item.Image, item.Digest, item.Status = img, img.svc.Image, img.digest, keepReady
		rec, local := imagekeep.Local(ctx, records, img.repo, img.digest)
		if local {
			item.SizeBytes, item.SizeKnown = rec.SizeBytes, true
		}
		dest, derr := imagekeep.Destination(target.host, target.username, target.namespace, img.repo)
		lockErr := rt.appLockError(ctx, name)
		copyAt := keptCopyOf(kept, img.repo, img.digest)
		switch {
		case derr != nil:
			item.Status, item.Reason = keepBlocked, derr.Error()
		case img.digest == "":
			item.Status, item.Reason = keepBlocked, "the running digest is unknown, deploy the app once on this server"
		case lockErr != nil:
			item.Status, item.Reason = keepBlocked, lockErr.Error()
		case copyAt >= 0 && usable(kept[copyAt]):
			item.Status = keepExists
		case !local && states[img.key()].State == imagekeep.StateGone:
			item.Status, item.Reason = keepBlocked, "the image is gone from its registry and is not on this server"
		case copyAt >= 0:
			item.Reason = "the recorded copy can no longer be read, so a new one is made"
		}
		item.Destination = dest
		resp.Items = append(resp.Items, item)
	}
	resp.count()
	facts := [][]string{{"target", target.credentialID, target.host, target.namespace}}
	for _, it := range resp.Items {
		facts = append(facts, []string{it.App, it.Image, it.Digest, it.Destination, it.Status})
	}
	resp.PlanHash, err = rt.planMAC(facts)
	return resp, err
}

// stillMayKeep re-reads the caller, their rights and the lock, since copies take long enough
// for any of them to change. ctx must not carry the answers the request already got.
func (rt *Router) stillMayKeep(ctx context.Context, r *http.Request, app, registryID string) error {
	_, _, abilities, err := rt.resolveCaller(ctx, r)
	if err != nil {
		return keepRefusal("your access could not be confirmed any more")
	}
	fresh := r.WithContext(ctx)
	p, err := rt.bulkPrincipal(fresh)
	if err != nil {
		return fmt.Errorf("resolve caller: %w", err)
	}
	p.abilities = abilities
	if !p.allowed(AbilityWriteSensitive, app) {
		return keepRefusal("you no longer have access to this app")
	}
	if registryID != "" {
		denied, err := rt.firstDeniedRef(fresh, AbilityWriteSensitive, []resourceRef{registryCredentialRef(registryID)})
		if err != nil {
			return fmt.Errorf("check registry access: %w", err)
		}
		if denied != nil {
			return keepRefusal("you no longer have access to this registry login")
		}
	}
	if err := rt.appLockError(ctx, app); err != nil {
		return keepRefusal(err.Error())
	}
	return nil
}

func (rt *Router) keepEngine() (imagekeep.Engine, bool) {
	if rt.imageInventory == nil {
		return nil, false
	}
	inv, err := rt.imageInventory("")
	if err != nil {
		return nil, false
	}
	e, ok := inv.(imagekeep.Engine)
	return e, ok
}

// readCopy asks the registry of a copy for want, a digest or a tag, with the copy's own login.
func (rt *Router) readCopy(ctx context.Context, credentialID, repo, want string) (imageupdate.Answer, error) {
	checker, ok := rt.manifestCheckerFor(ctx, repo).(manifestLookup)
	if !ok {
		return imageupdate.Answer{}, errors.New("registry lookups are not configured")
	}
	auth, err := rt.KeptImageLogin(ctx, credentialID, repo)
	if err != nil {
		return imageupdate.Answer{}, err
	}
	ctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	return checker.Lookup(ctx, repo, want, auth)
}

func keptCopyOf(kept []store.KeptImage, repo, digest string) int {
	return slices.IndexFunc(kept, func(k store.KeptImage) bool { return k.SourceRepo == repo && k.SourceDigest == digest })
}

// keptCopyCheck reads recorded copies back, each once and an unreachable registry only once.
// A rate limit says nothing about the copy, so it counts as usable.
func (rt *Router) keptCopyCheck(ctx context.Context) func(store.KeptImage) bool {
	answers, dead := map[string]bool{}, map[string]bool{}
	return func(k store.KeptImage) bool {
		if ok, asked := answers[k.ID]; asked {
			return ok
		}
		host := docker.RegistryHost(k.CopyRef)
		if dead[host] {
			return false
		}
		got, err := rt.readCopy(ctx, k.CredentialID, imagekeep.Repo(k.CopyRef), k.CopyDigest)
		dead[host] = errors.Is(err, imageupdate.ErrRegistryRequest) && !errors.Is(err, imageupdate.ErrImageNotFound)
		answers[k.ID] = errors.Is(err, imageupdate.ErrRateLimited) || (err == nil && got.Digest == k.CopyDigest)
		return answers[k.ID]
	}
}

// checkKeepDestination refuses a registry that could take the upload but not confirm it.
func (rt *Router) checkKeepDestination(ctx context.Context, credentialID, repo, digest string) error {
	got, err := rt.readCopy(ctx, credentialID, repo, imagekeep.CopyTag(digest))
	switch {
	case errors.Is(err, imageupdate.ErrRateLimited):
		return keepRefusal("the destination registry limits requests right now, nothing was uploaded, try again later")
	case err == nil, errors.Is(err, imageupdate.ErrImageNotFound), errors.Is(err, imageupdate.ErrCredentialsRequired):
		if !got.LoginSent {
			return keepRefusal("the destination registry signs in through another host, which the saved login is not sent to, so a copy there cannot be checked; nothing was uploaded")
		}
		return nil
	case errors.Is(err, imageupdate.ErrRegistryRequest):
		return keepRefusal("the destination registry did not answer a check over HTTPS, nothing was uploaded")
	}
	return err
}

// keepSpaceError refuses a copy into the built-in registry, which stores it on this server's
// Docker volume, when that would take the volume below the floor where pulls stop.
func (rt *Router) keepSpaceError(credentialID string, size int64) error {
	if credentialID != "" || rt.diskGuard == nil {
		return nil
	}
	st := rt.diskGuard.Status()
	th := st.Thresholds
	cfg := diskpressure.Config{WarnPct: th.WarnPct, PreviewPct: th.PreviewPct, BlockPct: th.BlockPct, WarnFree: th.LowFree, BlockFree: th.CriticalFree}
	for _, v := range st.Volumes {
		if v.Name == diskguard.VolumeDocker && diskpressure.Compute(v.FreeBytes-size, v.TotalBytes, cfg) == diskpressure.LevelBlock {
			return &diskguard.LowDiskError{Op: diskguard.OpPull, Volume: v.Name, Path: v.Path, FreeBytes: v.FreeBytes, NeedBytes: th.CriticalFree + size}
		}
	}
	return nil
}

// keptLockName is the lock for one source digest: its copies share a helper tag and a record.
// The slash and @ keep it apart from every app name.
func keptLockName(repo, digest string) string { return "kept-image/" + repo + "@" + digest }

type keepOutcome struct {
	ref string
	err error
}

// keepOne keeps the image of one app and returns the copy's reference. done holds what already
// happened to each image in this job, since several apps may run the same one.
func (rt *Router) keepOne(ctx context.Context, r *http.Request, st keptImageStore, e imagekeep.Engine, it imageKeepItem, target keepTarget, by string, done map[string]keepOutcome) (string, error) {
	defer lockAppName(keptLockName(it.source.repo, it.Digest))()
	if err := rt.stillMayKeep(ctx, r, it.App, target.credentialID); err != nil {
		return "", err
	}
	svc, err := rt.apps.GetDesiredService(ctx, it.App)
	if err != nil {
		return "", fmt.Errorf("reload app: %w", err)
	}
	if svc.Image != it.Image {
		return "", keepRefusal("the app's image changed, review the plan again")
	}
	key := it.source.repo + "@" + it.Digest
	if out, ran := done[key]; ran {
		return out.ref, out.err
	}
	ref, err := rt.copyImage(ctx, st, e, *svc, it, target, by)
	done[key] = keepOutcome{ref: ref, err: err}
	return ref, err
}

func (rt *Router) copyImage(ctx context.Context, st keptImageStore, e imagekeep.Engine, svc store.DesiredService, it imageKeepItem, target keepTarget, by string) (string, error) {
	// Another caller may have made the copy while this one waited for the lock.
	kept, err := st.ListKeptImages(ctx)
	if err != nil {
		return "", err
	}
	if i := keptCopyOf(kept, it.source.repo, it.Digest); i >= 0 && rt.keptCopyCheck(ctx)(kept[i]) {
		return kept[i].CopyRef, nil
	}
	if err := rt.diskGuard.Refuse(diskguard.OpPull); err != nil {
		return "", keepRefusal(err.Error())
	}
	if timeout := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesKeepTimeout); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	destAuth, err := rt.KeptImageLogin(ctx, target.credentialID, it.Destination)
	if err != nil {
		return "", fmt.Errorf("destination login: %w", err)
	}
	if err := rt.checkKeepDestination(ctx, target.credentialID, it.Destination, it.Digest); err != nil {
		return "", err
	}
	sourceAuth, _ := rt.imageCheckLogin(ctx, svc)
	res, err := imagekeep.Run(ctx, e, func(ctx context.Context, repo, digest string) (string, error) {
		got, err := rt.readCopy(ctx, target.credentialID, repo, digest)
		return got.Digest, err
	}, imagekeep.Job{
		SourceRepo: it.source.repo, SourceDigest: it.Digest, SourceAuth: sourceAuth,
		DestRepo: it.Destination, DestAuth: destAuth,
		Admit: func(size int64) error {
			if err := rt.keepSpaceError(target.credentialID, size); err != nil {
				return keepRefusal(err.Error())
			}
			return nil
		},
	})
	if err != nil {
		return "", err
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return "", fmt.Errorf("new id: %w", err)
	}
	// The push already happened, so the record is written even when the time limit just passed.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageKeepSaveWait)
	defer cancel()
	return res.Ref, st.SaveKeptImage(saveCtx, store.KeptImage{
		ID: id, SourceRepo: it.source.repo, SourceDigest: it.Digest, CopyRef: res.Ref, CopyDigest: res.Digest,
		CredentialID: target.credentialID, SizeBytes: res.SizeBytes, ConfigDigest: res.ConfigDigest, Platform: res.Platform,
		CreatedAt: time.Now().UTC(), CreatedBy: by,
	})
}

// imageKeepJob is one caller's running or last copy. It lives in memory: finished copies are
// recorded one by one, so after a restart the next plan continues where this one stopped.
type imageKeepJob struct {
	// actor is who started the job, read then: a session can end before the last copy does.
	actor accessActor

	mu   sync.Mutex
	resp imageKeepResponse
}

func (j *imageKeepJob) snapshot() imageKeepResponse {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.resp
	out.Items = slices.Clone(j.resp.Items)
	return out
}

func (j *imageKeepJob) update(f func(*imageKeepResponse)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f(&j.resp)
}

type imageKeepOwner struct {
	rt       *Router
	kind, id string
}

// Each caller has one job at a time, and a new one replaces the finished one.
var imageKeepJobs = struct {
	sync.Mutex
	byOwner map[imageKeepOwner]*imageKeepJob
}{byOwner: map[imageKeepOwner]*imageKeepJob{}}

func (rt *Router) imageKeepOwnerOf(a accessActor) imageKeepOwner {
	return imageKeepOwner{rt: rt, kind: a.kind, id: a.id}
}

// addImageKeepJob registers job; false means the caller's last one still runs.
func addImageKeepJob(owner imageKeepOwner, job *imageKeepJob) bool {
	imageKeepJobs.Lock()
	defer imageKeepJobs.Unlock()
	if last := imageKeepJobs.byOwner[owner]; last != nil && last.snapshot().State == imageKeepRunning {
		return false
	}
	imageKeepJobs.byOwner[owner] = job
	return true
}

func (rt *Router) runImageKeepJob(base *http.Request, st keptImageStore, e imagekeep.Engine, target keepTarget, job *imageKeepJob) {
	defer job.update(func(p *imageKeepResponse) { p.State = imageKeepFinished })
	ctx := base.Context()
	done := map[string]keepOutcome{}
	for i, it := range job.snapshot().Items {
		if it.Status != keepReady {
			continue
		}
		job.update(func(p *imageKeepResponse) { p.Items[i].Status = keepCopying })
		ref, err := rt.keepOne(ctx, base, st, e, it, target, job.actor.name, done)
		if err != nil {
			rt.logger.Warn("api: keep image copy failed", slog.String("app", it.App), slog.String("error", err.Error()))
			job.update(func(p *imageKeepResponse) {
				p.Items[i].Status, p.Items[i].Reason = keepFailed, keepFailureText(err)
				p.count()
			})
			continue
		}
		rt.auditImageKeep(base, job.actor, auditActionImageKept, it.App, map[string]string{"image": it.Image, "digest": it.Digest, "copy": ref})
		job.update(func(p *imageKeepResponse) {
			p.Items[i].Status, p.Items[i].Reason = keepDone, ""
			p.count()
		})
	}
}

// handleGetImageKeepJob handles GET /api/v1/images/keep/job: the caller's own running or last copy.
func (rt *Router) handleGetImageKeepJob(w http.ResponseWriter, r *http.Request) {
	owner := rt.imageKeepOwnerOf(rt.accessActor(r))
	imageKeepJobs.Lock()
	job := imageKeepJobs.byOwner[owner]
	imageKeepJobs.Unlock()
	if job == nil {
		writeError(w, http.StatusNotFound, "no image copy was started since the control plane started")
		return
	}
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: image keep job caller", err)
		return
	}
	// Access may have changed since the job was planned.
	resp := job.snapshot()
	resp.Items = slices.DeleteFunc(resp.Items, func(it imageKeepItem) bool {
		return it.Status != keepNotFound && !p.allowed(AbilityRead, it.App)
	})
	resp.count()
	writeJSON(w, http.StatusOK, resp)
}

// keepFailureText says what failed without repeating engine or registry text, which may carry addresses.
func keepFailureText(err error) string {
	switch {
	case errors.Is(err, errKeepRefused):
		return refusalText(err)
	case errors.Is(err, imagekeep.ErrNoSource):
		return imagekeep.ErrNoSource.Error()
	case errors.Is(err, imagekeep.ErrNotVerified):
		return imagekeep.ErrNotVerified.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "the copy did not finish in time (setting images.keep_timeout)"
	}
	return "the copy failed, see the server log"
}

// auditImageKeep writes one row per changed app or record.
func (rt *Router) auditImageKeep(r *http.Request, a accessActor, action, app string, detail map[string]string) {
	if app != "" {
		detail["app"] = app
	}
	body, err := json.Marshal(detail)
	if err != nil {
		rt.logger.Warn("api: encode image keep audit failed", slog.String("error", err.Error()))
		return
	}
	rt.recordAuditDetail(r.Context(), r, AbilityWriteSensitive, a.kind, a.id, a.name, http.StatusOK, "", action, string(body))
}

// handleKeepImages handles POST /api/v1/images/keep: copies the images the named apps run into
// a registry the operator owns. A dry run returns the plan and its hash, else a job is started.
func (rt *Router) handleKeepImages(w http.ResponseWriter, r *http.Request) {
	if agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, msgImageKeepNoAgents)
		return
	}
	st, ok := rt.keptImages()
	if !ok {
		writeError(w, http.StatusNotImplemented, msgImageKeepUnavailable)
		return
	}
	var req imageKeepRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Apps) == 0 && !req.All {
		writeError(w, http.StatusBadRequest, "name apps or set all")
		return
	}
	if maxN := rt.bulkLimit(r.Context(), runtimesettings.KeyBulkMaxApps); len(req.Apps) > maxN {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many apps (%d, max %d)", len(req.Apps), maxN))
		return
	}
	if req.RegistryID != "" && !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, "registry login not found"), registryCredentialRef(req.RegistryID)) {
		return
	}
	ctx := r.Context()
	target, err := rt.keepTargetFor(ctx, req.RegistryID, req.Namespace)
	if errors.Is(err, errKeepRefused) {
		writeError(w, http.StatusConflict, refusalText(err))
		return
	}
	if err != nil {
		rt.internalError(w, "api: image keep target failed", err)
		return
	}
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: image keep caller", err)
		return
	}
	resp, err := rt.keepPlan(ctx, st, p, req, target)
	if err != nil {
		rt.internalError(w, "api: image keep plan failed", err)
		return
	}
	resp.DryRun = req.DryRun
	if req.DryRun {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if !hmac.Equal([]byte(req.PlanHash), []byte(resp.PlanHash)) {
		writeCodedError(w, http.StatusConflict, codeImagePlanChanged, "the plan changed since it was shown, review it again")
		return
	}
	if rt.refuseLowDisk(w, diskguard.OpPull) {
		return
	}
	engine, ok := rt.keepEngine()
	if !ok {
		writeError(w, http.StatusNotImplemented, "this server cannot copy images")
		return
	}
	if err := rt.keepSpaceError(target.credentialID, resp.TotalBytes); err != nil {
		writeCodedError(w, http.StatusInsufficientStorage, errCodeLowDisk, err.Error())
		return
	}
	resp.State = imageKeepRunning
	job := &imageKeepJob{actor: rt.accessActor(r), resp: resp}
	if !addImageKeepJob(rt.imageKeepOwnerOf(job.actor), job) {
		writeCodedError(w, http.StatusConflict, codeImageKeepBusy, "your last copy is still running, wait for it to finish")
		return
	}
	// The job outlives the request, and each item reads the caller's rights again.
	base := r.Clone(authMemoBypass(withoutProjectAccessMemo(context.WithoutCancel(ctx))))
	started := job.snapshot()
	go rt.runImageKeepJob(base, st, engine, target, job)
	writeJSON(w, http.StatusAccepted, started)
}

// keptUse is one image an app runs or may go back to. digest is "" when it is not known.
type keptUse struct{ app, repo, digest string }

// needs reports whether k must stay for this use. An unknown digest counts as the same one.
func (u keptUse) needs(k store.KeptImage) bool {
	return u.repo == imagekeep.Repo(k.CopyRef) ||
		(u.repo == k.SourceRepo && (u.digest == "" || u.digest == k.SourceDigest))
}

// waitingDeployImages lists per app the images of deploys that are scheduled or wait for approval.
func (rt *Router) waitingDeployImages(ctx context.Context) (map[string][]string, error) {
	out := map[string][]string{}
	rows, err := rt.scheduledDeploys.ListScheduledDeploys(ctx, "", []string{store.ScheduledDeployPending, store.ScheduledDeployRunning}, 0)
	if err != nil {
		return nil, fmt.Errorf("list scheduled deploys: %w", err)
	}
	for _, d := range rows {
		if d.Image != "" {
			out[d.ServiceName] = append(out[d.ServiceName], d.Image)
		}
	}
	if rt.deployApprovals == nil {
		return out, nil
	}
	// A scheduled deploy that needs approval leaves the schedule and waits here.
	for _, status := range []string{store.DeployApprovalStatusPending, store.DeployApprovalStatusApproving} {
		held, err := rt.deployApprovals.ListDeployApprovals(ctx, status, "")
		if err != nil {
			return nil, fmt.Errorf("list deploy approvals: %w", err)
		}
		for _, a := range held {
			if a.Image != "" {
				out[a.ServiceName] = append(out[a.ServiceName], a.Image)
			}
		}
	}
	return out, nil
}

// keptImageUses lists every image an app runs, waits to deploy or may roll back to. It is read
// once per request and matched against each copy.
func (rt *Router) keptImageUses(ctx context.Context) ([]keptUse, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	overrides, err := rt.appImageKeepOverrides(ctx)
	if err != nil {
		return nil, err
	}
	waiting, err := rt.waitingDeployImages(ctx)
	if err != nil {
		return nil, err
	}
	records := rt.localImageRecords(ctx)
	names := make([]string, len(services))
	for i, svc := range services {
		names[i] = svc.Name
	}
	attemptsOf := map[string][]store.DeployAttempt{}
	if len(names) > 0 {
		if attemptsOf, err = rt.imageAttempts(ctx, names); err != nil {
			return nil, err
		}
	}
	var pinsOf map[string][]store.RollbackPin
	if rt.deployGate != nil {
		if pinsOf, err = rt.deployGate.ListRollbackPinsForServices(ctx, names); err != nil {
			return nil, fmt.Errorf("list rollback pins: %w", err)
		}
	}
	var out []keptUse
	add := func(app, image string, digests ...string) {
		digests = slices.DeleteFunc(digests, func(d string) bool { return d == "" })
		if len(digests) == 0 {
			digests = []string{""}
		}
		for _, d := range digests {
			out = append(out, keptUse{app: app, repo: imagekeep.Repo(image), digest: d})
		}
	}
	for _, svc := range services {
		attempts := attemptsOf[svc.Name]
		digest, _ := runningDigest(ctx, svc, attempts, records)
		add(svc.Name, svc.Image, digest)
		for _, image := range waiting[svc.Name] {
			add(svc.Name, image, docker.ImageDigestOf(image))
		}
		pinned, err := rt.readPinnedDeploys(ctx, svc.Name)
		if err != nil {
			return nil, err
		}
		keep, _, _ := rt.effectiveImageKeep(ctx, svc.Name, overrides)
		// Counted by image, as image cleanup does, so redeploys do not push out older targets.
		recent := map[string]bool{}
		deployed := map[string]string{}
		for _, a := range attempts {
			deployed[a.ID] = a.ImageDigest
			if pinned[a.ID] {
				add(svc.Name, a.Image, a.ImageDigest, docker.ImageDigestOf(a.Image))
				continue
			}
			if a.Status == store.DeployAttemptStatusSucceeded {
				image := cmp.Or(a.ImageDigest, a.Image)
				if !recent[image] && keep > 0 && len(recent) >= keep {
					continue
				}
				recent[image] = true
			} else if !imagelife.IsPendingStatus(a.Status) {
				continue
			}
			add(svc.Name, a.Image, a.ImageDigest, docker.ImageDigestOf(a.Image))
		}
		for _, p := range pinsOf[svc.Name] {
			add(svc.Name, p.Image, deployed[p.DeployAttemptID], docker.ImageDigestOf(p.Image))
		}
	}
	return out, nil
}

func keptImageUsers(uses []keptUse, k store.KeptImage) []string {
	var out []string
	for _, u := range uses {
		if u.needs(k) {
			out = append(out, u.app)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

type keptImageResource struct {
	ID           string    `json:"id"`
	Source       string    `json:"source"`
	SourceDigest string    `json:"source_digest"`
	CopyRef      string    `json:"copy_ref"`
	RegistryID   string    `json:"registry_id,omitempty"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
	UsedBy       []string  `json:"used_by"`
	UsedByOthers bool      `json:"used_by_others"`
}

type keptImageList struct {
	Images []keptImageResource `json:"images"`
}

// seesUnused reports whether the caller may see a copy no app needs, which belongs to no app
// and so only to callers whose view of the server is not narrowed.
func (p bulkPrincipal) seesUnused() bool {
	return !p.scope.vis.Restricted && (p.scope.teams == nil || p.scope.teams.instance)
}

// keptImageFor is k as the caller may see it; ok is false when they may see none of its apps.
func keptImageFor(uses []keptUse, p bulkPrincipal, ability string, k store.KeptImage) (res keptImageResource, ok bool) {
	users := keptImageUsers(uses, k)
	visible := slices.DeleteFunc(slices.Clone(users), func(n string) bool { return !p.allowed(ability, n) })
	if visible == nil {
		visible = []string{}
	}
	res = keptImageResource{
		ID: k.ID, Source: k.SourceRepo, SourceDigest: k.SourceDigest, CopyRef: k.CopyRef, RegistryID: k.CredentialID,
		SizeBytes: k.SizeBytes, CreatedAt: k.CreatedAt, UsedBy: visible, UsedByOthers: len(users) > len(visible),
	}
	return res, len(visible) > 0 || (len(users) == 0 && p.seesUnused())
}

// handleListKeptImages handles GET /api/v1/images/keep.
func (rt *Router) handleListKeptImages(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.keptImages()
	if !ok {
		writeError(w, http.StatusNotImplemented, msgImageKeepUnavailable)
		return
	}
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: kept images caller", err)
		return
	}
	rows, err := st.ListKeptImages(r.Context())
	if err != nil {
		rt.internalError(w, "api: list kept images failed", err)
		return
	}
	resp := keptImageList{Images: []keptImageResource{}}
	if len(rows) == 0 {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	uses, err := rt.keptImageUses(r.Context())
	if err != nil {
		rt.internalError(w, "api: list kept images failed", err)
		return
	}
	for _, k := range rows {
		if res, visible := keptImageFor(uses, p, AbilityRead, k); visible {
			resp.Images = append(resp.Images, res)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type keptImageRemoveResponse struct {
	DryRun   bool              `json:"dry_run"`
	PlanHash string            `json:"plan_hash"`
	Image    keptImageResource `json:"image"`
	Blocked  bool              `json:"blocked"`
	Removed  bool              `json:"removed"`
	// CopyRemains reports that only the record goes and the registry still holds the image.
	CopyRemains bool `json:"copy_remains"`
}

// keptImageForRemoval reads one copy and who needs it now, for a caller who may remove it. It
// answers itself when ok is false, and a hidden copy reads like one that does not exist.
func (rt *Router) keptImageForRemoval(w http.ResponseWriter, r *http.Request, st keptImageStore, p bulkPrincipal, id string) (k store.KeptImage, res keptImageResource, ok bool) {
	const hidden = "kept image not found"
	k, err := st.GetKeptImage(r.Context(), id)
	if errors.Is(err, store.ErrKeptImageNotFound) {
		writeError(w, http.StatusNotFound, hidden)
		return k, res, false
	}
	if err != nil {
		rt.internalError(w, "api: get kept image failed", err)
		return k, res, false
	}
	uses, err := rt.keptImageUses(r.Context())
	if err != nil {
		rt.internalError(w, "api: kept image usage failed", err)
		return k, res, false
	}
	res, visible := keptImageFor(uses, p, AbilityWriteSensitive, k)
	if !visible {
		writeError(w, http.StatusNotFound, hidden)
		return k, res, false
	}
	if k.CredentialID != "" && !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, hidden), registryCredentialRef(k.CredentialID)) {
		return k, res, false
	}
	return k, res, true
}

// handleRemoveKeptImage handles DELETE /api/v1/images/keep/{id}?dry_run=&plan_hash=.
func (rt *Router) handleRemoveKeptImage(w http.ResponseWriter, r *http.Request) {
	if agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, msgImageKeepNoAgents)
		return
	}
	st, ok := rt.keptImages()
	if !ok {
		writeError(w, http.StatusNotImplemented, msgImageKeepUnavailable)
		return
	}
	ctx := r.Context()
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: remove kept image caller", err)
		return
	}
	dryRun := r.URL.Query().Get("dry_run") == "true"
	k, res, ok := rt.keptImageForRemoval(w, r, st, p, r.PathValue("id"))
	if !ok {
		return
	}
	if !dryRun {
		// Only a caller who may see the copy learns it is busy. Read again under the lock, so a
		// copy being made or removed right now is not missed.
		release, free := tryLockAppName(keptLockName(k.SourceRepo, k.SourceDigest))
		if !free {
			writeCodedError(w, http.StatusConflict, codeImageKeepBusy, "this image is being copied or removed right now, try again later")
			return
		}
		defer release()
		if k, res, ok = rt.keptImageForRemoval(w, r, st, p, k.ID); !ok {
			return
		}
	}
	hash, err := rt.planMAC([]string{"remove", k.ID, k.CopyRef, k.CopyDigest, k.SourceDigest})
	if err != nil {
		rt.internalError(w, "api: kept image plan failed", err)
		return
	}
	resp := keptImageRemoveResponse{
		DryRun: dryRun, PlanHash: hash, Image: res,
		Blocked: len(res.UsedBy) > 0 || res.UsedByOthers, CopyRemains: k.CredentialID != "" || rt.registryTokenMode(),
	}
	switch {
	case resp.DryRun:
		writeJSON(w, http.StatusOK, resp)
		return
	case resp.Blocked:
		msg := "an app runs this image or may roll back to it"
		if len(res.UsedBy) > 0 {
			msg += ": " + strings.Join(res.UsedBy, ", ")
		}
		writeCodedError(w, http.StatusConflict, codeKeptImageInUse, msg)
		return
	case !hmac.Equal([]byte(r.URL.Query().Get("plan_hash")), []byte(hash)):
		writeCodedError(w, http.StatusConflict, codeImagePlanChanged, "the plan changed since it was shown, review it again")
		return
	}
	if err := rt.removeKeptImage(context.WithoutCancel(ctx), st, k, &resp); err != nil {
		rt.logger.Warn("api: remove kept image failed", slog.String("id", k.ID), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "the registry did not remove the copy, nothing was forgotten")
		return
	}
	rt.auditImageKeep(r, rt.accessActor(r), auditActionImageKeptRemoved, "", map[string]string{"id": k.ID, "copy": k.CopyRef, "digest": k.SourceDigest})
	resp.Removed = true
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) removeKeptImage(ctx context.Context, st keptImageStore, k store.KeptImage, resp *keptImageRemoveResponse) error {
	ctx, cancel := context.WithTimeout(ctx, imageKeepSaveWait)
	defer cancel()
	if !resp.CopyRemains {
		rows, err := st.ListKeptImages(ctx)
		if err != nil {
			return err
		}
		shared := slices.ContainsFunc(rows, func(o store.KeptImage) bool { return o.ID != k.ID && o.CopyRef == k.CopyRef })
		named, err := reference.ParseNormalizedNamed(imagekeep.Repo(k.CopyRef))
		if err != nil {
			return fmt.Errorf("parse copy reference: %w", err)
		}
		host, herr := rt.builtinRegistryHost(ctx)
		if herr != nil {
			return herr
		}
		switch {
		case shared || docker.NormalizeImage(docker.RegistryHost(k.CopyRef)) != host:
			resp.CopyRemains = true
		default:
			err := registryTagSource{rt: rt}.Delete(ctx, path.Clean(reference.Path(named)), k.CopyDigest)
			if errors.Is(err, errRegistryPruneUnavailable) {
				resp.CopyRemains = true
			} else if err != nil {
				return err
			}
		}
	}
	return st.DeleteKeptImage(ctx, k.ID)
}
