package provision

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	// The read-only cloud-platform scope covers Compute and Cloud SQL listing without any write access.
	gcpReadOnlyScope  = "https://www.googleapis.com/auth/cloud-platform.read-only"
	gcpSQLAdminBase   = "https://sqladmin.googleapis.com/v1/projects/"
	gcpInventoryRoute = "/aggregated/"
)

// GCPInventory lists Compute Engine and Cloud SQL resources of the key's project, read-only.
type GCPInventory struct {
	compute *httpClient
	sql     *httpClient
	lim     InventoryLimits
}

// NewGCPInventory builds a lister from the stored service account JSON key.
func NewGCPInventory(credentialJSON string, lim InventoryLimits) (*GCPInventory, error) {
	projectID, err := parseGCPProjectID(credentialJSON)
	if err != nil {
		return nil, ErrInventoryDenied
	}
	jwt, err := google.JWTConfigFromJSON([]byte(credentialJSON), gcpReadOnlyScope)
	if err != nil {
		return nil, ErrInventoryDenied
	}
	return newGCPInventory(jwt.TokenSource(context.Background()), gcpComputeBaseURL+projectID, gcpSQLAdminBase+projectID, lim), nil
}

func newGCPInventory(ts oauth2.TokenSource, computeBase, sqlBase string, lim InventoryLimits) *GCPInventory {
	tok := func(context.Context) (string, error) {
		t, err := ts.Token()
		if err != nil {
			return "", err
		}
		return t.AccessToken, nil
	}
	c, s := newHTTPClientWithTokenFunc(computeBase, tok), newHTTPClientWithTokenFunc(sqlBase, tok)
	c.http.CheckRedirect, s.http.CheckRedirect = refuseRedirect, refuseRedirect
	return &GCPInventory{compute: c, sql: s, lim: lim}
}

func (g *GCPInventory) pageSize() string {
	n := g.lim.MaxItems
	if n > 500 {
		n = 500
	}
	return strconv.Itoa(n)
}

func gcpPath(path, pageSize, token string) string {
	q := url.Values{"maxResults": {pageSize}}
	if token != "" {
		q.Set("pageToken", token)
	}
	return path + "?" + q.Encode()
}

type gcpAggregatedResponse struct {
	Items map[string]struct {
		Instances []gcpInventoryItem `json:"instances"`
		Disks     []gcpInventoryItem `json:"disks"`
	} `json:"items"`
	NextPageToken string `json:"nextPageToken"`
}

type gcpInventoryItem struct {
	Name        string `json:"name"`
	Zone        string `json:"zone"`
	Status      string `json:"status"`
	MachineType string `json:"machineType"`
	Type        string `json:"type"`
	SizeGB      string `json:"sizeGb"`
}

func (g *GCPInventory) aggregated(ctx context.Context, kind string) (InventoryList, error) {
	return pageWalk(ctx, g.lim, func(ctx context.Context, token string) ([]CloudResource, string, error) {
		var resp gcpAggregatedResponse
		if err := g.compute.do(ctx, "GET", gcpPath(gcpInventoryRoute+kind, g.pageSize(), token), nil, &resp); err != nil {
			return nil, "", err
		}
		var out []CloudResource
		for _, scope := range resp.Items {
			list := scope.Instances
			if kind == "disks" {
				list = scope.Disks
			}
			for _, it := range list {
				r := CloudResource{Name: it.Name, Location: lastSegment(it.Zone), State: it.Status, Type: lastSegment(it.MachineType)}
				if kind == "instances" {
					r.Power = gcpPower(it.Status)
				}
				if kind == "disks" {
					r.Type = lastSegment(it.Type)
					r.SizeGB, _ = strconv.Atoi(it.SizeGB)
				}
				out = append(out, r)
			}
		}
		return out, resp.NextPageToken, nil
	})
}

// gcpPower maps a Compute Engine status to the same words Azure uses.
func gcpPower(status string) string {
	switch status {
	case "RUNNING":
		return "running"
	case "TERMINATED", "STOPPED", "SUSPENDED":
		return "stopped"
	case "":
		return ""
	}
	return strings.ToLower(status)
}

// Instances lists Compute Engine instances across all zones.
func (g *GCPInventory) Instances(ctx context.Context) (InventoryList, error) {
	return g.aggregated(ctx, "instances")
}

// Disks lists persistent disks across all zones.
func (g *GCPInventory) Disks(ctx context.Context) (InventoryList, error) {
	return g.aggregated(ctx, "disks")
}

// SQLInstances lists Cloud SQL instances.
func (g *GCPInventory) SQLInstances(ctx context.Context) (InventoryList, error) {
	return pageWalk(ctx, g.lim, func(ctx context.Context, token string) ([]CloudResource, string, error) {
		var resp struct {
			Items []struct {
				Name            string `json:"name"`
				Region          string `json:"region"`
				State           string `json:"state"`
				DatabaseVersion string `json:"databaseVersion"`
			} `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := g.sql.do(ctx, "GET", gcpPath("/instances", g.pageSize(), token), nil, &resp); err != nil {
			return nil, "", err
		}
		out := make([]CloudResource, 0, len(resp.Items))
		for _, it := range resp.Items {
			out = append(out, CloudResource{Name: it.Name, Location: it.Region, State: it.State, Type: strings.ToLower(it.DatabaseVersion)})
		}
		return out, resp.NextPageToken, nil
	})
}
