package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/providerpool"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// providerPoolStore is the link surface of the store; a store without it gets no pool.
type providerPoolStore interface {
	ListNodeProviderLinks(ctx context.Context, accountID string) ([]store.NodeProviderLink, error)
	TouchNodeProviderLink(ctx context.Context, accountID, machineID, state string, at time.Time) error
}

var providerPools sync.Map

// providerPool returns the per-router inventory, or nil when the store has no link table.
func (rt *Router) providerPool() *providerpool.Inventory {
	// ref: 206466175fa0
	if v, ok := providerPools.Load(rt); ok {
		return v.(*providerpool.Inventory)
	}
	ls, ok := rt.apps.(providerPoolStore)
	if !ok || rt.nodes == nil {
		return nil
	}
	inv := providerpool.NewInventory(providerpool.Sources{
		Resolve: rt.poolResolve,
		Links: func(ctx context.Context, _ string) ([]providerpool.Link, error) {
			rows, err := ls.ListNodeProviderLinks(ctx, "")
			out := make([]providerpool.Link, 0, len(rows))
			for _, l := range rows {
				out = append(out, providerpool.Link{NodeID: l.NodeID, AccountID: l.AccountID, MachineID: l.MachineID, MissingSince: l.MissingSince})
			}
			return out, err
		},
		Nodes: func(ctx context.Context) ([]providerpool.NodeAddr, error) {
			ns, err := rt.nodes.ListNodes(ctx)
			out := make([]providerpool.NodeAddr, 0, len(ns))
			for _, n := range ns {
				out = append(out, providerpool.NodeAddr{ID: n.ID, Name: n.Name, Address: n.Address})
			}
			return out, err
		},
		Touch:   ls.TouchNodeProviderLink,
		Missing: rt.providerMissingTracker(),
	}, providerpool.Settings{
		Interval: func(ctx context.Context) time.Duration {
			return rt.poolDuration(ctx, runtimesettings.KeyProviderPoolRefreshInterval)
		},
		MinGap: func(ctx context.Context) time.Duration {
			return rt.poolDuration(ctx, runtimesettings.KeyProviderPoolMinRefreshGap)
		},
		CallTimeout: func(ctx context.Context) time.Duration {
			return rt.poolDuration(ctx, runtimesettings.KeyProviderPoolCallTimeout)
		},
	})
	v, _ := providerPools.LoadOrStore(rt, inv)
	return v.(*providerpool.Inventory)
}

// providerMissingTracker is nil when the store cannot keep the mark. Only Hostinger
// lists every machine of an account in one call, so only its links can go missing.
func (rt *Router) providerMissingTracker() *providerpool.Tracker {
	ms, ok := rt.apps.(interface {
		SetNodeProviderMissing(ctx context.Context, nodeID string, since *time.Time, state string) error
	})
	if !ok {
		return nil
	}
	return &providerpool.Tracker{
		After: func(ctx context.Context) int {
			if rt.runtimeSettings == nil {
				return 0
			}
			return rt.runtimeSettings.Int(ctx, runtimesettings.KeyProviderPoolMissingAfter)
		},
		Mark: ms.SetNodeProviderMissing,
		Eligible: func(ctx context.Context, accountID string) bool {
			st, ok := rt.cloudAcctStore()
			if !ok {
				return false
			}
			a, err := st.GetCloudAccount(ctx, accountID)
			return err == nil && a.Provider == providerHostinger
		},
		Logger: rt.logger,
	}
}

func (rt *Router) poolDuration(ctx context.Context, key string) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Duration(ctx, key)
}

// poolManager builds the driver for an account without writing to a response.
func (rt *Router) poolManager(ctx context.Context, a store.CloudAccount) (provision.InstanceManager, error) {
	if a.Status == store.CloudAccountStatusDisabled {
		return nil, provision.ErrInstanceForbidden
	}
	if a.Provider == "aws" {
		creds, err := rt.accountAWSCredentials(ctx, a)
		if err != nil {
			return nil, provision.ErrInstanceForbidden
		}
		return provision.NewAWSInstances(creds, rt.brand.ShortName, provision.AWSInstanceSettings{AllowedRegions: allowedRegions(a)}), nil
	}
	p, ok, _, _ := rt.resolveNodeProvisionerForAccount(ctx, a.Provider, a.ID)
	if !ok {
		return nil, provision.ErrInstanceForbidden
	}
	// The Hostinger adapter only carries the client; the driver itself lists machines.
	if h, isH := p.(hostingerNodeProvisioner); isH {
		return h.h, nil
	}
	im, ok := p.(provision.InstanceManager)
	if !ok {
		return nil, provision.ErrInstanceUnsupported
	}
	return im, nil
}

func (rt *Router) poolResolve(ctx context.Context, accountID string) (provision.InstanceManager, error) {
	st, ok := rt.cloudAcctStore()
	if !ok {
		return nil, errCloudStoreMissing
	}
	a, err := st.GetCloudAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return rt.poolManager(ctx, a)
}

// poolAccountIDs are the accounts the background refresh covers: pool providers and any account with a link.
func (rt *Router) poolAccountIDs(ctx context.Context) ([]string, error) {
	st, ok := rt.cloudAcctStore()
	ls, lok := rt.apps.(providerPoolStore)
	if !ok || !lok {
		return nil, nil
	}
	accts, err := st.ListCloudAccounts(ctx, "")
	if err != nil {
		return nil, err
	}
	links, err := ls.ListNodeProviderLinks(ctx, "")
	if err != nil {
		return nil, err
	}
	linked := map[string]bool{}
	for _, l := range links {
		linked[l.AccountID] = true
	}
	var ids []string
	for _, a := range accts {
		if a.Status != store.CloudAccountStatusDisabled && (a.Provider == providerHostinger || linked[a.ID]) {
			ids = append(ids, a.ID)
		}
	}
	return ids, nil
}

// StartProviderPoolRefresh runs the background listing loop until ctx ends.
func (rt *Router) StartProviderPoolRefresh(ctx context.Context) {
	inv := rt.providerPool()
	if inv == nil {
		return
	}
	r := &providerpool.Refresher{Inv: inv, Accounts: rt.poolAccountIDs, Logger: rt.logger}
	go r.Run(ctx)
}

type providerMachinesWire struct {
	Machines  []providerpool.Machine `json:"machines"`
	FetchedAt time.Time              `json:"fetched_at"`
	Cached    bool                   `json:"cached"`
}

func (rt *Router) poolSnapshot(w http.ResponseWriter, r *http.Request, refresh bool) (providerMachinesWire, bool) {
	a, ok := rt.loadCloudAccount(w, r)
	if !ok {
		return providerMachinesWire{}, false
	}
	inv := rt.providerPool()
	if inv == nil {
		writeError(w, http.StatusNotImplemented, "the provider pool is not available on this store")
		return providerMachinesWire{}, false
	}
	snap, err := inv.List(r.Context(), a.ID, refresh)
	if err != nil {
		if errors.Is(err, store.ErrCloudAccountNotFound) {
			writeError(w, http.StatusNotFound, "cloud account not found")
			return providerMachinesWire{}, false
		}
		rt.writeInstanceError(w, err, a.ID)
		return providerMachinesWire{}, false
	}
	rows := make([]providerpool.Machine, 0, len(snap.Machines))
	for _, m := range snap.Machines {
		if regionAllowed(a, m.Region) {
			rows = append(rows, m)
		}
	}
	return providerMachinesWire{Machines: rows, FetchedAt: snap.FetchedAt, Cached: snap.Cached}, true
}

// handleListProviderMachines lists the machines of a provider account and which node each backs; ?refresh=1 asks the provider again within the minimum gap.
func (rt *Router) handleListProviderMachines(w http.ResponseWriter, r *http.Request) {
	out, ok := rt.poolSnapshot(w, r, r.URL.Query().Get("refresh") == "1")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetProviderMachine returns one machine of a provider account with its node match.
func (rt *Router) handleGetProviderMachine(w http.ResponseWriter, r *http.Request) {
	out, ok := rt.poolSnapshot(w, r, false)
	if !ok {
		return
	}
	for _, m := range out.Machines {
		if m.ID == r.PathValue("mid") {
			writeJSON(w, http.StatusOK, m)
			return
		}
	}
	rt.logger.Debug("api: provider machine not found", slog.String("account", r.PathValue("id")))
	writeError(w, http.StatusNotFound, "the machine was not found at the provider")
}

func cloudMachineFromPath(r *http.Request) cloudResource {
	return cloudInstanceResource(r.PathValue("id"), "", r.PathValue("mid"))
}
