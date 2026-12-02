package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/awsx/cloudwatch"
	"github.com/glincker/levelrail/internal/awsx/ec2snap"
	"github.com/glincker/levelrail/internal/awsx/elasticache"
	"github.com/glincker/levelrail/internal/awsx/rds"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// The feed filters accounts per caller and never touches the shared summary cache.
func init() {
	tenantRoutes["GET /api/v1/cloud/resources"] = true
}

const cloudResourcesUnreachable = "account could not be read"

// cloudResourceCounts uses nil for a service that is switched off or failed.
type cloudResourceCounts struct {
	EBSVolumes         *int `json:"ebs_volumes"`
	EBSSnapshots       *int `json:"ebs_snapshots"`
	RDSClusters        *int `json:"rds_clusters"`
	ElastiCacheCluster *int `json:"elasticache_clusters"`
	Idle               *int `json:"idle"`
}

type cloudResourcesAccount struct {
	ID        string               `json:"id"`
	Provider  string               `json:"provider"`
	Name      string               `json:"name"`
	Region    string               `json:"region,omitempty"`
	Supported bool                 `json:"supported"`
	Resources *cloudResourceCounts `json:"resources"`
	Error     string               `json:"error,omitempty"`
}

type cloudResourcesResponse struct {
	Accounts    []cloudResourcesAccount `json:"accounts"`
	Truncated   bool                    `json:"truncated"`
	GeneratedAt string                  `json:"generated_at"`
}

func countPtr(n int) *int { return &n }

// handleCloudResources handles GET /api/v1/cloud/resources: resource counts per
// connected account the caller may view, one failing account never fails the call.
func (rt *Router) handleCloudResources(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.cloudStoreOr501(w)
	if !ok {
		return
	}
	ctx := r.Context()
	accts, err := st.ListCloudAccounts(ctx, "")
	if err != nil {
		rt.internalError(w, "api: cloud resources: list accounts", err)
		return
	}
	if accts, err = rt.cloudAccountVisible(r, st, accts); err != nil {
		rt.internalError(w, "api: cloud resources: visibility", err)
		return
	}
	limit, conc, timeout := 50, 4, 10*time.Second
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDashboardCloudAccounts)
		conc = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDashboardCloudConcurrency)
		timeout = time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDashboardCloudTimeout)) * time.Second
	}
	out := cloudResourcesResponse{Accounts: []cloudResourcesAccount{}, GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(accts) > limit {
		accts, out.Truncated = accts[:limit], true
	}
	rows := make([]cloudResourcesAccount, len(accts))
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i, a := range accts {
		rows[i] = cloudResourcesAccount{ID: a.ID, Provider: a.Provider, Name: a.DisplayName, Supported: a.Provider == "aws"}
		if !rows[i].Supported {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			rt.fillAWSCounts(cctx, a, &rows[i])
		}()
	}
	wg.Wait()
	out.Accounts = rows
	writeJSON(w, http.StatusOK, out)
}

// fillAWSCounts reads the default region of one account; errors are reduced to a fixed phrase so no provider text leaks.
func (rt *Router) fillAWSCounts(ctx context.Context, a store.CloudAccount, row *cloudResourcesAccount) {
	counts := &cloudResourceCounts{}
	row.Resources = counts
	failed := false
	region := ""
	call := func(svc string, read func(c awsCall) (int, error)) *int {
		if failed || !rt.awsServiceOn(svc) {
			return nil
		}
		c, status, _ := rt.awsCallForAccount(ctx, a, svc, "")
		if status != 0 {
			failed = true
			return nil
		}
		region = c.region
		n, err := read(c)
		if err != nil {
			failed = true
			return nil
		}
		return countPtr(n)
	}
	counts.EBSVolumes = call(ec2snap.ServiceName, func(c awsCall) (int, error) {
		l, err := ec2snap.New(c.client, c.guard).DescribeVolumes(ctx, c.region, "")
		return len(l), err
	})
	counts.EBSSnapshots = call(ec2snap.ServiceName, func(c awsCall) (int, error) {
		l, err := ec2snap.New(c.client, c.guard).DescribeSnapshots(ctx, c.region, "")
		return len(l), err
	})
	counts.RDSClusters = call(rds.ServiceName, func(c awsCall) (int, error) {
		l, err := rds.New(c.client, c.guard).DescribeDBClusters(ctx, c.region)
		return len(l), err
	})
	counts.ElastiCacheCluster = call(elasticache.ServiceName, func(c awsCall) (int, error) {
		l, err := elasticache.New(c.client, c.guard).DescribeCacheClusters(ctx, c.region)
		return len(l), err
	})
	counts.Idle = call(cloudwatch.ServiceName, func(c awsCall) (int, error) {
		l, err := rt.idleSuggestions(ctx, c)
		return len(l), err
	})
	row.Region = region
	if failed {
		row.Error = cloudResourcesUnreachable
	}
}
