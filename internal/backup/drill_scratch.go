package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
)

// Scratch container hardening for restore drills.
const (
	EnvDrillMemoryMB = "APP_BACKUP_DRILL_MEMORY_MB"
	EnvDrillCPUMilli = "APP_BACKUP_DRILL_CPU_MILLI"

	DefaultDrillMemoryMB = 1024
	DefaultDrillCPUMilli = 1000

	// DefaultDrillConcurrency is how many drills may run at once.
	DefaultDrillConcurrency = 2
	// DefaultDrillTimeout bounds one drill when no setting is wired.
	DefaultDrillTimeout = 30 * time.Minute
	// DefaultDrillPidsLimit caps processes in a drill helper container.
	DefaultDrillPidsLimit = 512
	EnvDrillPidsLimit     = "APP_BACKUP_DRILL_PIDS_LIMIT"

	drillScratchLabel = appspec.ReservedLabelPrefix + "drill-scratch"
	// legacyDrillScratchLabel was settable by app specs, so it only counts on drill shaped names.
	legacyDrillScratchLabel = "drill.scratch"
	drillScratchPrefix      = "drill-"
	drillNetworkNone        = "none"

	// EnvDrillDocumentDBMemoryMB is the memory floor for a DocumentDB scratch container.
	EnvDrillDocumentDBMemoryMB     = "APP_BACKUP_DRILL_DOCUMENTDB_MEMORY_MB"
	defaultDrillDocumentDBMemoryMB = 2048
)

// DrillLimitsFromEnv returns the memory (bytes) and CPU (nano CPUs) caps for
// a scratch container.
func DrillLimitsFromEnv(lookup func(string) (string, bool)) (memoryBytes, nanoCPUs int64) {
	read := func(name string, def int64) int64 {
		if v, ok := lookup(name); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
				return n
			}
		}
		return def
	}
	return read(EnvDrillMemoryMB, DefaultDrillMemoryMB) << 20, read(EnvDrillCPUMilli, DefaultDrillCPUMilli) * 1_000_000
}

// hardenScratch caps resources, removes the network and labels the container
// so an orphan sweep can find it.
func (r *DrillRunner) hardenScratch(spec *docker.ContainerSpec) {
	mem, cpu := r.ScratchMemoryBytes, r.ScratchNanoCPUs
	if mem <= 0 {
		mem = DefaultDrillMemoryMB << 20
	}
	if cpu <= 0 {
		cpu = DefaultDrillCPUMilli * 1_000_000
	}
	spec.Resources = &docker.Resources{MemoryBytes: mem, NanoCPUs: cpu, SwapMemoryBytes: mem}
	spec.NetworkMode = drillNetworkNone
	spec.Network = nil
	if spec.Labels == nil {
		spec.Labels = map[string]string{}
	}
	spec.Labels[drillScratchLabel] = "1"
}

// raiseDocumentDBScratchMemory gives DocumentDB, which runs Postgres under a gateway, enough room to restore.
func raiseDocumentDBScratchMemory(spec *docker.ContainerSpec) {
	mb := int64(defaultDrillDocumentDBMemoryMB)
	if n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(EnvDrillDocumentDBMemoryMB)), 10, 64); err == nil && n > 0 {
		mb = n
	}
	if floor := mb << 20; spec.Resources != nil && spec.Resources.MemoryBytes < floor {
		spec.Resources.MemoryBytes, spec.Resources.SwapMemoryBytes = floor, floor
	}
}

// removeScratch also deletes the anonymous data volume an image declares.
func removeScratch(ctx context.Context, rt docker.Runtime, id string) error {
	if av, ok := rt.(docker.AnonVolumeRemover); ok {
		return av.RemoveWithVolumes(ctx, id, true)
	}
	return rt.Remove(ctx, id, true)
}

var legacyDrillName = regexp.MustCompile(`^/?drill-bkd[A-Za-z0-9]{12}(-.*)?$`)

func isDrillScratch(c docker.ContainerState) bool {
	return c.Labels[drillScratchLabel] == "1" || (c.Labels[legacyDrillScratchLabel] == "1" && legacyDrillName.MatchString(c.Name))
}

var (
	toolMu     sync.Mutex
	activeTool = map[string]bool{}
)

// trackTool keeps a tool container in use by this process out of the sweep.
func trackTool(name string) func() {
	toolMu.Lock()
	defer toolMu.Unlock()
	activeTool[name] = true
	return func() {
		toolMu.Lock()
		defer toolMu.Unlock()
		delete(activeTool, name)
	}
}

func toolInUse(name string) bool {
	toolMu.Lock()
	defer toolMu.Unlock()
	return activeTool[strings.TrimPrefix(name, "/")]
}

// SweepToolContainers removes backup tool containers, which hold a database password, that nothing here is using.
func (r *DrillRunner) SweepToolContainers(ctx context.Context) (int, error) {
	if r.Runtime == nil {
		return 0, nil
	}
	// Drill tool containers carry a drill name in front of the usual prefix.
	var list []docker.ContainerState
	for _, prefix := range []string{documentDBToolPrefix, drillScratchPrefix} {
		found, err := r.Runtime.ListByPrefix(ctx, prefix)
		if err != nil {
			return 0, fmt.Errorf("backup: list backup tool containers: %w", err)
		}
		list = append(list, found...)
	}
	removed := 0
	var errs []error
	for _, c := range list {
		if c.Labels[documentDBToolLabel] == "" || toolInUse(c.Name) {
			continue
		}
		if err := removeScratch(ctx, r.Runtime, c.ID); err != nil {
			errs = append(errs, fmt.Errorf("backup: remove orphan tool container %q: %w", c.Name, err))
			continue
		}
		removed++
		r.log().Info("backup: removed orphan backup tool container", slog.String("container", c.Name))
	}
	return removed, errors.Join(errs...)
}

type drillToolKey struct{}

type drillTool struct{ harden func(*docker.ContainerSpec) }

// withDrillTool names and caps the tool containers of one drill so its sweeps find them.
func (r *DrillRunner) withDrillTool(ctx context.Context, scratch string) context.Context {
	return context.WithValue(ctx, drillToolKey{}, drillTool{harden: func(s *docker.ContainerSpec) {
		// The tool shares the scratch container's network namespace, which hardening must keep.
		network := s.NetworkMode
		s.Name = scratch + "-" + s.Name
		r.hardenHelper(s)
		s.NetworkMode = network
	}})
}

// SweepOrphans removes scratch containers left by a crashed drill and
// returns how many it removed.
func (r *DrillRunner) SweepOrphans(ctx context.Context) (int, error) {
	if r.Runtime == nil {
		return 0, nil
	}
	removed, firstErr := r.SweepToolContainers(ctx)
	list, err := r.Runtime.ListByPrefix(ctx, drillScratchPrefix)
	if err != nil {
		return removed, fmt.Errorf("backup: list drill scratch containers: %w", err)
	}
	for _, c := range list {
		// Tool containers were already handled above.
		if !isDrillScratch(c) || c.Labels[documentDBToolLabel] != "" {
			continue
		}
		if err := removeScratch(ctx, r.Runtime, c.ID); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("backup: remove orphan drill container %q: %w", c.Name, err)
			}
			continue
		}
		removed++
		r.log().Info("backup: removed orphan drill container", slog.String("container", c.Name))
	}
	return removed, firstErr
}

// DrillPidsFromEnv returns the process cap for drill helper containers.
func DrillPidsFromEnv(lookup func(string) (string, bool)) int64 {
	if v, ok := lookup(EnvDrillPidsLimit); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return DefaultDrillPidsLimit
}

// hardenHelper isolates a volume helper container used during a drill.
func (r *DrillRunner) hardenHelper(spec *docker.ContainerSpec) {
	r.hardenScratch(spec)
	spec.SecurityOpt = append(spec.SecurityOpt, "no-new-privileges")
	spec.PidsLimit = r.PidsLimit
	if spec.PidsLimit <= 0 {
		spec.PidsLimit = DefaultDrillPidsLimit
	}
}

// sweepDrill removes any scratch container of one drill, after a stopped run.
func (r *DrillRunner) sweepDrill(ctx context.Context, drillID string) {
	if r.Runtime == nil {
		return
	}
	list, err := r.Runtime.ListByPrefix(ctx, drillScratchPrefix+drillID)
	if err != nil {
		return
	}
	for _, c := range list {
		if isDrillScratch(c) {
			_ = removeScratch(ctx, r.Runtime, c.ID)
		}
	}
}
