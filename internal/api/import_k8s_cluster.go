package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type k8sClusterImportRequest struct {
	Namespace   string   `json:"namespace"`
	Deployments []string `json:"deployments"`
}

var k8sObjectNameRe = lazyre.New(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// handleImportK8sCluster reads the picked Deployments, with their namespace's Services,
// Ingresses and referenced ConfigMaps, and feeds them to the YAML import. It only
// ever sends GET to the cluster and never reads Secrets.
func (rt *Router) handleImportK8sCluster(w http.ResponseWriter, r *http.Request) {
	// ref: 2844e5be68af
	cl, ok := rt.k8sReadClient(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[k8sClusterImportRequest](w, r, maxPlatformImportBody)
	if !ok {
		return
	}
	maxNames := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyK8sWorkloadsPageSize)
	if len(req.Deployments) == 0 || len(req.Deployments) > maxNames {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("pick between 1 and %d deployments", maxNames))
		return
	}
	for _, n := range append([]string{req.Namespace}, req.Deployments...) {
		if !k8sObjectNameRe.MatchString(n) {
			writeError(w, http.StatusBadRequest, "namespace and deployment names must be Kubernetes object names")
			return
		}
	}
	manifest, err := readK8sClusterManifest(r.Context(), cl, req)
	if err != nil {
		writeK8sCallErrorFix(w, err, "get deployments", "the read-only workloads ClusterRole from clusters rbac --workloads")
		return
	}
	next := r.Clone(r.Context())
	next.Header.Set("Content-Type", "application/yaml")
	next.Body = io.NopCloser(bytes.NewReader(manifest))
	next.ContentLength = int64(len(manifest))
	rt.handleImportK8s(w, next)
}

// readK8sClusterManifest returns the picked objects as a multi document stream. Only
// the Deployments are required; the related reads are skipped when the role lacks them.
func readK8sClusterManifest(ctx context.Context, cl *k8sconn.Client, req k8sClusterImportRequest) ([]byte, error) {
	ns := req.Namespace
	var docs [][]byte
	configMaps := map[string]bool{}
	for _, name := range req.Deployments {
		data, err := cl.Do(ctx, http.MethodGet, "/apis/apps/v1/namespaces/"+ns+"/deployments/"+name, nil)
		if err != nil {
			return nil, err
		}
		docs = append(docs, data)
		for _, m := range k8sConfigMapRefRe.FindAllSubmatch(data, -1) {
			configMaps[string(m[1])] = true
		}
	}
	for _, l := range []struct{ path, apiVersion, kind string }{
		{"/api/v1/namespaces/" + ns + "/services", "v1", "Service"},
		{"/apis/networking.k8s.io/v1/namespaces/" + ns + "/ingresses", "networking.k8s.io/v1", "Ingress"},
	} {
		data, err := cl.Do(ctx, http.MethodGet, l.path, nil)
		if err != nil {
			continue
		}
		var list struct {
			Items []map[string]any `json:"items"`
		}
		if json.Unmarshal(data, &list) != nil {
			continue
		}
		for _, item := range list.Items {
			// List items carry no apiVersion or kind, which the converter needs.
			item["apiVersion"], item["kind"] = l.apiVersion, l.kind
			if doc, err := json.Marshal(item); err == nil {
				docs = append(docs, doc)
			}
		}
	}
	for name := range configMaps {
		if !k8sObjectNameRe.MatchString(name) {
			continue
		}
		if data, err := cl.Do(ctx, http.MethodGet, "/api/v1/namespaces/"+ns+"/configmaps/"+name, nil); err == nil {
			docs = append(docs, data)
		}
	}
	parts := make([]string, len(docs))
	for i, d := range docs {
		parts[i] = string(d)
	}
	return []byte(strings.Join(parts, "\n---\n")), nil
}

// k8sConfigMapRefRe finds the ConfigMap names a Deployment's JSON refers to.
var k8sConfigMapRefRe = lazyre.New(`"(?:configMapRef|configMapKeyRef|configMap)":\s*\{[^{}]*?"name":\s*"([^"]+)"`)
