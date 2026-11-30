package k8sconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
)

const (
	revisionAnnotation = "deployment.kubernetes.io/revision"
	envRevisionKey     = "levelrail.dev/env-revision"
)

var (
	// ErrRolloutTarget means the deployment is missing or not one of ours.
	ErrRolloutTarget = errors.New("k8sconn: no such deployment owned by this install")
	// ErrRevisionGone means no ReplicaSet of the deployment carries that revision any more.
	ErrRevisionGone = errors.New("k8sconn: that revision is no longer kept by the cluster")
	// ErrRevisionCurrent means the revision is the one already running.
	ErrRevisionCurrent = errors.New("k8sconn: that revision is already the current one")
)

// Revision is one ReplicaSet generation of a deployment.
type Revision struct {
	Revision      int
	Image         string
	Created       string
	ReadyReplicas int
	Current       bool
}

type replicaSetDoc struct {
	Metadata struct {
		Annotations       map[string]string `json:"annotations"`
		CreationTimestamp string            `json:"creationTimestamp"`
		OwnerReferences   []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Spec struct {
		Template struct {
			Metadata struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
			Spec map[string]json.RawMessage `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		ReadyReplicas int `json:"readyReplicas"`
	} `json:"status"`
}

func (r replicaSetDoc) revision() int {
	n, _ := strconv.Atoi(r.Metadata.Annotations[revisionAnnotation])
	return n
}

func (r replicaSetDoc) image() string {
	var cs []struct {
		Image string `json:"image"`
	}
	if json.Unmarshal(r.Spec.Template.Spec["containers"], &cs) != nil || len(cs) == 0 {
		return ""
	}
	return cs[0].Image
}

// loadRollout reads the deployment's current revision and the ReplicaSets it owns.
func (c *Client) loadRollout(ctx context.Context, namespace, app, instance string) (int, []replicaSetDoc, error) {
	ns := url.PathEscape(namespace)
	data, err := c.Do(ctx, http.MethodGet, "/apis/apps/v1/namespaces/"+ns+"/deployments/"+url.PathEscape(app), nil)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return 0, nil, ErrRolloutTarget
	}
	if err != nil {
		return 0, nil, err
	}
	var d deploymentDoc
	if err := json.Unmarshal(data, &d); err != nil {
		return 0, nil, fmt.Errorf("k8sconn: decode deployment: %w", err)
	}
	if !ownedBy(d.Metadata.Labels, app, instance) {
		return 0, nil, ErrRolloutTarget
	}
	var meta struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(data, &meta)
	current, _ := strconv.Atoi(meta.Metadata.Annotations[revisionAnnotation])
	sel := LabelApp + "=" + app
	if instance != "" {
		sel += "," + LabelInstance + "=" + instance
	}
	rdata, err := c.Do(ctx, http.MethodGet, "/apis/apps/v1/namespaces/"+ns+"/replicasets?labelSelector="+url.QueryEscape(sel), nil)
	if err != nil {
		return 0, nil, err
	}
	var l struct {
		Items []replicaSetDoc `json:"items"`
	}
	if err := json.Unmarshal(rdata, &l); err != nil {
		return 0, nil, fmt.Errorf("k8sconn: decode replicasets: %w", err)
	}
	var mine []replicaSetDoc
	for _, rs := range l.Items {
		for _, o := range rs.Metadata.OwnerReferences {
			if o.Kind == "Deployment" && o.Name == app && rs.revision() > 0 {
				mine = append(mine, rs)
				break
			}
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].revision() > mine[j].revision() })
	return current, mine, nil
}

// RolloutHistory lists the ReplicaSet revisions the cluster still keeps, newest first.
func (c *Client) RolloutHistory(ctx context.Context, namespace, app, instance string) ([]Revision, error) {
	current, sets, err := c.loadRollout(ctx, namespace, app, instance)
	if err != nil {
		return nil, err
	}
	out := make([]Revision, 0, len(sets))
	for _, rs := range sets {
		out = append(out, Revision{Revision: rs.revision(), Image: rs.image(), Created: rs.Metadata.CreationTimestamp, ReadyReplicas: rs.Status.ReadyReplicas, Current: rs.revision() == current})
	}
	return out, nil
}

// Container fields copied from an old ReplicaSet. Anything else (labels, selectors, node
// placement, volumes) stays as the Deployment has it now.
var undoContainerFields = []string{"name", "image", "command", "args", "env", "envFrom", "ports", "resources", "readinessProbe", "livenessProbe", "securityContext"}

// Pod-level fields copied from an old ReplicaSet.
var undoPodFields = []string{"imagePullSecrets", "securityContext"}

// UndoRollout patches the Deployment template from the ReplicaSet of one revision and
// returns the image it went back to. It refuses a revision the cluster no longer keeps.
func (c *Client) UndoRollout(ctx context.Context, namespace, app, instance string, revision int) (string, error) {
	current, sets, err := c.loadRollout(ctx, namespace, app, instance)
	if err != nil {
		return "", err
	}
	if revision == current {
		return "", ErrRevisionCurrent
	}
	var target *replicaSetDoc
	for i := range sets {
		if sets[i].revision() == revision {
			target = &sets[i]
		}
	}
	if target == nil {
		return "", ErrRevisionGone
	}
	spec := map[string]any{}
	for _, f := range undoPodFields {
		if raw, ok := target.Spec.Template.Spec[f]; ok {
			spec[f] = raw
		}
	}
	var cs []map[string]json.RawMessage
	if err := json.Unmarshal(target.Spec.Template.Spec["containers"], &cs); err != nil || len(cs) == 0 {
		return "", ErrRevisionGone
	}
	kept := make([]map[string]json.RawMessage, 0, len(cs))
	for _, ct := range cs {
		m := map[string]json.RawMessage{}
		for _, f := range undoContainerFields {
			if raw, ok := ct[f]; ok {
				m[f] = raw
			}
		}
		kept = append(kept, m)
	}
	spec["containers"] = kept
	tmpl := map[string]any{"spec": spec}
	// Only our env marker is copied, so an env Secret rolls back with its Deployment.
	if v, ok := target.Spec.Template.Metadata.Annotations[envRevisionKey]; ok {
		tmpl["metadata"] = map[string]any{"annotations": map[string]string{envRevisionKey: v}}
	}
	body, err := json.Marshal(map[string]any{"spec": map[string]any{"template": tmpl}})
	if err != nil {
		return "", err
	}
	path := "/apis/apps/v1/namespaces/" + url.PathEscape(namespace) + "/deployments/" + url.PathEscape(app)
	if _, err := c.doType(ctx, http.MethodPatch, path, "application/merge-patch+json", body); err != nil {
		return "", err
	}
	return target.image(), nil
}
