package deploy

import (
	"context"
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// errCandidateBuilt stops a deploy after its build and gates, before desired state is written.
var errCandidateBuilt = errors.New("deploy: candidate built")

// CandidateBuilder is the part of Pipeline a candidate build needs.
type CandidateBuilder interface {
	Deploy(ctx context.Context, req Request, progress func(build.ProgressEvent)) (string, error)
}

// BuildCandidate runs req through the normal deploy path, every build, scan and
// supply chain gate included, and stops at the point where the app would change.
// It returns the image and, for a local build, its image ID.
func BuildCandidate(ctx context.Context, b CandidateBuilder, req Request, progress func(build.ProgressEvent)) (image, imageID string, err error) {
	reached := false
	req.Candidate = true
	req.RefreshDesired = func(_ context.Context, desired *store.DesiredService) error {
		reached, image, imageID = true, desired.Image, desired.ImageID
		return errCandidateBuilt
	}
	// A second stop: whatever the pipeline does with the hook above, nothing is saved.
	req.Commit = func() error { return errCandidateBuilt }
	_, err = b.Deploy(ctx, req, progress)
	switch {
	case err == nil:
		return "", "", errors.New("deploy: candidate build did not stop before the app changed")
	case !errors.Is(err, errCandidateBuilt):
		return "", "", err
	case !reached || image == "":
		return "", "", errors.New("deploy: candidate build produced no image")
	}
	return image, imageID, nil
}

// CandidateService is the service that runs image beside app under name: the app's
// config with one replica and no volumes, host ports or hooks, so it can neither
// touch the app's files nor take its ports. host is its only address. Init containers and
// sidecars get the app's variables and may migrate its database, so they run only with withHelpers.
func CandidateService(app store.DesiredService, name, host, image, imageID string, keepCaps, withHelpers bool) store.DesiredService {
	svc := app
	svc.Name, svc.Domains = name, []string{host}
	svc.Image, svc.ImageID, svc.ImageIDRef = image, "", ""
	if imageID != "" {
		// A local build exists in no registry, so it must never be pulled.
		svc.ImageID, svc.ImageIDRef, svc.PullPolicy = imageID, image, ""
	}
	if !keepCaps {
		svc.GrantedCaps = nil
	}
	if !withHelpers {
		svc.InitContainers, svc.Sidecars = nil, nil
	}
	svc.Labels = reservedLabels(app.Labels)
	svc.Rev, svc.CheckRev, svc.EnvDirty, svc.RestartNonce = 0, false, false, ""
	svc.Replicas, svc.ReplicaNodes, svc.Workload, svc.PerNodeDrain, svc.Strategy = 1, nil, "", "", ""
	svc.Volumes, svc.BindMounts, svc.NextImageCache = nil, nil, ""
	svc.HostPort, svc.PublishedPorts, svc.BindAddress = nil, nil, ""
	svc.Hooks, svc.ProcessUpdate, svc.SkipRelease, svc.ProcessAttemptID = nil, nil, false, ""
	// Other services reach the live app by these names.
	svc.InternalDNSNames = nil
	svc.Suspended, svc.MaintenanceHold = false, ""
	svc.AutoRollbackOnCrashloop, svc.AutoRollbackOnSLOBurn = false, ""
	svc.ExecEnabled, svc.BadgeEnabled = false, false
	return svc
}

// reservedLabels drops operator labels: a proxy or monitor that reads them would take the copy for the live app.
func reservedLabels(labels map[string]string) map[string]string {
	var out map[string]string
	for k, v := range labels {
		if strings.HasPrefix(k, spec.ReservedLabelPrefix) {
			if out == nil {
				out = map[string]string{}
			}
			out[k] = v
		}
	}
	return out
}
