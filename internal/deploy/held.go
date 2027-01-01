package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// Held request kinds, each replayed by its own ReleaseHandler.
const (
	HeldKindImage = "image"
	// HeldKindBuild is a queued manual build, replayed from Build.
	HeldKindBuild = "build"
	HeldKindGit   = "git"
	// HeldKindPush is a git push parked for approval, replayed from the push mirror.
	HeldKindPush = "push"
	// HeldKindCompose is a compose deploy parked for approval, replayed from Compose.
	HeldKindCompose = "compose"
)

// HeldRequest is what a held deploy needs to be replayed after its freeze.
type HeldRequest struct {
	Kind string `json:"kind"`
	// BulkRebuild marks a bulk base image rebuild, which the queue starts a few at a time.
	BulkRebuild bool `json:"bulk_rebuild,omitempty"`
	// AutoRebuild marks a bulk rebuild no person asked for, so its opt-in and window are checked again at start.
	AutoRebuild bool      `json:"auto_rebuild,omitempty"`
	Image       string    `json:"image,omitempty"`
	CheckoutRef string    `json:"checkout_ref,omitempty"`
	CommitLabel string    `json:"commit_label,omitempty"`
	CommitSHA   string    `json:"commit_sha,omitempty"`
	Before      string    `json:"before,omitempty"`
	CommitAt    time.Time `json:"commit_at,omitempty"`
	// Sequence is the original trigger order of a retry, so the retry cannot overtake a newer deploy.
	Sequence int64 `json:"sequence,omitempty"`
	// LostImage marks the rebuild of the running commit after its image vanished. App protection does not
	// stop it, or a protected app would stay down. Only the control plane sets it.
	LostImage bool `json:"lost_image,omitempty"`
	// Branch lets a newer queued deploy supersede older ones of the same branch.
	Branch string `json:"branch,omitempty"`
	// FreezeNote is set when a manual deploy overrode a freeze window, so the
	// queue does not hold it behind that window again.
	FreezeNote string `json:"freeze_note,omitempty"`
	// Build is a queued manual build's original request body. Its args, URLs and inline files can carry
	// secrets, so it is sealed and cleared like BuildArgs below.
	Build       json.RawMessage `json:"build,omitempty"`
	BuildSealed []byte          `json:"build_sealed,omitempty"`
	// BuildArgs are the trigger build args a replay passes to the build again. A stored row has them in
	// plain text only when there was no master key or it predates sealing; the store removes both by JSON name.
	BuildArgs       map[string]string `json:"build_args,omitempty"`
	BuildArgsSealed []byte            `json:"build_args_sealed,omitempty"`
	// PushMirror and HeldRef locate a held push: the mirror and the ref that
	// keeps its commit until the hold is decided.
	PushMirror string `json:"push_mirror,omitempty"`
	HeldRef    string `json:"held_ref,omitempty"`
	// ComposePath is the compose file a git or push hold deploys, so an approval binds it. Empty for a
	// single-service app, and on a queued or frozen deploy, which reads the connected path when it runs.
	ComposePath string `json:"compose_path,omitempty"`
	// AllowPrivateRepoAuth records the requester's ability to mint repo tokens.
	AllowPrivateRepoAuth bool `json:"allow_private_repo_auth,omitempty"`
	// BuildSettings snapshots the app's build settings at hold time, so an
	// approval binds what gets built. Nil (queued, not held) reads them at run time.
	BuildSettings *HeldBuildSettings `json:"build_settings,omitempty"`
	// Compose and its options are what an approved compose hold deploys, so the
	// approval binds the exact file. AllowBindMounts records the requester's root check.
	Compose           string              `json:"compose,omitempty"`
	ComposeSource     string              `json:"compose_source,omitempty"`
	TemplateID        string              `json:"template_id,omitempty"`
	Profiles          []string            `json:"profiles,omitempty"`
	CapGrants         map[string][]string `json:"cap_grants,omitempty"`
	DropUngrantedCaps bool                `json:"drop_ungranted_caps,omitempty"`
	AllowBindMounts   bool                `json:"allow_bind_mounts,omitempty"`
	// PortChoices are the compose port answers sent with the held deploy, authorized when it was held.
	PortChoices json.RawMessage `json:"port_choices,omitempty"`
	// ComposeVariablesSealed holds the caller's ${VAR} values encrypted, so the approved file resolves the same
	// way. The store removes it by this JSON name once the attempt is final.
	ComposeVariablesSealed []byte `json:"compose_variables_sealed,omitempty"`
	// ForceFresh builds without cache and pulls the base images again.
	ForceFresh bool `json:"force_fresh,omitempty"`
	// Retry is set on an automatic retry; it survives the attempt starting, so history can show it.
	Retry *RetryInfo `json:"retry,omitempty"`
	// RequestedBy* and Origin record who started a git deploy and through which path, so a
	// release after a freeze files its approval under them and not under the system.
	RequestedByType string `json:"requested_by_type,omitempty"`
	RequestedBy     string `json:"requested_by,omitempty"`
	RequestedByName string `json:"requested_by_name,omitempty"`
	Origin          string `json:"origin,omitempty"`
	// Pull and ReleaseID are the options of a manual image deploy that waits for its server.
	Pull      bool   `json:"pull,omitempty"`
	ReleaseID string `json:"release_id,omitempty"`
	// HookHash is the hash of the registry webhook URL a push deploy arrived on, checked again at release.
	HookHash string `json:"hook_hash,omitempty"`
	// NodeWait is set while the deploy waits for an offline server to come back.
	NodeWait *NodeWait `json:"node_wait,omitempty"`
}

// NodeWait names the offline server a held deploy waits for and when the wait ends.
type NodeWait struct {
	NodeID    string    `json:"node_id"`
	NodeName  string    `json:"node_name"`
	ExpiresAt time.Time `json:"expires_at"`
}

// IsLostImageRebuild reports whether an attempt puts back the image its app already runs.
func IsLostImageRebuild(a store.DeployAttempt) bool {
	var req HeldRequest
	return a.HeldRequest != "" && json.Unmarshal([]byte(a.HeldRequest), &req) == nil && req.LostImage
}

// ErrDeferred is returned by a release handler that could not decide yet, so the
// attempt stays held and the next tick retries it.
var ErrDeferred = errors.New("deploy: release deferred")

// ErrReleaseSuperseded is returned by a release handler when a newer deploy took its place.
var ErrReleaseSuperseded = errors.New("deploy: release superseded")

// ParkedError is returned by a release handler that parked the deploy for approval.
type ParkedError struct{ ApprovalID string }

func (e *ParkedError) Error() string { return "deploy: parked for approval " + e.ApprovalID }

// RetryInfo says which automatic retry a queued attempt is and why it exists.
type RetryInfo struct {
	Attempt int       `json:"attempt"`
	Max     int       `json:"max"`
	Code    string    `json:"code"`
	NextAt  time.Time `json:"next_at"`
	// FirstAt is when the first attempt failed, so the total wait stays capped.
	FirstAt time.Time `json:"first_at,omitempty"`
}

// HeldBuildSettings is the snapshot of store.AppBuildSettings a hold carries.
type HeldBuildSettings struct {
	Target   string `json:"target,omitempty"`
	NoCache  bool   `json:"no_cache,omitempty"`
	Provider string `json:"provider,omitempty"`
	// DockerfileOverride and Patches bind the approved source changes to the hold.
	DockerfileOverride string      `json:"dockerfile_override,omitempty"`
	Patches            []HeldPatch `json:"patches,omitempty"`
	Platforms          []string    `json:"platforms,omitempty"`
}

// HeldPatch is a source patch as a hold stores it.
type HeldPatch struct {
	Name string `json:"name"`
	Diff string `json:"diff"`
}

// HeldStore is the store surface holding and releasing needs.
type HeldStore interface {
	SaveDeployAttempt(ctx context.Context, a store.DeployAttempt) error
	ListHeldDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error)
	TransitionDeployAttempt(ctx context.Context, id, from, to, reason string) (bool, error)
}

// HoldDeploy records an automatic deploy parked by a freeze window.
func HoldDeploy(ctx context.Context, st HeldStore, serviceName, image, source string, req HeldRequest, status FreezeStatus) (string, error) {
	reason := store.DeployReasonFrozen
	if !status.Until.IsZero() {
		reason += " until " + status.Until.UTC().Format(time.RFC3339)
	}
	return holdDeploy(ctx, st, serviceName, image, source, req, reason)
}

// HoldForNode records a deploy that waits for its offline server. note is added to the reason.
func HoldForNode(ctx context.Context, st HeldStore, serviceName, image, source string, req HeldRequest, wait NodeWait, note string) (string, error) {
	req.NodeWait = &wait
	return holdDeploy(ctx, st, serviceName, image, source, req, strings.TrimSpace(NodeWaitReason(wait)+" "+note))
}

// NodeWaitReason is the stored reason of a deploy that waits for wait's server.
func NodeWaitReason(wait NodeWait) string {
	return store.DeployReasonNodeOffline + ": server " + wait.NodeName + " is offline"
}

func holdDeploy(ctx context.Context, st HeldStore, serviceName, image, source string, req HeldRequest, reason string) (string, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("deploy: hold %q: marshal: %w", serviceName, err)
	}
	id, err := store.NewDeployAttemptID()
	if err != nil {
		return "", fmt.Errorf("deploy: hold %q: %w", serviceName, err)
	}
	if req.Origin != "" {
		source = req.Origin
	}
	if err := st.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: id, ServiceName: serviceName, Image: image, CommitSHA: req.CommitSHA,
		Source: source, Status: store.DeployAttemptStatusHeld, StartedAt: time.Now(),
		Reason: reason, HeldRequest: string(payload),
	}); err != nil {
		return "", fmt.Errorf("deploy: hold %q: %w", serviceName, err)
	}
	return id, nil
}

// ReleaseHandler replays one held request of its kind.
type ReleaseHandler func(ctx context.Context, attempt store.DeployAttempt, req HeldRequest) error

// GateVerdict is what a ReleaseGate decides about a held deploy.
type GateVerdict int

// The verdicts of a ReleaseGate. Expired and superseded end the deploy without running it.
const (
	GateOpen GateVerdict = iota
	GateWait
	GateExpired
	GateSuperseded
)

// ReleaseGate is asked on every pass before a held deploy runs. frozen says a freeze window blocks it now.
type ReleaseGate func(ctx context.Context, a store.DeployAttempt, frozen bool) (GateVerdict, string)

// Releaser replays held deploys once their service is no longer frozen.
// Only the newest held deploy per service runs; older ones are superseded.
type Releaser struct {
	Store    HeldStore
	Freeze   FreezeStore
	Handlers map[string]ReleaseHandler
	// Gate, when set, can keep a deploy waiting or end it. Expired is called once for a deploy it let expire.
	Gate    ReleaseGate
	Expired func(ctx context.Context, a store.DeployAttempt, reason string)
	// Own, when set, claims an attempt before it is marked running and returns the func that lets it go.
	Own func(id string) func()
	// Spawn, when set, runs each replay detached, so one long deploy does not hold up the others.
	Spawn  func(run func())
	Logger *slog.Logger
	Now    func() time.Time
}

// ReleaseDue releases every service whose freeze has ended, returning how
// many deploys were replayed, or started when Spawn is set.
func (r Releaser) ReleaseDue(ctx context.Context) (int, error) {
	held, err := r.Store.ListHeldDeployAttempts(ctx)
	if err != nil {
		return 0, fmt.Errorf("deploy: release held deploys: %w", err)
	}
	newest := map[string]store.DeployAttempt{}
	var order []string
	for _, a := range held {
		if prev, ok := newest[a.ServiceName]; ok {
			r.transition(ctx, prev.ID, store.DeployAttemptStatusSuperseded, store.DeployReasonSuperseded)
		} else {
			order = append(order, a.ServiceName)
		}
		newest[a.ServiceName] = a
	}
	released := 0
	for _, svc := range order {
		a := newest[svc]
		status, err := CheckFreeze(ctx, r.Freeze, svc, r.now())
		if err != nil {
			r.logger().Warn("deploy: release held: check freeze failed", slog.String("service", svc), slog.String("error", err.Error()))
			continue
		}
		// A protected app keeps its held deploy until someone unprotects it.
		if !r.admit(ctx, a, status.Frozen) || (!IsLostImageRebuild(a) && AppLockReason(ctx, r.Freeze, svc) != "") {
			continue
		}
		if r.release(ctx, a) {
			released++
		}
	}
	return released, nil
}

// admit reports whether a may run now, and ends it when the gate says its wait is over.
func (r Releaser) admit(ctx context.Context, a store.DeployAttempt, frozen bool) bool {
	if r.Gate == nil {
		return !frozen
	}
	verdict, why := r.Gate(ctx, a, frozen)
	switch verdict {
	case GateOpen:
		return !frozen
	case GateExpired:
		if r.transition(ctx, a.ID, store.DeployAttemptStatusFailed, why) && r.Expired != nil {
			r.Expired(ctx, a, why)
		}
	case GateSuperseded:
		r.transition(ctx, a.ID, store.DeployAttemptStatusSuperseded, why)
	}
	return false
}

func (r Releaser) release(ctx context.Context, a store.DeployAttempt) bool {
	var req HeldRequest
	if err := json.Unmarshal([]byte(a.HeldRequest), &req); err != nil {
		r.transition(ctx, a.ID, store.DeployAttemptStatusFailed, "held request unreadable: "+err.Error())
		return false
	}
	handler, ok := r.Handlers[req.Kind]
	if !ok {
		r.transition(ctx, a.ID, store.DeployAttemptStatusFailed, "no release handler for "+req.Kind)
		return false
	}
	disown := func() {}
	if r.Own != nil {
		disown = r.Own(a.ID)
	}
	moved, err := r.Store.TransitionDeployAttempt(ctx, a.ID, store.DeployAttemptStatusHeld, store.DeployAttemptStatusRunning, "Released")
	if err != nil || !moved {
		disown()
		return false
	}
	if r.Spawn == nil {
		defer disown()
		return r.replay(ctx, a, req, handler)
	}
	// A detached replay outlives the pass that started it.
	ctx = context.WithoutCancel(ctx)
	r.Spawn(func() {
		defer disown()
		r.replay(ctx, a, req, handler)
	})
	return true
}

// replay runs the handler of a released attempt and records its outcome. It reports false when it was put back.
func (r Releaser) replay(ctx context.Context, a store.DeployAttempt, req HeldRequest, handler ReleaseHandler) bool {
	err := handler(ctx, a, req)
	var parked *ParkedError
	switch {
	case errors.As(err, &parked):
		r.finish(ctx, a.ID, store.DeployAttemptStatusSuperseded, "Released: awaiting approval "+parked.ApprovalID)
		return true
	case errors.Is(err, ErrReleaseSuperseded):
		r.finish(ctx, a.ID, store.DeployAttemptStatusSuperseded, store.DeployReasonSuperseded)
		return true
	case errors.Is(err, ErrDeferred):
		r.finish(ctx, a.ID, store.DeployAttemptStatusHeld, "Released: "+err.Error())
		return false
	}
	if err != nil {
		r.logger().Warn("deploy: release held deploy failed", slog.String("attempt_id", a.ID), slog.String("service", a.ServiceName), slog.String("error", err.Error()))
		r.finish(ctx, a.ID, store.DeployAttemptStatusFailed, "Released: "+err.Error())
		return true
	}
	r.finish(ctx, a.ID, store.DeployAttemptStatusSucceeded, "Released")
	return true
}

// transition ends a held attempt and reports whether it was still held.
func (r Releaser) transition(ctx context.Context, id, to, reason string) bool {
	moved, err := r.Store.TransitionDeployAttempt(ctx, id, store.DeployAttemptStatusHeld, to, reason)
	if err != nil {
		r.logger().Warn("deploy: transition held deploy failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
	return err == nil && moved
}

func (r Releaser) finish(ctx context.Context, id, to, reason string) {
	if _, err := r.Store.TransitionDeployAttempt(ctx, id, store.DeployAttemptStatusRunning, to, reason); err != nil {
		r.logger().Warn("deploy: finish released deploy failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
}

// Run calls ReleaseDue every interval until ctx ends.
func (r Releaser) Run(ctx context.Context, interval time.Duration) {
	footprint.After(ctx, 0, interval, func(ctx context.Context) {
		if _, err := r.ReleaseDue(ctx); err != nil {
			r.logger().Warn("deploy: release held deploys failed", slog.String("error", err.Error()))
		}
	})
}

func (r Releaser) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r Releaser) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}
