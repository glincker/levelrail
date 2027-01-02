package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/preview"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type previewNotifier interface {
	NotifyReady(app, image, runningImageID string)
}

// previewRolloutRecorder forwards rollout records to inner and tells the
// preview manager whenever a release is observed serving.
type previewRolloutRecorder struct {
	inner  application.RolloutRecorder
	notify previewNotifier
}

func (p previewRolloutRecorder) RecordRollout(ctx context.Context, serviceName, image, state, runningImageID string) error {
	err := p.inner.RecordRollout(ctx, serviceName, image, state, runningImageID)
	if state == store.RolloutStateServing && p.notify != nil {
		p.notify.NotifyReady(serviceName, image, runningImageID)
	}
	return err
}

func (p previewRolloutRecorder) RecordRolloutFailure(ctx context.Context, serviceName, image, reason string) error {
	return p.inner.RecordRolloutFailure(ctx, serviceName, image, reason)
}

func (p previewRolloutRecorder) RecordInspectFailure(ctx context.Context, serviceName, image, reason string) (string, error) {
	if r, ok := p.inner.(application.InspectFailureRecorder); ok {
		return r.RecordInspectFailure(ctx, serviceName, image, reason)
	}
	return "", nil
}

func (p previewRolloutRecorder) RecoverInspectFailure(ctx context.Context, serviceName, image, attemptID, runningImageID string) error {
	if r, ok := p.inner.(application.InspectFailureRecorder); ok {
		return r.RecoverInspectFailure(ctx, serviceName, image, attemptID, runningImageID)
	}
	return nil
}

// rolloutRecorderFor wraps db with the preview hook when a manager exists.
func rolloutRecorderFor(db *store.DB, notify previewNotifier) application.RolloutRecorder {
	if notify == nil {
		return db
	}
	return previewRolloutRecorder{inner: db, notify: notify}
}

// previewResolver maps an app to the current release and its Docker network.
type previewResolver struct {
	db            *store.DB
	runtime       previewContainerInspector
	sql           *preview.SQLStore
	networkPrefix string
	localNodeID   string
}

func (r previewResolver) Resolve(ctx context.Context, app, image string) (preview.Target, error) {
	svc, err := r.db.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return preview.Target{}, &preview.SkipError{Reason: "app_gone"}
	}
	if err != nil {
		return preview.Target{}, fmt.Errorf("load app %q: %w", app, err)
	}
	if image != "" && svc.Image != image {
		return preview.Target{}, &preview.SkipError{Reason: "superseded"}
	}
	id, err := r.sql.LatestServingDeployment(ctx, app, svc.Image)
	if err != nil {
		return preview.Target{}, err
	}
	if id == "" {
		return preview.Target{}, &preview.SkipError{Reason: "not_serving"}
	}
	skip := func(reason, detail string) error {
		return &preview.SkipError{DeploymentID: id, Reason: reason, Detail: detail}
	}
	switch {
	case svc.NodeID != "" && svc.NodeID != r.localNodeID && len(svc.Domains) > 0:
		// No agent protocol change: a remote app is rendered through its public address.
		return preview.Target{DeploymentID: id, Image: svc.Image, PublicURL: "https://" + svc.Domains[0]}, nil
	case svc.NodeID != "" && svc.NodeID != r.localNodeID:
		return preview.Target{}, skip(preview.ReasonRemoteNode, "the app runs on another node and has no public address")
	case svc.AppID == "":
		return preview.Target{}, skip(preview.ReasonNoAppNetwork, "the app has no private network to capture from")
	case svc.Port <= 0:
		return preview.Target{}, skip(preview.ReasonNoAppNetwork, "the app declares no port")
	}
	state, err := r.runtime.InspectByName(ctx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
	if err != nil {
		return preview.Target{}, fmt.Errorf("inspect container of %q: %w", app, err)
	}
	if state == nil || !state.Running {
		return preview.Target{}, skip(preview.ReasonUnreachable, "the app is not running")
	}
	network := application.NetworkName(r.networkPrefix, svc.AppID)
	return preview.Target{
		DeploymentID: id, Image: svc.Image,
		Network: network, Host: releaseHost(state, network, svc), Port: svc.Port,
	}, nil
}

// releaseHost addresses this release's own container: while the old release
// drains, the service alias resolves to both.
func releaseHost(state *docker.ContainerState, network string, svc *store.DesiredService) string {
	for _, n := range state.Networks {
		if n.Name == network && n.IPAddress != "" {
			return n.IPAddress
		}
	}
	return application.ServiceAlias(svc)
}

// previewContainerInspector looks up a service's running container.
type previewContainerInspector interface {
	InspectByName(ctx context.Context, name string) (*docker.ContainerState, error)
}

// ResolveMeta targets the release's published loopback port, the same route
// the ingress controller proxies through, so it works without joining the
// app's Docker network.
func (r previewResolver) ResolveMeta(ctx context.Context, app, image string) (preview.MetaTarget, error) {
	svc, err := r.db.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return preview.MetaTarget{}, &preview.SkipError{Reason: "app_gone"}
	}
	if err != nil {
		return preview.MetaTarget{}, fmt.Errorf("load app %q: %w", app, err)
	}
	if image != "" && svc.Image != image {
		return preview.MetaTarget{}, &preview.SkipError{Reason: "superseded"}
	}
	id, err := r.sql.LatestServingDeployment(ctx, app, svc.Image)
	if err != nil {
		return preview.MetaTarget{}, err
	}
	if id == "" {
		return preview.MetaTarget{}, &preview.SkipError{Reason: "not_serving"}
	}
	skip := func(reason, detail string) error {
		return &preview.SkipError{DeploymentID: id, Reason: reason, Detail: detail}
	}
	if svc.NodeID != "" && svc.NodeID != r.localNodeID {
		return preview.MetaTarget{}, skip(preview.ReasonRemoteNode, "the app runs on another node")
	}
	state, err := r.runtime.InspectByName(ctx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
	if err != nil {
		return preview.MetaTarget{}, fmt.Errorf("inspect container of %q: %w", app, err)
	}
	var binding docker.PortBinding
	published := false
	if state != nil && state.Running {
		binding, published = application.AppBinding(state.Ports, svc)
	}
	if !published {
		return preview.MetaTarget{}, skip(preview.ReasonUnreachable, "the app has no published port to read")
	}
	return preview.MetaTarget{
		DeploymentID: id, Image: svc.Image,
		Dial: "127.0.0.1:" + strconv.Itoa(binding.HostPort),
		Host: application.ServiceAlias(svc), Port: svc.Port, Domains: svc.Domains,
	}, nil
}

// Renderable limits automatic renders to web and static apps that serve a page.
func (r previewResolver) Renderable(ctx context.Context, app string) (bool, error) {
	svc, err := r.db.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load app %q: %w", app, err)
	}
	return api.RenderableApp(*svc), nil
}

func (r previewResolver) CurrentDeployment(ctx context.Context, app string) (string, error) {
	svc, err := r.db.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load app %q: %w", app, err)
	}
	return r.sql.LatestSucceededDeployment(ctx, app, svc.Image)
}

func (r previewResolver) AppExists(ctx context.Context, app string) (bool, error) {
	_, err := r.db.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load app %q: %w", app, err)
	}
	return true, nil
}

// newPreviewManager builds the preview manager and starts its sweep.
func newPreviewManager(ctx context.Context, logger *slog.Logger, db *store.DB, client *docker.Client, dataDir, namespace, localNodeID string) *preview.Manager {
	cfg := preview.ConfigFromEnv(os.LookupEnv, logger)
	sqlStore := preview.NewSQLStore(db)
	settings := runtimesettings.New(db, os.LookupEnv)
	m := preview.New(cfg, preview.Deps{
		Store:     sqlStore,
		Resolver:  previewResolver{db: db, runtime: client, sql: sqlStore, networkPrefix: namespace, localNodeID: localNodeID},
		Runner:    preview.NewDockerRunner(client),
		DataDir:   dataDir,
		Namespace: namespace,
		Logger:    logger,
	}, preview.WithLive(func(c context.Context) preview.Live { return liveFromSettings(c, settings) }))
	m.Start(ctx)
	return m
}

// liveFromSettings maps the runtime settings to the manager's live values.
func liveFromSettings(ctx context.Context, s *runtimesettings.Service) preview.Live {
	r := s.PreviewRender(ctx)
	mode, err := preview.ParseMode(r.DefaultMode)
	if err != nil || mode == preview.ModeOff {
		mode = preview.ModeScreenshot
	}
	return preview.Live{
		DefaultMode: mode, MaxConcurrent: r.MaxConcurrent,
		MinInterval:   time.Duration(r.MinInterval) * time.Second,
		RenderTimeout: time.Duration(r.RenderTimeout) * time.Second,
		IdleStop:      time.Duration(r.IdleStop) * time.Second,
		MemoryMB:      int64(r.MemoryMB), CPUs: float64(r.CPUMillis) / 1000,
	}
}
