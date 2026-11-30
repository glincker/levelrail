package k8sconn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const workloadsPayload = `{"metadata":{"continue":"tok/2=="},"items":[
 {"metadata":{"name":"web","namespace":"shop","annotations":{"secret":"ANNOTATION_LEAK"},"labels":{"x":"LABEL_LEAK"}},
  "spec":{"replicas":3,"template":{"spec":{"containers":[
   {"name":"app","image":"nginx:1.27","env":[{"name":"PASSWORD","value":"ENV_LEAK"}],"command":["COMMAND_LEAK"],"args":["ARGS_LEAK"]},
   {"name":"side","image":"envoy:1"}]}}},
  "status":{"readyReplicas":2}},
 {"metadata":{"name":"dns","namespace":"kube-system"},"spec":{"template":{"spec":{"containers":[{"image":"coredns:1"}]}}},"status":{}}]}`

func workloadsServer(t *testing.T, got *url.URL) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.URL
		_, _ = w.Write([]byte(workloadsPayload))
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(context.Background(), Config{
		Creds:   serverCreds(srv),
		Guard:   trafficpolicy.EgressGuard{AllowLoopback: true},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListUnmanagedWorkloads(t *testing.T) {
	var got url.URL
	c := workloadsServer(t, &got)
	page, err := c.ListUnmanagedWorkloads(context.Background(), "", 50, "a b&c")
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "/apis/apps/v1/deployments" {
		t.Errorf("path %q", got.Path)
	}
	q := got.Query()
	if q.Get("labelSelector") != "app.kubernetes.io/managed-by!=levelrail" || q.Get("limit") != "50" || q.Get("continue") != "a b&c" {
		t.Errorf("query %v", q)
	}
	if page.Continue != "tok/2==" || len(page.Items) != 2 {
		t.Fatalf("page %+v", page)
	}
	w := page.Items[0]
	if w != (Workload{Name: "web", Namespace: "shop", Image: "nginx:1.27", ExtraContainers: 1, ReadyReplicas: 2, DesiredReplicas: 3}) {
		t.Errorf("web %+v", w)
	}
	if d := page.Items[1]; d.DesiredReplicas != 1 || d.ExtraContainers != 0 || d.Namespace != "kube-system" {
		t.Errorf("default replicas %+v", d)
	}
	for _, leak := range []string{"ENV_LEAK", "COMMAND_LEAK", "ARGS_LEAK", "ANNOTATION_LEAK", "LABEL_LEAK", "PASSWORD"} {
		for _, it := range page.Items {
			if strings.Contains(it.Name+it.Namespace+it.Image, leak) {
				t.Errorf("%s leaked", leak)
			}
		}
	}
}

func TestListUnmanagedWorkloadsNamespace(t *testing.T) {
	var got url.URL
	c := workloadsServer(t, &got)
	if _, err := c.ListUnmanagedWorkloads(context.Background(), "shop", 0, ""); err != nil {
		t.Fatal(err)
	}
	if got.Path != "/apis/apps/v1/namespaces/shop/deployments" || got.Query().Has("limit") || got.Query().Has("continue") {
		t.Errorf("url %v", got.String())
	}
	for _, bad := range []string{"../nodes", "Shop", "a/b", "x?y=1"} {
		if _, err := c.ListUnmanagedWorkloads(context.Background(), bad, 0, ""); !errors.Is(err, ErrInvalidNamespace) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
