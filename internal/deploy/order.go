package deploy

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/store"
)

// ErrSuperseded marks a deploy that was not applied because a newer one
// already was. Match it with errors.Is.
var ErrSuperseded = errors.New("deploy superseded")

// SupersededError says why a deploy was not applied.
type SupersededError struct {
	// Reason is store.DeployReasonSuperseded or store.DeployReasonStale.
	Reason  string
	Message string
}

func (e *SupersededError) Error() string { return e.Message }

// Is lets errors.Is(err, ErrSuperseded) match.
func (e *SupersededError) Is(target error) bool { return target == ErrSuperseded }

// SupersededReason returns the recorded reason for a superseded deploy error.
func SupersededReason(err error) (string, bool) {
	var s *SupersededError
	if errors.As(err, &s) {
		return s.Reason, true
	}
	return "", false
}

// CheckOrder rejects an automatic deploy that would overwrite newer desired
// state. Manual deploys and explicit rollbacks always pass.
func CheckOrder(c store.DeployCursor, o store.DeployOrder) error {
	if !o.Automatic {
		return nil
	}
	if o.Sequence > 0 && c.AppliedSequence > o.Sequence {
		return &SupersededError{Reason: store.DeployReasonSuperseded, Message: fmt.Sprintf("superseded: deploy #%d was triggered after this one (#%d) and is already applied", c.AppliedSequence, o.Sequence)}
	}
	if o.CommitSHA == "" || c.CommitSHA == "" || o.CommitSHA == c.CommitSHA {
		return nil
	}
	if c.Before == o.CommitSHA {
		return &SupersededError{Reason: store.DeployReasonStale, Message: fmt.Sprintf("stale commit: %s is the parent of the already deployed %s", short(o.CommitSHA), short(c.CommitSHA))}
	}
	if !o.CommitAt.IsZero() && !c.CommitAt.IsZero() && o.CommitAt.Before(c.CommitAt) {
		return &SupersededError{Reason: store.DeployReasonStale, Message: fmt.Sprintf("stale commit: %s is older than the already deployed %s", short(o.CommitSHA), short(c.CommitSHA))}
	}
	return nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// OrderedStore saves desired state guarded by deploy ordering.
type OrderedStore interface {
	SaveDesiredServiceOrdered(ctx context.Context, svc store.DesiredService, order store.DeployOrder, check store.DeployOrderCheck) error
}

// AttemptRecorder stamps a deploy attempt with the content it resolved to.
type AttemptRecorder interface {
	SetDeployAttemptDigest(ctx context.Context, id, digest, reason string) error
}

// WithOrderedStore enables the stale-deploy guard for requests that carry
// an Order.
func WithOrderedStore(s OrderedStore) Option {
	return func(p *Pipeline) { p.ordered = s }
}

// PortAdmitter checks a spec-built service's host ports against every other
// claim on this server; release runs after the save, like the API's own check.
type PortAdmitter interface {
	AdmitPublishedPorts(ctx context.Context, desired store.DesiredService) (release func(), err error)
}

// NameAdmitter refuses a new service name that is reserved or held by another kind,
// before any secret is stored under it; an existing service passes.
type NameAdmitter interface {
	AdmitNewServiceName(ctx context.Context, name string) error
}

// HelperImageAdmitter vets the init container and sidecar images of a service about to be saved
// with the gates its own image takes. desired carries the app's project; the returned service has
// the images that were checked, with a tag resolved to a digest where a rule needs one.
// previewParent is the app a preview copies, "" for any other deploy.
type HelperImageAdmitter interface {
	AdmitHelperImages(ctx context.Context, desired store.DesiredService, previewParent string) (store.DesiredService, error)
}

// PolicyAdmitter judges what a spec deploy is about to build, run and save.
type PolicyAdmitter interface {
	// AdmitDeployPolicy checks the deploy policy. desired carries the app's project; previewParent is the
	// app a preview copies, "" for any other deploy. A preview has no data of its own to protect.
	AdmitDeployPolicy(ctx context.Context, desired store.DesiredService, previewParent string) error
	// AdmitRunImage refuses a prebuilt image this server built for another app.
	AdmitRunImage(ctx context.Context, name, image string) error
	// AdmitBuildRepo claims the repo a build writes to; release runs when the deploy failed.
	AdmitBuildRepo(ctx context.Context, name, repo string) (release func(), err error)
}

// ResolvedPolicyHook judges the content an image deploy resolved to, before it is saved. A tag says nothing
// about its content until then.
type ResolvedPolicyHook interface {
	AdmitResolvedImage(ctx context.Context, svc store.DesiredService) error
}

// defaultResolvedPolicy is the process-wide gate every ImageTrigger falls back to.
var defaultResolvedPolicy atomic.Pointer[ResolvedPolicyHook]

// SetDefaultResolvedPolicy installs the shared gate used by triggers that set no hook of their own.
func SetDefaultResolvedPolicy(h ResolvedPolicyHook) {
	if h == nil {
		defaultResolvedPolicy.Store(nil)
		return
	}
	defaultResolvedPolicy.Store(&h)
}

func (t ImageTrigger) policyHook() ResolvedPolicyHook {
	if t.Policy != nil {
		return t.Policy
	}
	if h := defaultResolvedPolicy.Load(); h != nil {
		return *h
	}
	return nil
}

type unresolvedImageKey struct{}

// ImageUnresolved reports that the policy is asked about a tag whose content is still unknown and that
// it will be asked again once the digest is.
func ImageUnresolved(ctx context.Context) bool {
	unresolved, _ := ctx.Value(unresolvedImageKey{}).(bool)
	return unresolved
}

// ErrGainedMounts refuses a save that adds host mounts beside env that chooses what runs.
var ErrGainedMounts = errors.New("this deploy adds host mounts to an app whose variables choose what it runs: a user with the root ability must run one deploy with the spec")

// GainedMountsFor is ErrGainedMounts naming the service it refused.
func GainedMountsFor(service string) error {
	return fmt.Errorf("service %q: %w", service, ErrGainedMounts)
}

// MountAdmitter checks host mounts a save adds when no live root caller is behind it.
type MountAdmitter interface {
	// HoldMountedApp keeps other writes of the app out until release. The save runs under the returned context.
	HoldMountedApp(ctx context.Context, name string) (held context.Context, release func())
	// AdmitGainedMounts judges next, the merged row about to be saved. approved carries only the env a root
	// approved spec sets itself. release runs after the save.
	AdmitGainedMounts(ctx context.Context, next, approved store.DesiredService) (release func(), err error)
}

// releaseKeeper is an optional PortAdmitter part. ReleaseKeeper runs before the save of a deploy, and what it returns
// after it, so a rebuild that changed nothing leaves a stopped app on its released settings.
type releaseKeeper interface {
	ReleaseKeeper(ctx context.Context, name string) func(ctx context.Context)
}

// SetNameAdmitter installs the admitter after construction, like SetPortAdmitter.
func (p *Pipeline) SetNameAdmitter(a NameAdmitter) { p.names = a }

// SetHelperImageAdmitter installs the admitter after construction, like SetPortAdmitter.
func (p *Pipeline) SetHelperImageAdmitter(a HelperImageAdmitter) { p.helpers = a }

// SetPolicyAdmitter installs the admitter after construction, like SetPortAdmitter.
func (p *Pipeline) SetPolicyAdmitter(a PolicyAdmitter) { p.policies = a }

// SetMountAdmitter installs the admitter after construction, like SetPortAdmitter.
func (p *Pipeline) SetMountAdmitter(a MountAdmitter) { p.mounts = a }

func (p *Pipeline) admitDeployPolicy(ctx context.Context, req Request, desired store.DesiredService) error {
	if p.policies == nil {
		return nil
	}
	desired.ProjectID = p.requestProjectID(ctx, req, desired.Name)
	if desired.ProjectID == projectUnresolved {
		return errors.New("deploy policy: the app's project could not be read, try the deploy again")
	}
	parent, err := previewParentOf(req)
	if err != nil {
		return err
	}
	// The save applies the autoscaler's count, so that is the count to judge.
	if err := p.applyAutoscaleReplicas(ctx, req, &desired); err != nil {
		return err
	}
	return p.policies.AdmitDeployPolicy(ctx, desired, parent)
}

// previewParentOf is the app a preview copies, "" for any other deploy. A single service preview names it
// only as the stored app it was built from.
func previewParentOf(req Request) (string, error) {
	switch {
	case !req.Preview:
		return "", nil
	case req.PreviewParent != "":
		return req.PreviewParent, nil
	case req.Stored != nil && req.Stored.Name != "":
		return req.Stored.Name, nil
	}
	return "", errors.New("the app this preview belongs to is unknown, so its environment's rules cannot be checked")
}

// admitHelperImages checks helpers on every deploy, like the app image, so an old row gets no pass.
func (p *Pipeline) admitHelperImages(ctx context.Context, req Request, desired *store.DesiredService) error {
	if p.helpers == nil || len(desired.InitContainers)+len(desired.Sidecars) == 0 {
		return nil
	}
	candidate := *desired
	candidate.ProjectID = p.requestProjectID(ctx, req, desired.Name)
	if candidate.ProjectID == projectUnresolved {
		return errors.New("helper images: the app's project could not be read")
	}
	parent, err := previewParentOf(req)
	if err != nil {
		return fmt.Errorf("helper images: %w", err)
	}
	admitted, err := p.helpers.AdmitHelperImages(ctx, candidate, parent)
	if err != nil {
		return fmt.Errorf("helper images: %w", err)
	}
	desired.InitContainers, desired.Sidecars = admitted.InitContainers, admitted.Sidecars
	return nil
}

// SetPortAdmitter installs the admitter after construction, since the API
// router that implements it is built after the pipeline.
func (p *Pipeline) SetPortAdmitter(a PortAdmitter) { p.ports = a }

// WithAttemptRecorder records resolved digests on the request's attempt.
func WithAttemptRecorder(r AttemptRecorder) Option {
	return func(p *Pipeline) { p.attempts = r }
}

// saveDesired writes desired through the ordering guard when the request
// carries an Order and the pipeline has an ordered store.
func (p *Pipeline) saveDesired(ctx context.Context, req Request, desired store.DesiredService) (held bool, err error) {
	if err := p.admitHelperImages(ctx, req, &desired); err != nil {
		return false, err
	}
	if err := p.applyAutoscaleReplicas(ctx, req, &desired); err != nil {
		return false, err
	}
	// Before any port or quota lock and the point of no return: a backup is slow and stays cancelable.
	locked, err := p.publishLocked(ctx, req)
	if err != nil {
		return false, err
	}
	if err := p.snapshotBeforeSave(ctx, req, locked); err != nil {
		return false, err
	}
	gated := p.mounts != nil && !req.LiveRoot && len(desired.BindMounts) > 0
	var approved store.DesiredService
	if gated {
		if req.specApproved {
			approved = desired
		}
		// Taken before the port and quota locks, the order every app write uses.
		var release func()
		ctx, release = p.mounts.HoldMountedApp(ctx, desired.Name)
		defer release()
	}
	// A preview runs beside the main app, so it must not bind the same host ports.
	if req.Preview {
		desired.HostPort, desired.PublishedPorts = nil, nil
	}
	if p.ports != nil && (desired.HostPort != nil || len(desired.PublishedPorts) > 0) {
		release, err := p.ports.AdmitPublishedPorts(ctx, desired)
		if err != nil {
			return false, fmt.Errorf("host ports: %w", err)
		}
		defer release()
	}
	if req.RefreshDesired != nil {
		if err := req.RefreshDesired(ctx, &desired); err != nil {
			return false, err
		}
	}
	if err := commitPoint(req); err != nil {
		return false, err
	}
	if err := p.attachProcesses(req, &desired); err != nil {
		return false, err
	}
	if a, ok := p.ports.(processQuotaAdmitter); ok {
		release, err := a.AdmitProcessQuota(ctx, desired)
		if err != nil {
			return false, fmt.Errorf("processes: %w", err)
		}
		defer release()
	}
	desired.ProcessAttemptID = req.AttemptID
	if held, err := p.holdForLock(ctx, req, desired, locked); held || err != nil {
		return held, err
	}
	if err := p.saveStartAfter(ctx, req); err != nil {
		return false, err
	}
	written, err := p.persistFileSecrets(ctx, &desired)
	if err != nil {
		return false, err
	}
	save := p.store.SaveDesiredService
	if req.Order != nil && p.ordered != nil {
		save = func(ctx context.Context, svc store.DesiredService) error {
			return p.ordered.SaveDesiredServiceOrdered(ctx, svc, *req.Order, CheckOrder)
		}
	}
	if gated {
		write := save
		// Every attempt is judged, since a retry carries env another writer saved meanwhile.
		save = func(ctx context.Context, svc store.DesiredService) error {
			release, err := p.mounts.AdmitGainedMounts(ctx, svc, approved)
			if errors.Is(err, ErrGainedMounts) {
				return GainedMountsFor(svc.Name)
			}
			if err != nil {
				return err
			}
			defer release()
			return write(ctx, svc)
		}
	}
	var keepRelease func(context.Context)
	if k, ok := p.ports.(releaseKeeper); ok {
		keepRelease = k.ReleaseKeeper(ctx, desired.Name)
	}
	err = p.saveRebasedFromSpec(ctx, req, desired, save)
	if err == nil && keepRelease != nil {
		keepRelease(ctx)
	}
	if err != nil {
		p.dropUnsavedFileSecrets(ctx, desired.Name, written)
	}
	if errors.Is(err, store.ErrDesiredImageRefused) {
		err = errors.Join(err, p.setGateBlocked(ctx, req, true))
	}
	if err == nil && req.AfterSave != nil {
		err = req.AfterSave(ctx, desired.Name)
	}
	return false, err
}

// saveRebasedFromSpec writes the spec-built service with a revision check so env edited
// during a long build is merged in rather than overwritten; only this deploy's own
// env changes relative to the row seen at deploy start are applied.
func (p *Pipeline) saveRebasedFromSpec(ctx context.Context, req Request, desired store.DesiredService, save func(context.Context, store.DesiredService) error) error {
	g, ok := p.store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	})
	if !ok || req.baseline == nil {
		return save(ctx, desired)
	}
	base := *req.baseline
	cur, err := g.GetDesiredService(ctx, desired.Name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return save(ctx, desired)
	}
	if err != nil {
		return err
	}
	rebase := func(mine, fresh store.DesiredService) store.DesiredService {
		return rebaseBuiltEnv(base, mine, fresh)
	}
	desired = rebase(desired, *cur)
	_, err = store.SaveRebased(ctx, desired, g.GetDesiredService, save, func(fresh store.DesiredService) store.DesiredService {
		return rebase(desired, fresh)
	})
	return err
}

// rebaseBuiltEnv rebases env onto fresh. A new image gets new containers that read
// every saved value, so only a same-image save can leave env pending a restart.
func rebaseBuiltEnv(base, mine, fresh store.DesiredService) store.DesiredService {
	out := store.RebaseEnvColumns(base, mine, fresh)
	if out.Image != fresh.Image {
		out.EnvDirty = false
	}
	return out
}

func (p *Pipeline) recordDigest(ctx context.Context, req Request, res ImageResolution) {
	if p.attempts == nil || req.AttemptID == "" || (res.Digest == "" && res.Reason == "") {
		return
	}
	if err := p.attempts.SetDeployAttemptDigest(ctx, req.AttemptID, res.Digest, res.Reason); err != nil {
		p.logger.Warn("deploy: record attempt digest failed", "attempt_id", req.AttemptID, "error", err.Error())
	}
}

func commitPoint(req Request) error {
	if req.Commit == nil {
		return nil
	}
	return req.Commit()
}

// captureBaseline reads the stored row once at deploy start; nil when the store cannot re-read or the app is new.
func (p *Pipeline) captureBaseline(ctx context.Context, name string) *store.DesiredService {
	g, ok := p.store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	})
	if !ok {
		return nil
	}
	cur, err := g.GetDesiredService(ctx, name)
	if err != nil {
		return nil
	}
	return cur
}
