package api

import (
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const maxInventoryDisks = 32

// Support states of a server's operating system release.
const (
	osSupportOK      = "supported"
	osSupportEnding  = "ending"
	osSupportEnded   = "ended"
	osSupportUnknown = "unknown"
)

// nodeFactsStore is the part of the node store that keeps reported facts.
type nodeFactsStore interface {
	SaveNodeFacts(ctx context.Context, nodeID string, f store.NodeFacts, at time.Time) error
	ListNodeFacts(ctx context.Context) ([]store.NodeFactsRow, error)
}

type nodeInventoryItem struct {
	NodeID      string `json:"node_id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Address     string `json:"address,omitempty"`
	MeshAddress string `json:"mesh_address,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Region      string `json:"region,omitempty"`
	store.NodeFacts
	Reported  bool       `json:"reported"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	Support   string     `json:"os_support"`
	SupportTo string     `json:"os_support_until,omitempty"`
}

type nodeInventoryResponse struct {
	Items []nodeInventoryItem `json:"items"`
}

// syncNodeFacts stores what each node last reported, writing only on change.
func (rt *Router) syncNodeFacts(ctx context.Context) {
	// ref: 722137f40339
	fs, ok := rt.nodes.(nodeFactsStore)
	if !ok || rt.nodeOnb == nil {
		return
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.logger.Warn("api: node facts: list nodes failed", slog.String("error", err.Error()))
		return
	}
	rows, err := fs.ListNodeFacts(ctx)
	if err != nil {
		rt.logger.Warn("api: node facts: list failed", slog.String("error", err.Error()))
		return
	}
	stored := make(map[string]store.NodeFacts, len(rows))
	for _, r := range rows {
		stored[r.NodeID] = r.Facts
	}
	for i := range nodes {
		n := &nodes[i]
		st, ok := rt.nodeOnb.src.Get(n.ID)
		if !ok || st.Stale(rt.nodeOnb.now()) {
			continue
		}
		prev, had := stored[n.ID]
		next := prev
		f := st.Report.Facts
		keepText(&next.OS, f.OS)
		keepText(&next.Arch, f.Arch)
		keepText(&next.Kernel, f.Kernel)
		keepText(&next.DockerVersion, f.DockerVersion)
		// The release fields move together, so an upgrade never mixes old and new.
		if f.OSID != "" {
			next.OSID, next.OSVersion = nodepreflight.CleanOSText(f.OSID), nodepreflight.CleanOSText(f.OSVersion)
			next.OSName = nodepreflight.CleanOSText(f.OSName)
		}
		keepNumber(&next.DiskTotalBytes, f.DiskTotalBytes)
		if hw := st.Report.Hardware; hw != nil && len(hw.SMART.Disks) > 0 {
			next.Disks = nil
			for _, d := range hw.SMART.Disks[:min(len(hw.SMART.Disks), maxInventoryDisks)] {
				next.Disks = append(next.Disks, nodepreflight.CleanOSText(d.Name))
			}
		}
		keepNetBoot(&next, st.Report.NetBoot)
		rt.fillNodeCapacity(n, &next)
		if had && reflect.DeepEqual(prev, next) {
			continue
		}
		if err := fs.SaveNodeFacts(ctx, n.ID, next, rt.nodeOnb.now()); err != nil {
			rt.logger.Warn("api: node facts: save failed", slog.String("node_id", n.ID), slog.String("error", err.Error()))
		}
	}
}

func keepNetBoot(dst *store.NodeFacts, nb *nodepreflight.NetBoot) {
	if nb == nil {
		return
	}
	if nb.BootUnixSeconds > 0 {
		dst.BootUnixSeconds = nb.BootUnixSeconds
	}
	if len(nb.Interfaces) > 0 {
		dst.Interfaces = make([]store.NodeInterface, 0, len(nb.Interfaces))
		for _, i := range nb.Interfaces {
			dst.Interfaces = append(dst.Interfaces, store.NodeInterface{Name: i.Name, Addresses: i.Addresses})
		}
	}
}

// fillNodeCapacity adds cores and memory: this server has no agent session to report them.
func (rt *Router) fillNodeCapacity(n *store.Node, f *store.NodeFacts) {
	if rt.isLocalNodeRecord(n) {
		f.CPUCores = count32Clamp(runtime.NumCPU())
		if total, _, err := telemetry.HostMemoryBytes(); err == nil && total > 0 {
			f.MemoryTotalBytes = uint64(total)
		}
		return
	}
	if rt.nodeHostReports == nil {
		return
	}
	rep, ok := rt.nodeHostReports.Get(n.ID)
	if !ok {
		return
	}
	if rep.CPUCores > 0 {
		f.CPUCores = rep.CPUCores
	}
	keepNumber(&f.MemoryTotalBytes, rep.MemoryTotalBytes)
	keepNumber(&f.DiskTotalBytes, rep.DiskTotalBytes)
}

func count32Clamp(n int) uint32 {
	return uint32(min(max(n, 0), 1<<20)) //nolint:gosec // clamped
}

func keepText(dst *string, v string) {
	if v = nodepreflight.CleanOSText(v); v != "" {
		*dst = v
	}
}

func keepNumber(dst *uint64, v uint64) {
	if v > 0 {
		*dst = v
	}
}

func interfacesText(ifs []store.NodeInterface) string {
	parts := make([]string, 0, len(ifs))
	for _, i := range ifs {
		parts = append(parts, i.Name+"="+strings.Join(i.Addresses, " "))
	}
	return strings.Join(parts, "; ")
}

func bootTimeText(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

// osSupport judges a release against the embedded end of life table.
func osSupport(f store.NodeFacts, now time.Time, warnDays int) (state, until string) {
	if f.OSID == "" {
		return osSupportUnknown, ""
	}
	res := hostdiag.JudgeOSEOL(f.OSID, f.OSVersion, now, warnDays)
	switch res.Status {
	case hostdiag.StatusOK:
		return osSupportOK, res.Want
	case hostdiag.StatusWarn:
		if eol, err := time.Parse("2006-01-02", res.Want); err == nil && now.After(eol.AddDate(0, 0, 1)) {
			return osSupportEnded, res.Want
		}
		return osSupportEnding, res.Want
	default:
		return osSupportUnknown, ""
	}
}

func (rt *Router) nodeInventory(ctx context.Context) (nodeInventoryResponse, error) {
	out := nodeInventoryResponse{Items: []nodeInventoryItem{}}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return out, err
	}
	byID := map[string]store.NodeFactsRow{}
	if fs, ok := rt.nodes.(nodeFactsStore); ok {
		rows, err := fs.ListNodeFacts(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			byID[r.NodeID] = r
		}
	}
	warnDays := rt.hostReadinessThresholds(ctx).EOLWarnDays
	now := time.Now()
	for i := range nodes {
		n := &nodes[i]
		item := nodeInventoryItem{
			NodeID: n.ID, Name: n.Name, Status: string(n.Status), Address: n.Address,
			MeshAddress: n.MeshAddress, Provider: n.Provider, Region: n.Region,
		}
		if r, ok := byID[n.ID]; ok {
			at := r.UpdatedAt
			item.NodeFacts, item.Reported, item.UpdatedAt = r.Facts, true, &at
		}
		item.Support, item.SupportTo = osSupport(item.NodeFacts, now, warnDays)
		out.Items = append(out.Items, item)
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].Name < out.Items[j].Name })
	return out, nil
}

// handleNodeInventory handles GET /api/v1/nodes/inventory, ?format=csv for a file.
func (rt *Router) handleNodeInventory(w http.ResponseWriter, r *http.Request) {
	out, err := rt.nodeInventory(r.Context())
	if err != nil {
		rt.internalError(w, "api: node inventory", err)
		return
	}
	if r.URL.Query().Get("format") != "csv" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="server-inventory.csv"`)
	if err := writeInventoryCSV(w, out.Items); err != nil {
		rt.logger.Warn("api: node inventory: write csv failed", slog.String("error", err.Error()))
	}
}

func writeInventoryCSV(w io.Writer, items []nodeInventoryItem) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"name", "status", "address", "mesh_address", "provider", "region", "os", "kernel", "arch",
		"cpu_cores", "memory_bytes", "disk_bytes", "disks", "docker_version", "os_support", "os_support_until",
		"interfaces", "boot_time",
	})
	for _, it := range items {
		osName := it.OSName
		if osName == "" {
			osName = strings.TrimSpace(it.OSID + " " + it.OSVersion)
		}
		row := []string{
			it.Name, it.Status, it.Address, it.MeshAddress, it.Provider, it.Region, osName, it.Kernel, it.Arch,
			strconv.FormatUint(uint64(it.CPUCores), 10), strconv.FormatUint(it.MemoryTotalBytes, 10),
			strconv.FormatUint(it.DiskTotalBytes, 10), strings.Join(it.Disks, " "), it.DockerVersion,
			it.Support, it.SupportTo, interfacesText(it.Interfaces), bootTimeText(it.BootUnixSeconds),
		}
		for i := range row {
			row[i] = csvSafeField(row[i])
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	return cw.Error()
}
