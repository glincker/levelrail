package k8sconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// Workload is a Deployment that Levelrail did not create, trimmed to what the list shows.
type Workload struct {
	Name            string
	Namespace       string
	Image           string
	ExtraContainers int
	ReadyReplicas   int
	DesiredReplicas int
}

// WorkloadPage is one page of unmanaged Deployments plus the token for the next page.
type WorkloadPage struct {
	Items    []Workload
	Continue string
}

// ErrInvalidNamespace means the namespace filter is not a DNS label.
var ErrInvalidNamespace = errors.New("k8sconn: namespace is not a valid DNS label")

// workloadList decodes only these fields so env, command, args and annotations never leave the cluster.
type workloadList struct {
	Metadata struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []struct {
		Metadata struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
		Spec struct {
			Replicas *int `json:"replicas"`
			Template struct {
				Spec struct {
					Containers []struct {
						Image string `json:"image"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
		Status struct {
			ReadyReplicas int `json:"readyReplicas"`
		} `json:"status"`
	} `json:"items"`
}

// ListUnmanagedWorkloads lists Deployments not labelled as managed by Levelrail, in one namespace or all.
func (c *Client) ListUnmanagedWorkloads(ctx context.Context, namespace string, limit int, cont string) (WorkloadPage, error) {
	path := "/apis/apps/v1/deployments"
	if namespace != "" {
		if !dnsLabel.MatchString(namespace) {
			return WorkloadPage{}, ErrInvalidNamespace
		}
		path = "/apis/apps/v1/namespaces/" + namespace + "/deployments"
	}
	q := url.Values{}
	q.Set("labelSelector", LabelManagedBy+"!="+ManagedByValue)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cont != "" {
		q.Set("continue", cont)
	}
	data, err := c.Do(ctx, "GET", path+"?"+q.Encode(), nil)
	if err != nil {
		return WorkloadPage{}, err
	}
	var l workloadList
	if err := json.Unmarshal(data, &l); err != nil {
		return WorkloadPage{}, fmt.Errorf("k8sconn: decode deployments: %w", err)
	}
	page := WorkloadPage{Items: make([]Workload, 0, len(l.Items)), Continue: l.Metadata.Continue}
	for _, it := range l.Items {
		w := Workload{
			Name:            it.Metadata.Name,
			Namespace:       it.Metadata.Namespace,
			ReadyReplicas:   it.Status.ReadyReplicas,
			DesiredReplicas: 1,
		}
		if it.Spec.Replicas != nil {
			w.DesiredReplicas = *it.Spec.Replicas
		}
		if cs := it.Spec.Template.Spec.Containers; len(cs) > 0 {
			w.Image = cs[0].Image
			w.ExtraContainers = len(cs) - 1
		}
		page.Items = append(page.Items, w)
	}
	return page, nil
}
