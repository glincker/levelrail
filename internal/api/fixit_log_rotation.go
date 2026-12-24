package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func (rt *Router) logRotationFix() fixit.Fix {
	// ref: 2955cfd19311
	return fixit.LogRotationFix(fixit.LogLimitDeps{
		Plan:      rt.logLimitPlan,
		SetLimits: rt.saveLogLimits,
		Restart:   rt.restartForLogLimit,
		Deadline:  rt.logLimitDeadline,
	})
}

// logLimitPlan sorts unbounded containers into app containers the fix may recreate and the rest.
// Only an exact current container name of an app in this instance's store counts as ours.
func (rt *Router) logLimitPlan(ctx context.Context) (fixit.LogLimitPlan, error) {
	var p fixit.LogLimitPlan
	if rt.runtimeSettings == nil || rt.apps == nil || rt.appEvents() == nil {
		return p, fixit.ErrCannotFixHere
	}
	scan, err := rt.scanLogRotation(ctx)
	if errors.Is(err, errNoLogInspector) {
		return p, fixit.ErrCannotFixHere
	}
	if err != nil {
		return p, err
	}
	p.SizeMB, p.Files = rt.runtimeSettings.ContainerLogRotation(ctx)
	p.NotChecked = "other servers are not checked"
	if skipped := scan.running - scan.checked; skipped > 0 {
		p.NotChecked += fmt.Sprintf(", and %d running containers here were not checked", skipped)
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return p, fmt.Errorf("list apps: %w", err)
	}
	owner := map[string]store.DesiredService{}
	for _, s := range services {
		for i := range max(s.Replicas, 1) {
			owner[application.ReplicaContainerName(s.Name, application.NameImage(s), s.RestartNonce, i)] = s
		}
	}
	databases := map[string]string{}
	if rt.databases != nil {
		dbs, err := rt.databases.ListDesiredDatabases(ctx)
		if err != nil {
			return p, fmt.Errorf("list databases: %w", err)
		}
		for _, d := range dbs {
			databases[database.ContainerName(d.Name)] = d.Name
		}
	}
	instance := rt.instanceLabel(ctx)
	apps := map[string]*fixit.LogLimitApp{}
	leave := func(name, reason string, managed bool) {
		p.Left = append(p.Left, fixit.LogLimitContainer{Name: name, Reason: reason})
		p.PendingDefaults = p.PendingDefaults || managed
	}
	for _, c := range scan.unbounded {
		label := c.Labels[spec.InstanceLabelKey]
		svc, isApp := owner[c.Name]
		switch {
		case label != "" && instance != "" && label != instance:
			leave(c.Name, "belongs to another Levelrail instance", false)
		case isApp:
			a := apps[svc.Name]
			if a == nil {
				reason, err := rt.logLimitBlocked(ctx, svc)
				if err != nil {
					return p, err
				}
				a = &fixit.LogLimitApp{Name: svc.Name, Blocked: reason}
				apps[svc.Name] = a
				p.PendingDefaults = true
			}
			a.Containers = append(a.Containers, c.Name)
		case databases[c.Name] != "":
			leave(c.Name, "database "+databases[c.Name]+": restart it at your next maintenance", true)
		case hasPlatformLabel(c.Labels):
			leave(c.Name, "a Levelrail helper or earlier release: it gets the limit when it is next recreated", true)
		default:
			leave(c.Name, "not managed by Levelrail", false)
		}
	}
	for _, a := range apps {
		sort.Strings(a.Containers)
		p.Apps = append(p.Apps, *a)
	}
	sort.Slice(p.Apps, func(i, j int) bool { return p.Apps[i].Name < p.Apps[j].Name })
	sort.Slice(p.Left, func(i, j int) bool { return p.Left[i].Name < p.Left[j].Name })
	return p, nil
}

func hasPlatformLabel(labels map[string]string) bool {
	for k := range labels {
		if k != docker.ImageBuiltLabel && strings.HasPrefix(k, spec.ReservedLabelPrefix) {
			return true
		}
	}
	return false
}

func (rt *Router) instanceLabel(ctx context.Context) string {
	src, ok := rt.appGroups.(interface {
		GetOrCreateInstanceID(ctx context.Context) (string, error)
	})
	if !ok {
		return ""
	}
	id, err := src.GetOrCreateInstanceID(ctx)
	if err != nil {
		return ""
	}
	return id
}

// logLimitBlocked applies the same guards as a restart by hand, without the force override.
func (rt *Router) logLimitBlocked(ctx context.Context, svc store.DesiredService) (string, error) {
	for i := range max(svc.Replicas, 1) {
		if helperNodeID(&svc, i) != helperNodeID(&svc, 0) {
			return "its replicas are spread over several servers", nil
		}
	}
	if svc.EnvDirty {
		return "it has saved env changes that a restart would apply: restart or deploy it yourself first", nil
	}
	pending, err := rt.computePendingChanges(ctx, svc)
	if err != nil {
		return "", err
	}
	if pending.Pending {
		return "it has pending changes that a restart would apply: restart or deploy it yourself first", nil
	}
	if reason, err := rt.anonymousVolumeHold(ctx, svc.Name); err != nil || reason != "" {
		return reason, err
	}
	code, detail, err := rt.wakeHold(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	if code != "" {
		return detail, nil
	}
	return rt.restartGuard((&http.Request{URL: &url.URL{}}).WithContext(ctx), svc, disruptionRestart)
}

// anonymousVolumeHold blocks an app whose data would be left behind by a new container.
// A container that cannot be inspected blocks too.
func (rt *Router) anonymousVolumeHold(ctx context.Context, name string) (string, error) {
	running, insp, err := rt.runningAppContainers(ctx, name)
	if err != nil {
		return "", err
	}
	if len(running) == 0 {
		return "no running container was found to check", nil
	}
	for _, c := range running {
		info, err := insp.InspectLogRotation(ctx, c.ID)
		if err != nil {
			return "its container " + c.Name + " could not be inspected", nil //nolint:nilerr // unknown means blocked
		}
		if info.AnonymousVolume {
			return "copy the data out, then attach a volume", nil
		}
	}
	return "", nil
}

func (rt *Router) runningAppContainers(ctx context.Context, name string) ([]docker.ContainerState, docker.LogRotationInspector, error) {
	lister, okL := rt.dockerPinger.(containerLister)
	insp, okI := rt.dockerPinger.(docker.LogRotationInspector)
	if !okL || !okI {
		return nil, nil, errNoLogInspector
	}
	list, err := lister.ListByPrefix(ctx, name+"-")
	if err != nil {
		return nil, nil, fmt.Errorf("list containers of %s: %w", name, err)
	}
	var out []docker.ContainerState
	for _, c := range list {
		if owner, ok := application.ParseContainerName(c.Name); ok && owner == name && c.Running {
			out = append(out, c)
		}
	}
	return out, insp, nil
}

// logAlreadyCapped is true only when every current container is running with a limit.
func (rt *Router) logAlreadyCapped(ctx context.Context, svc store.DesiredService) (bool, error) {
	running, insp, err := rt.runningAppContainers(ctx, svc.Name)
	if err != nil {
		return false, err
	}
	found := map[string]string{}
	for _, c := range running {
		found[c.Name] = c.ID
	}
	for i := range max(svc.Replicas, 1) {
		id, ok := found[application.ReplicaContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce, i)]
		if !ok {
			return false, nil
		}
		info, err := insp.InspectLogRotation(ctx, id)
		if err != nil {
			return false, err
		}
		if logUnbounded(info) {
			return false, nil
		}
	}
	return true, nil
}

// logLimitDeadline bounds a whole run: one health wait per app, plus one spare.
func (rt *Router) logLimitDeadline(ctx context.Context, apps int) time.Duration {
	return time.Duration(apps+1) * time.Duration(rt.projectDeploySetting(ctx, runtimesettings.KeyProjectDeployHealthTimeout, 120)) * time.Second
}

func (rt *Router) saveLogLimits(ctx context.Context, sizeMB, files int, actor string) error {
	for key, v := range map[string]int{runtimesettings.KeyContainersLogMaxSizeMB: sizeMB, runtimesettings.KeyContainersLogMaxFiles: files} {
		if _, err := rt.runtimeSettings.Set(ctx, key, json.RawMessage(strconv.Itoa(v)), actor); err != nil {
			return err
		}
	}
	return nil
}

// checkLogLimitValues rejects values the settings would refuse, before anything is saved.
func checkLogLimitValues(sizeMB, files int) error {
	values := map[string]int{runtimesettings.KeyContainersLogMaxSizeMB: sizeMB, runtimesettings.KeyContainersLogMaxFiles: files}
	for _, d := range runtimesettings.Definitions() {
		if v, ok := values[d.Key]; ok {
			if _, err := runtimesettings.ParseJSON(d, json.RawMessage(strconv.Itoa(v))); err != nil {
				return err
			}
		}
	}
	return nil
}

// refuseLogLimitRequest answers a stale or malformed apply before the engine, so it is
// not recorded as a failed attempt. true means a response was written.
func (rt *Router) refuseLogLimitRequest(ctx context.Context, w http.ResponseWriter, params map[string]string) bool {
	p, err := rt.logLimitPlan(ctx)
	if errors.Is(err, fixit.ErrCannotFixHere) || (err == nil && !p.Failing()) {
		return false
	}
	if err != nil {
		rt.internalError(w, "api: plan log limits failed", err)
		return true
	}
	size, files, err := p.Limits(params)
	if err == nil {
		err = checkLogLimitValues(size, files)
	}
	switch {
	case errors.Is(err, fixit.ErrLogLimitPlan):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	}
	return err != nil
}

// restartForLogLimit restarts one app and waits for this restart's own containers.
func (rt *Router) restartForLogLimit(ctx context.Context, name, actor string) error {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	if svc.Suspended {
		return errors.New("the app was stopped after the preview")
	}
	// A deploy since the preview may have capped it already.
	if capped, err := rt.logAlreadyCapped(ctx, *svc); err != nil || capped {
		return err
	}
	reason, err := rt.logLimitBlocked(ctx, *svc)
	if err != nil {
		return err
	}
	if reason != "" {
		return errors.New(reason)
	}
	rt.resumeCrashBreaker(name)
	if err := rt.restartService(ctx, name); err != nil {
		return err
	}
	if err := rt.appEvents().AddAppEvent(ctx, store.AppEvent{AppName: name, Kind: store.AppEventRestart, Actor: actor, Title: "Restarted to limit its log size"}); err != nil {
		rt.logger.Warn("api: record app event failed", "error", err.Error(), "name", name)
	}
	rt.nudgeReconciler()
	return rt.waitLogLimitRestart(ctx, name)
}

// waitLogLimitRestart reads only records keyed by the new container names, so an
// earlier release can never count as success.
func (rt *Router) waitLogLimitRestart(ctx context.Context, name string) error {
	lister, okL := rt.dockerPinger.(containerLister)
	insp, okI := rt.dockerPinger.(docker.LogRotationInspector)
	if !okL || !okI {
		return errNoLogInspector
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	var want []string
	for i := range max(svc.Replicas, 1) {
		want = append(want, application.ReplicaContainerName(name, application.NameImage(*svc), svc.RestartNonce, i))
	}
	timeout := time.Duration(rt.projectDeploySetting(ctx, runtimesettings.KeyProjectDeployHealthTimeout, 120)) * time.Second
	poll := time.Duration(rt.projectDeploySetting(ctx, runtimesettings.KeyProjectDeployHealthPoll, 2)) * time.Second
	deadline := time.Now().Add(timeout)
	for {
		list, err := lister.ListByPrefix(ctx, name+"-")
		if err != nil {
			return err
		}
		found := map[string]docker.ContainerState{}
		for _, c := range list {
			found[c.Name] = c
		}
		ready := 0
		for _, n := range want {
			c, ok := found[n]
			if ok && c.Health == "unhealthy" {
				return fmt.Errorf("%s is unhealthy", n)
			}
			if ok && c.Running && (c.Health == "" || c.Health == "healthy") {
				ready++
			}
		}
		applied, err := rt.appEvents().GetAppliedConfig(ctx, name)
		if err != nil {
			return err
		}
		if ready == len(want) && applied != nil && applied.Release == want[0] {
			info, err := insp.InspectLogRotation(ctx, found[want[0]].ID)
			if err != nil {
				return err
			}
			if logUnbounded(info) {
				return fmt.Errorf("the new container %s still has no log limit", want[0])
			}
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%s was not healthy after %s", name, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}
