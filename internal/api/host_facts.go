package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostdisk"
	"github.com/glincker/levelrail/internal/hostfacts"
	appspec "github.com/glincker/levelrail/internal/spec"
)

type hostFactsResponse struct {
	FailedServices hostfacts.Units     `json:"failed_services"`
	Conntrack      hostfacts.Conntrack `json:"conntrack"`
	Zombies        hostfacts.Zombies   `json:"zombies"`
}

type containerPrefixLister interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
}

// folderScan allows one disk walk at a time.
var folderScan sync.Mutex

// handleGetHostFacts does report failed system services, connection tracking use and zombie processes of the control plane host.
func (rt *Router) handleGetHostFacts(w http.ResponseWriter, r *http.Request) {
	// ref: 6c1c0eb44fc3
	res := hostFactsResponse{
		FailedServices: hostfacts.FailedUnits(r.Context()),
		Conntrack:      hostfacts.Conntrack{},
		Zombies:        hostfacts.Zombies{Parents: []hostfacts.ZombieParent{}},
	}
	if runtime.GOOS == "linux" {
		res.Conntrack = hostfacts.ReadConntrack("/proc")
		res.Zombies = hostfacts.ReadZombies("/proc")
		rt.nameZombieParents(r.Context(), res.Zombies.Parents)
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) nameZombieParents(ctx context.Context, parents []hostfacts.ZombieParent) {
	var containers []docker.ContainerState
	if lister, ok := rt.dockerPinger.(containerPrefixLister); ok && len(parents) > 0 {
		// Without the list the parents still show their process names.
		containers, _ = lister.ListByPrefix(ctx, "")
	}
	for i := range parents {
		p := &parents[i]
		for _, c := range containers {
			if p.ContainerID != "" && strings.HasPrefix(p.ContainerID, c.ID) && c.ID != "" {
				p.Container = c.Name
				// Any image can bake in this label and the advice puts it in a shell command.
				if app := c.Labels[appspec.AppLabelKey]; appspec.ValidateServiceName(app) == nil {
					p.App = app
				}
				break
			}
		}
		p.Advice = zombieAdvice(*p)
	}
}

func zombieAdvice(p hostfacts.ZombieParent) string {
	switch {
	case p.App != "":
		return fmt.Sprintf("Turn on the init option: %s apps runtime set %s --init (add --service NAME for a stack service), then redeploy.", brand.DefaultClientCommand(), p.App)
	case p.ContainerID != "":
		return "This container is not an app managed here. Recreate it with docker run --init."
	default:
		return fmt.Sprintf("Restart the parent process (pid %d); it is not collecting its finished children.", p.PID)
	}
}

// handleGetDiskFolders does list the biggest folders on the control plane disk, from names and sizes only.
func (rt *Router) handleGetDiskFolders(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		path = "/"
	}
	if !filepath.IsAbs(path) {
		writeError(w, http.StatusBadRequest, "path must be absolute")
		return
	}
	if !folderScan.TryLock() {
		writeError(w, http.StatusConflict, "a folder scan is already running")
		return
	}
	defer folderScan.Unlock()
	lim := hostdisk.FolderLimitsFromEnv()
	ctx, cancel := context.WithTimeout(r.Context(), lim.Timeout)
	defer cancel()
	res, err := hostdisk.Folders(ctx, path, lim)
	switch {
	case errors.Is(err, hostdisk.ErrNotFolder), errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusBadRequest, "path is not a folder on this server")
	case errors.Is(err, hostdisk.ErrNetworkFS):
		writeError(w, http.StatusBadRequest, "path is on a network filesystem, which is not scanned")
	case errors.Is(err, errors.ErrUnsupported):
		writeError(w, http.StatusNotImplemented, "folder sizes are not available on this platform")
	case err != nil:
		rt.internalError(w, "api: read folder sizes failed", err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}
