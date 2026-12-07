package provision

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"
)

var (
	_ InstanceManager = (*Hostinger)(nil)
	_ KeyInstaller    = (*Hostinger)(nil)
	_ FirewallSyncer  = (*Hostinger)(nil)
)

const hostingerVMs = "/api/vps/v1/virtual-machines"

// hostingerStates folds the provider state; anything missing is unknown.
var hostingerStates = map[string]InstanceState{
	"running":           InstanceStateRunning,
	"recovery":          InstanceStateRunning,
	"creating":          InstanceStatePending,
	"initial":           InstanceStatePending,
	"starting":          InstanceStatePending,
	"recreating":        InstanceStatePending,
	"restoring":         InstanceStatePending,
	"unsuspending":      InstanceStatePending,
	"stopping":          InstanceStateStopping,
	"suspending":        InstanceStateStopping,
	"stopping_recovery": InstanceStateStopping,
	"stopped":           InstanceStateStopped,
	"suspended":         InstanceStateStopped,
	"destroying":        InstanceStateTerminating,
	"destroyed":         InstanceStateTerminated,
}

var hostingerActionPaths = map[InstanceActionKind]string{
	InstanceActionStart:  "start",
	InstanceActionStop:   "stop",
	InstanceActionReboot: "restart",
}

// InstanceCapabilities lists what a Hostinger VPS supports here. Resize, tags
// and terminate are not offered.
func (h *Hostinger) InstanceCapabilities() CapabilityMatrix {
	// ref: 34ab815e26bf
	return NewCapabilityMatrix(VerbList, VerbDescribe, VerbStart, VerbStop, VerbReboot, VerbEvents, VerbSSHKeys, VerbFirewallSync)
}

type hostingerIP struct {
	Address string `json:"address"`
}

type hostingerVMDoc struct {
	ID           int64         `json:"id"`
	FirewallID   *int64        `json:"firewall_group_id"`
	DataCenterID int64         `json:"data_center_id"`
	Plan         string        `json:"plan"`
	Hostname     string        `json:"hostname"`
	State        string        `json:"state"`
	ActionsLock  string        `json:"actions_lock"`
	CPUs         float64       `json:"cpus"`
	Memory       float64       `json:"memory"`
	Disk         float64       `json:"disk"`
	IPv4         []hostingerIP `json:"ipv4"`
	IPv6         []hostingerIP `json:"ipv6"`
	Template     *struct {
		Name string `json:"name"`
	} `json:"template"`
	CreatedAt time.Time `json:"created_at"`
}

func (v hostingerVMDoc) instance() Instance {
	st, ok := hostingerStates[v.State]
	if !ok {
		st = InstanceStateUnknown
	}
	in := Instance{
		ID: strconv.FormatInt(v.ID, 10), Name: v.Hostname, Region: strconv.FormatInt(v.DataCenterID, 10),
		State: st, RawState: v.State, Shape: v.Plan, OCPUs: v.CPUs, MemoryGB: v.Memory / 1024, CreatedAt: v.CreatedAt,
	}
	if len(v.IPv4) > 0 {
		in.PublicIPv4 = v.IPv4[0].Address
	}
	if len(v.IPv6) > 0 {
		in.PublicIPv6 = v.IPv6[0].Address
	}
	if v.Template != nil {
		in.OS = v.Template.Name
	}
	return in
}

// ListInstances lists every VPS on the account; the API has no paging.
func (h *Hostinger) ListInstances(ctx context.Context, scope InstanceScope) ([]Instance, error) {
	var docs []hostingerVMDoc
	if err := h.do(ctx, http.MethodGet, hostingerVMs, nil, &docs); err != nil {
		return nil, err
	}
	out := make([]Instance, 0, len(docs))
	for _, d := range docs {
		in := d.instance()
		if scope.Region == "" || in.Region == scope.Region {
			out = append(out, in)
		}
	}
	return out, nil
}

// DescribeInstance reads one VPS.
func (h *Hostinger) DescribeInstance(ctx context.Context, id string) (InstanceDetail, error) {
	if err := validNumericInstanceID(id); err != nil {
		return InstanceDetail{}, err
	}
	var d hostingerVMDoc
	if err := h.do(ctx, http.MethodGet, hostingerVMs+"/"+id, nil, &d); err != nil {
		return InstanceDetail{}, err
	}
	det := InstanceDetail{Instance: d.instance(), BootVolumeGB: d.Disk / 1024}
	if d.FirewallID != nil && *d.FirewallID > 0 {
		det.FirewallID = strconv.FormatInt(*d.FirewallID, 10)
	}
	return det, nil
}

type hostingerActionDoc struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// InstanceAction runs a power action and waits, bounded, for it to finish.
func (h *Hostinger) InstanceAction(ctx context.Context, id string, kind InstanceActionKind) error {
	verb, ok := hostingerActionPaths[kind]
	if !ok {
		return classify(ErrInstanceUnsupported, string(kind), errors.New("provision: hostinger has no such action"))
	}
	if err := validNumericInstanceID(id); err != nil {
		return err
	}
	var act hostingerActionDoc
	if err := h.do(ctx, http.MethodPost, hostingerVMs+"/"+id+"/"+verb, nil, &act); err != nil {
		return err
	}
	return h.waitAction(ctx, id, act)
}

func (h *Hostinger) waitAction(ctx context.Context, id string, act hostingerActionDoc) error {
	deadline := time.Now().Add(h.pollMax)
	for {
		switch act.State {
		case "success":
			return nil
		case "error", "cancelled":
			return classify(ErrInstanceConflict, act.State, errors.New("provision: hostinger action did not complete"))
		}
		if !time.Now().Before(deadline) {
			return classify(ErrInstanceConflict, "timeout", errors.New("provision: hostinger action still running"))
		}
		if err := h.sleep(ctx, h.pollEvery); err != nil {
			return err
		}
		path := hostingerVMs + "/" + id + "/actions/" + strconv.FormatInt(act.ID, 10)
		if err := h.do(ctx, http.MethodGet, path, nil, &act); err != nil {
			return err
		}
	}
}

// ResizeInstance is not offered for Hostinger.
func (h *Hostinger) ResizeInstance(context.Context, string, ResizeSpec) error {
	return classify(ErrInstanceUnsupported, string(VerbResize), errors.New("provision: hostinger cannot resize here"))
}

// SetInstanceTags is not offered for Hostinger.
func (h *Hostinger) SetInstanceTags(context.Context, string, map[string]string) error {
	return classify(ErrInstanceUnsupported, string(VerbTags), errors.New("provision: hostinger has no tags"))
}

// TerminateInstance is not offered for Hostinger.
func (h *Hostinger) TerminateInstance(context.Context, string, bool) error {
	return classify(ErrInstanceUnsupported, string(VerbTerminate), errors.New("provision: hostinger cannot terminate here"))
}

// InstanceEvents maps the VPS action history to events newer than since.
func (h *Hostinger) InstanceEvents(ctx context.Context, id string, since time.Time) ([]InstanceEvent, error) {
	if err := validNumericInstanceID(id); err != nil {
		return nil, err
	}
	var res struct {
		Data []hostingerActionDoc `json:"data"`
	}
	if err := h.do(ctx, http.MethodGet, hostingerVMs+"/"+id+"/actions", nil, &res); err != nil {
		return nil, err
	}
	out := []InstanceEvent{}
	for _, a := range res.Data {
		if a.CreatedAt.Before(since) {
			continue
		}
		out = append(out, InstanceEvent{Time: a.CreatedAt, Kind: a.Name, Status: a.State})
	}
	return out, nil
}
