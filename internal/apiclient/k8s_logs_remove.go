package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// K8sRemoveResult is the response of DELETE /api/v1/clusters/{name}/deployments/{app}.
type K8sRemoveResult struct {
	App       string   `json:"app"`
	Namespace string   `json:"namespace"`
	Deleted   []string `json:"deleted"`
	Absent    []string `json:"absent"`
}

// GetK8sDeploymentLogs calls GET /api/v1/clusters/{name}/deployments/{app}/logs and returns the text.
func (c *Client) GetK8sDeploymentLogs(ctx context.Context, name, app, pod string, tail int) (string, error) {
	q := url.Values{}
	if pod != "" {
		q.Set("pod", pod)
	}
	if tail > 0 {
		q.Set("tail", strconv.Itoa(tail))
	}
	path := k8sClusterPath(name) + "/deployments/" + PathEscape(app) + "/logs"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	b, err := c.rawRequest(ctx, http.MethodGet, path, nil)
	return string(b), err
}

// RemoveK8sDeployment calls DELETE /api/v1/clusters/{name}/deployments/{app}.
func (c *Client) RemoveK8sDeployment(ctx context.Context, name, app string) (K8sRemoveResult, error) {
	var out K8sRemoveResult
	err := c.do(ctx, http.MethodDelete, k8sClusterPath(name)+"/deployments/"+PathEscape(app), nil, &out)
	return out, err
}

// K8sRevision is one entry of GET /api/v1/clusters/{name}/deployments/{app}/rollout/history.
type K8sRevision struct {
	Revision      int    `json:"revision"`
	Image         string `json:"image"`
	Created       string `json:"created"`
	ReadyReplicas int    `json:"ready_replicas"`
	Current       bool   `json:"current"`
}

// K8sRolloutHistory is the response of the rollout history route.
type K8sRolloutHistory struct {
	App       string        `json:"app"`
	Namespace string        `json:"namespace"`
	Revisions []K8sRevision `json:"revisions"`
}

// K8sRolloutUndoResult is the response of POST .../rollout/undo.
type K8sRolloutUndoResult struct {
	App       string `json:"app"`
	Namespace string `json:"namespace"`
	Revision  int    `json:"revision"`
	Image     string `json:"image"`
}

// GetK8sRolloutHistory calls GET /api/v1/clusters/{name}/deployments/{app}/rollout/history.
func (c *Client) GetK8sRolloutHistory(ctx context.Context, name, app string) (K8sRolloutHistory, error) {
	var out K8sRolloutHistory
	err := c.do(ctx, http.MethodGet, k8sClusterPath(name)+"/deployments/"+PathEscape(app)+"/rollout/history", nil, &out)
	return out, err
}

// UndoK8sRollout calls POST /api/v1/clusters/{name}/deployments/{app}/rollout/undo.
func (c *Client) UndoK8sRollout(ctx context.Context, name, app string, revision int) (K8sRolloutUndoResult, error) {
	var out K8sRolloutUndoResult
	body := map[string]int{"revision": revision}
	err := c.do(ctx, http.MethodPost, k8sClusterPath(name)+"/deployments/"+PathEscape(app)+"/rollout/undo", body, &out)
	return out, err
}
