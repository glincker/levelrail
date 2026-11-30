package k8sconn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const rsList = `{"items":[
{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"1"},"creationTimestamp":"2026-11-01T00:00:00Z","ownerReferences":[{"kind":"Deployment","name":"web"}]},
 "spec":{"template":{"metadata":{"labels":{"pod-template-hash":"x"}},"spec":{"nodeName":"n1","containers":[{"name":"web","image":"app:v1","env":[{"name":"A","value":"1"}],"volumeMounts":[{"name":"v"}]}]}}},"status":{"readyReplicas":0}},
{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"2"},"creationTimestamp":"2026-11-02T00:00:00Z","ownerReferences":[{"kind":"Deployment","name":"web"}]},
 "spec":{"template":{"spec":{"containers":[{"name":"web","image":"app:v2"}]}}},"status":{"readyReplicas":2}},
{"metadata":{"annotations":{"deployment.kubernetes.io/revision":"9"},"ownerReferences":[{"kind":"Deployment","name":"other"}]},"spec":{"template":{"spec":{"containers":[{"name":"x","image":"x"}]}}}}]}`

func newRolloutKube(t *testing.T, current string) (*Client, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var patches []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPatch:
			b, _ := io.ReadAll(r.Body)
			patches = append(patches, r.Header.Get("Content-Type")+" "+string(b))
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(r.URL.Path, "/deployments/web"):
			_, _ = w.Write([]byte(`{"metadata":{` + ownLbl + `,"annotations":{"deployment.kubernetes.io/revision":"` + current + `"}}}`))
		case strings.HasSuffix(r.URL.Path, "/replicasets"):
			_, _ = w.Write([]byte(rsList))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient(context.Background(), Config{Creds: serverCreds(srv), Guard: trafficpolicy.EgressGuard{AllowLoopback: true}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return c, &patches
}

func TestRolloutHistoryListsOwnedRevisionsNewestFirst(t *testing.T) {
	c, _ := newRolloutKube(t, "2")
	revs, err := c.RolloutHistory(context.Background(), "apps", "web", "i1")
	if err != nil || len(revs) != 2 || revs[0].Revision != 2 || !revs[0].Current || revs[0].ReadyReplicas != 2 || revs[1].Image != "app:v1" {
		t.Fatalf("history = %+v %v", revs, err)
	}
}

func TestUndoRolloutCopiesOnlyAllowlistedFields(t *testing.T) {
	c, patches := newRolloutKube(t, "2")
	img, err := c.UndoRollout(context.Background(), "apps", "web", "i1", 1)
	if err != nil || img != "app:v1" || len(*patches) != 1 {
		t.Fatalf("undo = %q %v %v", img, err, *patches)
	}
	p := (*patches)[0]
	if !strings.HasPrefix(p, "application/merge-patch+json ") || strings.Contains(p, "nodeName") || strings.Contains(p, "volumeMounts") || strings.Contains(p, "pod-template-hash") || !strings.Contains(p, `"env"`) {
		t.Fatalf("patch = %s", p)
	}
}

func TestUndoRolloutRefusesGoneAndCurrentRevisions(t *testing.T) {
	c, patches := newRolloutKube(t, "2")
	if _, err := c.UndoRollout(context.Background(), "apps", "web", "i1", 7); !errors.Is(err, ErrRevisionGone) {
		t.Fatalf("gone err = %v", err)
	}
	if _, err := c.UndoRollout(context.Background(), "apps", "web", "i1", 9); !errors.Is(err, ErrRevisionGone) {
		t.Fatalf("foreign replicaset err = %v", err)
	}
	if _, err := c.UndoRollout(context.Background(), "apps", "web", "i1", 2); !errors.Is(err, ErrRevisionCurrent) {
		t.Fatalf("current err = %v", err)
	}
	if len(*patches) != 0 {
		t.Fatalf("patched anyway: %v", *patches)
	}
}
