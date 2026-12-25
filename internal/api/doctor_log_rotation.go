package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

type containerLister interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
}

var errNoLogInspector = errors.New("container log settings are not available from this client")

type logRotationScan struct {
	unbounded        []docker.ContainerState
	checked, running int
}

// scanLogRotation inspects running containers one by one, up to a cap. It only reads.
func (rt *Router) scanLogRotation(ctx context.Context) (logRotationScan, error) {
	var out logRotationScan
	lister, okL := rt.dockerPinger.(containerLister)
	insp, okI := rt.dockerPinger.(docker.LogRotationInspector)
	if !okL || !okI {
		return out, errNoLogInspector
	}
	all, err := lister.ListByPrefix(ctx, "")
	if err != nil {
		return out, fmt.Errorf("could not list containers: %w", err)
	}
	limit := int(envFloat("APP_DOCTOR_LOG_ROTATION_MAX_INSPECT", 50))
	for _, c := range all {
		if !c.Running {
			continue
		}
		out.running++
		if out.checked >= limit {
			continue
		}
		info, err := insp.InspectLogRotation(ctx, c.ID)
		if err != nil {
			continue
		}
		out.checked++
		if logUnbounded(info) {
			out.unbounded = append(out.unbounded, c)
		}
	}
	return out, nil
}

// doctorCheckLogRotation names the containers whose json-file log has no size limit.
func (rt *Router) doctorCheckLogRotation(ctx context.Context) doctorCheckResource {
	const code, name = "container_log_rotation", "Container log rotation"
	scan, err := rt.scanLogRotation(ctx)
	if errors.Is(err, errNoLogInspector) {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: errNoLogInspector.Error()}
	}
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "could not list containers"}
	}
	if scan.running == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "no running containers"}
	}
	scope := fmt.Sprintf("%d of %d running containers checked", scan.checked, scan.running)
	if len(scan.unbounded) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: scope + ", none keep an unbounded log"}
	}
	unrotated := make([]string, len(scan.unbounded))
	for i, c := range scan.unbounded {
		unrotated[i] = c.Name
	}
	sort.Strings(unrotated)
	shown := unrotated
	if len(shown) > 5 {
		shown = shown[:5]
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message: fmt.Sprintf("%d containers keep a json-file log with no size limit (%s), %s", len(unrotated), strings.Join(shown, ", "), scope),
		Fix:     "Press Fix, or use fixes apply docker.logs.limit: it sets the limits and restarts the affected apps one at a time.",
	}
}

// logUnbounded is true only for the json-file driver with no max-size; other drivers manage their own retention.
func logUnbounded(i docker.LogRotationInfo) bool {
	return (i.Driver == "json-file" || i.Driver == "") && i.MaxSize == ""
}
