package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/imagekeep"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	msgImageKeepUnavailable = "image copies are not available on this control plane"
	msgImageKeepNoAgents    = "keeping image copies is not available to agent tokens"
	imageUpstreamPoll       = time.Minute
)

type keptImageStore interface {
	imagekeep.Records
	GetKeptImage(ctx context.Context, id string) (store.KeptImage, error)
	SaveKeptImage(ctx context.Context, k store.KeptImage) error
	DeleteKeptImage(ctx context.Context, id string) error
	SaveImageUpstream(ctx context.Context, u store.ImageUpstream) error
	ListImageUpstream(ctx context.Context) ([]store.ImageUpstream, error)
}

type manifestLookup interface {
	Lookup(ctx context.Context, ref, want string, auth *docker.RegistryAuth) (imageupdate.Answer, error)
}

// outsideImage is one app running an image this server did not build. digest is "" when unknown.
type outsideImage struct {
	svc          store.DesiredService
	repo         string
	digest       string
	credentialID string
}

type upstreamKey struct{ repo, digest, credentialID string }

func (o outsideImage) key() upstreamKey { return upstreamKey{o.repo, o.digest, o.credentialID} }

type imageUpstreamEntry struct {
	App       string     `json:"app"`
	Image     string     `json:"image"`
	Source    string     `json:"source"`
	Digest    string     `json:"digest,omitempty"`
	State     string     `json:"state"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	KeptID    string     `json:"kept_id,omitempty"`
	CopyRef   string     `json:"copy_ref,omitempty"`
}

type imageUpstreamResponse struct {
	Images          []imageUpstreamEntry `json:"images"`
	Total           int                  `json:"total"`
	Gone            int                  `json:"gone"`
	GoneWithoutCopy int                  `json:"gone_without_copy"`
	Checked         int                  `json:"checked"`
	Skipped         int                  `json:"skipped"`
	IntervalSeconds int                  `json:"interval_seconds"`
}

type imageUpstreamCheckRequest struct {
	Apps []string `json:"apps,omitempty"`
}

func (rt *Router) keptImages() (keptImageStore, bool) {
	// ref: 13810d99ea42
	s, ok := rt.apps.(keptImageStore)
	return s, ok && rt.deployAttempts != nil
}

// localImageRecords is best effort: without them a digest only comes from the pin or the deploy history.
func (rt *Router) localImageRecords(ctx context.Context) []docker.ImageRecord {
	if rt.imageInventory == nil {
		return nil
	}
	inv, err := rt.imageInventory("")
	if err != nil {
		return nil
	}
	records, err := inv.ListAllImages(ctx)
	if err != nil {
		rt.logger.Warn("api: list images for the upstream check failed", slog.String("error", err.Error()))
		return nil
	}
	return records
}

func (rt *Router) builtinRegistryHost(ctx context.Context) (string, error) {
	if rt.registry == nil {
		return "", nil
	}
	s, err := rt.registry.GetRegistrySettings(ctx)
	if err != nil {
		return "", fmt.Errorf("get registry settings: %w", err)
	}
	return docker.Normalize(s.Host), nil
}

// outsideImages lists every app that runs an image from someone else's registry, hidden ones
// included: callers filter by what they may see.
func (rt *Router) outsideImages(ctx context.Context, records []docker.ImageRecord) ([]outsideImage, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	builtin, err := rt.builtinRegistryHost(ctx)
	if err != nil {
		return nil, err
	}
	var out []outsideImage
	var outside []store.DesiredService
	var names []string
	for _, svc := range services {
		repo := imagekeep.Repo(svc.Image)
		if repo == "" || spec.IsPendingImage(svc.Image) || svc.LocalImageID() != "" {
			continue
		}
		if builtin != "" && docker.NormalizeImage(docker.RegistryHost(svc.Image)) == builtin {
			continue
		}
		outside = append(outside, svc)
		names = append(names, svc.Name)
	}
	if len(outside) == 0 {
		return out, nil
	}
	attemptsOf, err := rt.imageAttempts(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, svc := range outside {
		repo := imagekeep.Repo(svc.Image)
		digest, built := runningDigest(ctx, svc, attemptsOf[svc.Name], records)
		if built {
			continue
		}
		credentialID := svc.RegistryCredentialID
		if credentialID == "" {
			credentialID = rt.hostMatchedCredentialID(ctx, svc)
		}
		out = append(out, outsideImage{svc: svc, repo: repo, digest: digest, credentialID: credentialID})
	}
	slices.SortFunc(out, func(a, b outsideImage) int { return strings.Compare(a.svc.Name, b.svc.Name) })
	return out, nil
}

// runningDigest is the digest in the reference, else of the last successful deploy of this
// image, else of the image on this server. built reports an image made here from source.
func runningDigest(ctx context.Context, svc store.DesiredService, attempts []store.DeployAttempt, records []docker.ImageRecord) (digest string, built bool) {
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded || a.Image != svc.Image {
			continue
		}
		if a.CommitSHA != "" {
			return "", true
		}
		digest = a.ImageDigest
		break
	}
	if pinned := docker.ImageDigestOf(svc.Image); pinned != "" {
		return pinned, false
	}
	if digest != "" {
		return digest, false
	}
	repo, tag := imagekeep.Repo(svc.Image), imagekeep.Tag(svc.Image)
	names := imagekeep.LocalRepos(ctx, repo)
	for _, rec := range records {
		if !slices.ContainsFunc(rec.Tags, func(t string) bool { return imagekeep.Repo(t) == repo && imagekeep.Tag(t) == tag }) {
			continue
		}
		for _, d := range rec.RepoDigests {
			if slices.Contains(names, imagekeep.Repo(d)) {
				return docker.ImageDigestOf(d), false
			}
		}
	}
	return "", false
}

func (rt *Router) upstreamStates(ctx context.Context, st keptImageStore) (map[upstreamKey]store.ImageUpstream, error) {
	rows, err := st.ListImageUpstream(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[upstreamKey]store.ImageUpstream, len(rows))
	for _, u := range rows {
		out[upstreamKey{u.SourceRepo, u.SourceDigest, u.CredentialID}] = u
	}
	return out, nil
}

// pausedRegistries is until when each registry that rate limited is left alone.
func pausedRegistries(states map[upstreamKey]store.ImageUpstream, backoff time.Duration) map[string]time.Time {
	out := map[string]time.Time{}
	for _, u := range states {
		host, until := docker.RegistryHost(u.SourceRepo), u.AskedAt.Add(backoff)
		if u.AskedState == imagekeep.StateRateLimited && until.After(out[host]) {
			out[host] = until
		}
	}
	return out
}

// checkUpstream asks the registries about images not asked about within gap, the longest
// waiting first. A registry that rate limits is left alone for the check gap.
func (rt *Router) checkUpstream(ctx context.Context, st keptImageStore, images []outsideImage, gap time.Duration) (checked, skipped int, err error) {
	states, err := rt.upstreamStates(ctx, st)
	if err != nil {
		return 0, 0, err
	}
	backoff := min(gap, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesUpstreamCheckGap))
	limited := map[string]bool{}
	for host, until := range pausedRegistries(states, backoff) {
		limited[host] = time.Now().Before(until)
	}
	images = slices.Clone(images)
	slices.SortStableFunc(images, func(a, b outsideImage) int { return states[a.key()].AskedAt.Compare(states[b.key()].AskedAt) })
	seen := map[upstreamKey]bool{}
	for _, img := range images {
		key := img.key()
		if img.digest == "" || seen[key] {
			continue
		}
		seen[key] = true
		prev := states[key]
		wait := gap
		if prev.AskedState == imagekeep.StateRateLimited {
			wait = backoff
		}
		host := docker.RegistryHost(img.repo)
		if ctx.Err() != nil || limited[host] || (!prev.AskedAt.IsZero() && time.Since(prev.AskedAt) < wait) {
			skipped++
			continue
		}
		next := rt.askUpstream(ctx, img, prev)
		limited[host] = next.AskedState == imagekeep.StateRateLimited
		if err := st.SaveImageUpstream(ctx, next); err != nil {
			return checked, skipped, err
		}
		checked++
	}
	return checked, skipped, nil
}

func (rt *Router) askUpstream(ctx context.Context, img outsideImage, prev store.ImageUpstream) store.ImageUpstream {
	next := prev
	next.SourceRepo, next.SourceDigest, next.CredentialID = img.repo, img.digest, img.credentialID
	next.AskedAt, next.AskedState = time.Now().UTC(), imagekeep.StateNotChecked
	checker, ok := rt.manifestCheckerFor(ctx, img.svc.Image).(manifestLookup)
	if !ok {
		next.State = imagekeep.Settle(prev.State, next.AskedState)
		return next
	}
	ctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	auth, _ := rt.imageCheckLogin(ctx, img.svc)
	answer, err := checker.Lookup(ctx, img.repo, img.digest, auth)
	access := imagekeep.Access{ReadBefore: prev.ReadOK && (answer.LoginSent || !prev.ReadLogin)}
	tag := imagekeep.Tag(img.svc.Image)
	var tagged imageupdate.Answer
	var tagErr error
	if tag != "" && (err == nil || errors.Is(err, imageupdate.ErrImageNotFound)) {
		tagged, tagErr = checker.Lookup(ctx, img.repo, tag, auth)
		access.TagRead = tagErr == nil && tagged.LoginSent == answer.LoginSent
	}
	state := imagekeep.Classify(err, access)
	if state == imagekeep.StateAvailable {
		next.ReadOK, next.ReadLogin = true, answer.LoginSent
		switch {
		case tag == "":
		case errors.Is(tagErr, imageupdate.ErrImageNotFound), tagErr == nil && tagged.Digest != img.digest:
			state = imagekeep.StateMoved
		case tagErr != nil && prev.State == imagekeep.StateMoved:
			// The tag could not be read this time, so what was known about it stays.
			state = imagekeep.StateMoved
		}
	}
	next.State, next.AskedState = imagekeep.Settle(prev.State, state), state
	if imagekeep.Confirmed(state) {
		next.CheckedAt = next.AskedAt
	}
	if errors.Is(tagErr, imageupdate.ErrRateLimited) {
		next.AskedState = imagekeep.StateRateLimited
	}
	return next
}

func (rt *Router) imageUpstreamList(ctx context.Context, st keptImageStore, images []outsideImage) (imageUpstreamResponse, error) {
	resp := imageUpstreamResponse{Images: []imageUpstreamEntry{}}
	if rt.runtimeSettings != nil {
		resp.IntervalSeconds = int(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesUpstreamCheckInterval) / time.Second)
	}
	states, err := rt.upstreamStates(ctx, st)
	if err != nil {
		return resp, err
	}
	kept, err := st.ListKeptImages(ctx)
	if err != nil {
		return resp, err
	}
	for _, img := range images {
		e := imageUpstreamEntry{App: img.svc.Name, Image: img.svc.Image, Source: docker.RegistryHost(img.svc.Image), Digest: img.digest, State: imagekeep.StateNotChecked}
		if u, ok := states[img.key()]; ok && img.digest != "" {
			e.State = u.State
			if checked := u.CheckedAt; !checked.IsZero() {
				e.CheckedAt = &checked
			}
		}
		if i := slices.IndexFunc(kept, func(k store.KeptImage) bool { return k.SourceRepo == img.repo && k.SourceDigest == img.digest }); i >= 0 {
			e.KeptID, e.CopyRef = kept[i].ID, kept[i].CopyRef
		}
		resp.Total++
		if e.State == imagekeep.StateGone {
			resp.Gone++
			if e.KeptID == "" {
				resp.GoneWithoutCopy++
			}
		}
		resp.Images = append(resp.Images, e)
	}
	return resp, nil
}

// visibleImages keeps the apps the caller holds ability on, narrowed to names when given.
func visibleImages(p bulkPrincipal, ability string, images []outsideImage, names []string) []outsideImage {
	return slices.DeleteFunc(slices.Clone(images), func(o outsideImage) bool {
		return !p.allowed(ability, o.svc.Name) || (len(names) > 0 && !slices.Contains(names, o.svc.Name))
	})
}

// handleGetImageUpstream handles GET /api/v1/images/upstream: what each registry last said
// about the images the caller's apps run.
func (rt *Router) handleGetImageUpstream(w http.ResponseWriter, r *http.Request) {
	rt.serveImageUpstream(w, r, false)
}

// handleCheckImageUpstream handles POST /api/v1/images/upstream/check.
func (rt *Router) handleCheckImageUpstream(w http.ResponseWriter, r *http.Request) {
	if agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, msgImageKeepNoAgents)
		return
	}
	rt.serveImageUpstream(w, r, true)
}

func (rt *Router) serveImageUpstream(w http.ResponseWriter, r *http.Request, check bool) {
	st, ok := rt.keptImages()
	if !ok {
		writeError(w, http.StatusNotImplemented, msgImageKeepUnavailable)
		return
	}
	var req imageUpstreamCheckRequest
	if check {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	ctx := r.Context()
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: image upstream caller", err)
		return
	}
	all, err := rt.outsideImages(ctx, rt.localImageRecords(ctx))
	if err != nil {
		rt.internalError(w, "api: list outside images failed", err)
		return
	}
	images := visibleImages(p, AbilityRead, all, req.Apps)
	var checked, skipped int
	if check {
		gap := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesUpstreamCheckGap)
		if checked, skipped, err = rt.checkUpstream(ctx, st, images, gap); err != nil {
			rt.internalError(w, "api: image upstream check failed", err)
			return
		}
	}
	resp, err := rt.imageUpstreamList(ctx, st, images)
	if err != nil {
		rt.internalError(w, "api: list image upstream states failed", err)
		return
	}
	resp.Checked, resp.Skipped = checked, skipped
	writeJSON(w, http.StatusOK, resp)
}

// goneImage is a running image its registry no longer has.
type goneImage struct {
	app, image string
	kept       bool
}

// goneImageFindings lists the gone images of all apps, hidden ones included, so callers must
// filter. It only reads stored answers.
func (rt *Router) goneImageFindings(ctx context.Context) ([]goneImage, error) {
	st, ok := rt.keptImages()
	if !ok {
		return nil, nil
	}
	rows, err := st.ListImageUpstream(ctx)
	if err != nil || !slices.ContainsFunc(rows, func(u store.ImageUpstream) bool { return u.State == imagekeep.StateGone }) {
		return nil, err
	}
	images, err := rt.outsideImages(ctx, rt.localImageRecords(ctx))
	if err != nil {
		return nil, err
	}
	list, err := rt.imageUpstreamList(ctx, st, images)
	if err != nil {
		return nil, err
	}
	var out []goneImage
	for _, e := range list.Images {
		if e.State == imagekeep.StateGone {
			out = append(out, goneImage{app: e.App, image: e.Image, kept: e.KeptID != ""})
		}
	}
	return out, nil
}

// imageUpstreamPlan remembers the last full pass, so a tick with nothing due does not list
// images and deploy history again.
type imageUpstreamPlan struct {
	interval time.Duration
	apps     string
	next     time.Time
}

func (rt *Router) imageUpstreamPass(ctx context.Context, st keptImageStore, plan *imageUpstreamPlan) error {
	interval := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesUpstreamCheckInterval)
	if interval <= 0 {
		return nil
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	var apps strings.Builder
	for _, svc := range services {
		fmt.Fprintf(&apps, "%q %q %q\n", svc.Name, svc.Image, svc.RegistryCredentialID)
	}
	if interval == plan.interval && apps.String() == plan.apps && time.Now().Before(plan.next) {
		return nil
	}
	images, err := rt.outsideImages(ctx, rt.localImageRecords(ctx))
	if err != nil {
		return err
	}
	if _, _, err := rt.checkUpstream(ctx, st, images, interval); err != nil {
		return err
	}
	states, err := rt.upstreamStates(ctx, st)
	if err != nil {
		return err
	}
	gap := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImagesUpstreamCheckGap)
	*plan = imageUpstreamPlan{interval: interval, apps: apps.String(), next: nextUpstreamAsk(states, images, interval, gap)}
	return nil
}

// nextUpstreamAsk is when the first image is due again. An unknown digest is looked for again
// after gap, since a deploy may be about to settle it.
func nextUpstreamAsk(states map[upstreamKey]store.ImageUpstream, images []outsideImage, interval, gap time.Duration) time.Time {
	now := time.Now()
	backoff := min(interval, gap)
	paused := pausedRegistries(states, backoff)
	next := now.Add(interval)
	for _, img := range images {
		due := now.Add(backoff)
		if img.digest != "" {
			prev := states[img.key()]
			wait := interval
			if prev.AskedState == imagekeep.StateRateLimited {
				wait = backoff
			}
			due = prev.AskedAt.Add(wait)
			if until := paused[docker.RegistryHost(img.repo)]; until.After(due) {
				due = until
			}
		}
		if due.Before(next) {
			next = due
		}
	}
	return next
}

// RunImageUpstreamChecker asks about each running outside image once per interval until ctx ends.
func (rt *Router) RunImageUpstreamChecker(ctx context.Context) {
	st, ok := rt.keptImages()
	if !ok || rt.runtimeSettings == nil {
		return
	}
	var plan imageUpstreamPlan
	footprint.After(ctx, imageUpstreamPoll, imageUpstreamPoll, func(ctx context.Context) {
		if err := rt.imageUpstreamPass(ctx, st, &plan); err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: scheduled image upstream check failed", slog.String("error", err.Error()))
		}
	})
}
