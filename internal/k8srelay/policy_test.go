package k8srelay

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testPolicy(t *testing.T, cfg Config) *Policy {
	t.Helper()
	p, err := NewPolicy(cfg, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func req(method, target string, hdr ...string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	return r
}

func ruleOf(err error) string {
	var de *DenyError
	if errors.As(err, &de) {
		return de.Rule
	}
	return ""
}

func TestPolicyDeny(t *testing.T) {
	p := testPolicy(t, Config{Namespaces: []string{"apps"}, Writes: true})
	const ns = "/api/v1/namespaces/apps/"
	cases := []struct {
		name string
		r    *http.Request
		rule string
	}{
		{"dotdot", req("GET", ns+"pods/../secrets"), "path_ambiguous"},
		{"dotdot in ns", req("GET", "/api/v1/namespaces/apps/../kube-system/pods"), "path_ambiguous"},
		{"encoded slash", req("GET", "/api/v1/namespaces/apps%2fx/pods"), "path_chars"},
		{"encoded slash upper", req("GET", ns+"pods%2Fx"), "path_chars"},
		{"encoded dot", req("GET", ns+"pods/%2e%2e/secrets"), "path_chars"},
		{"double slash", req("GET", "/api/v1/namespaces//apps/pods"), "path_ambiguous"},
		{"trailing slash", req("GET", ns+"pods/"), "path_ambiguous"},
		{"backslash", req("GET", ns+`pods\x`), "path_chars"},
		{"semicolon", req("GET", ns+"pods;x"), "path_chars"},
		{"uppercase resource", req("GET", ns+"Pods"), "resource_form"},
		{"uppercase ns", req("GET", "/api/v1/namespaces/Apps/pods"), "namespace_form"},
		{"override header", req("GET", ns+"pods", "X-HTTP-Method-Override", "DELETE"), "method_override"},
		{"override header 2", req("POST", ns+"services", "X-Method-Override", "PUT"), "method_override"},
		{"upgrade", req("GET", ns+"pods/web/log", "Connection", "Upgrade", "Upgrade", "SPDY/3.1"), "upgrade"},
		{"method head", req("HEAD", ns+"pods"), "method"},
		{"method connect", req("CONNECT", ns+"pods"), "method"},
		{"exec", req("POST", ns+"pods/web/exec"), "subresource"},
		{"attach", req("GET", ns+"pods/web/attach"), "subresource"},
		{"portforward", req("GET", ns+"pods/web/portforward"), "subresource"},
		{"pod proxy", req("GET", ns+"pods/web/proxy"), "subresource"},
		{"service proxy", req("GET", ns+"services/web/proxy"), "subresource"},
		{"ephemeral", req("PUT", ns+"pods/web/ephemeralcontainers"), "subresource"},
		{"scale", req("PUT", "/apis/apps/v1/namespaces/apps/deployments/web/scale"), "subresource"},
		{"status write", req("PUT", "/apis/apps/v1/namespaces/apps/deployments/web/status"), "subresource"},
		{"secrets list", req("GET", ns+"secrets"), "verb"},
		{"secrets watch", req("GET", ns+"secrets?watch=true"), "verb"},
		{"other namespace", req("GET", "/api/v1/namespaces/kube-system/pods"), "namespace"},
		{"selector namespace", req("GET", ns+"pods?fieldSelector=metadata.namespace%3Dkube-system"), "query_namespace"},
		{"selector namespace case", req("GET", ns+"pods?fieldSelector=Metadata.Namespace%3Dx"), "query_namespace"},
		{"unknown param", req("GET", ns+"pods?pretty=true"), "query_param"},
		{"duplicate param", req("GET", ns+"pods?limit=1&limit=2"), "query_duplicate"},
		{"bad limit", req("GET", ns+"pods?limit=-1"), "query_limit"},
		{"cluster off nodes", req("GET", "/api/v1/nodes"), "cluster_read_off"},
		{"cluster off namespaces", req("GET", "/api/v1/namespaces"), "cluster_read_off"},
		{"cluster ingresses", req("GET", "/apis/networking.k8s.io/v1/ingresses"), "cluster_read_off"},
		{"rbac", req("GET", "/apis/rbac.authorization.k8s.io/v1/clusterroles"), "not_allowed"},
		{"rbac ns", req("GET", "/apis/rbac.authorization.k8s.io/v1/namespaces/apps/roles"), "not_allowed"},
		{"crd", req("GET", "/apis/apiextensions.k8s.io/v1/customresourcedefinitions"), "not_allowed"},
		{"wrong version", req("GET", "/apis/apps/v1beta1/namespaces/apps/deployments"), "not_allowed"},
		{"deletecollection", req("DELETE", ns+"services"), "deletecollection"},
		{"post with name", req("POST", ns+"services/web"), "verb"},
		{"put without name", req("PUT", ns+"services"), "verb"},
		{"pods write", req("POST", ns+"pods"), "verb"},
		{"get watch single", req("GET", "/apis/apps/v1/namespaces/apps/deployments/web?watch=true"), "verb"},
		{"watch replicasets", req("GET", "/apis/apps/v1/namespaces/apps/replicasets?watch=true"), "verb"},
		{"nonresource query", req("GET", "/version?x=1"), "nonresource"},
		{"nonresource post", req("POST", "/readyz"), "nonresource"},
		{"healthz", req("GET", "/healthz"), "path_unknown"},
		{"metrics", req("GET", "/metrics"), "path_unknown"},
		{"logs path", req("GET", "/logs"), "path_unknown"},
		{"too deep", req("GET", ns+"pods/web/log/x"), "path_unknown"},
		{"write param on read", req("GET", ns+"pods?fieldManager=x"), "query_param"},
		{"read param on write", req("POST", ns+"services?watch=true"), "query_param"},
		{"dryrun value", req("POST", ns+"services?dryRun=Maybe"), "query_dryrun"},
		{"url too long", req("GET", ns+"pods?labelSelector="+strings.Repeat("a", 3000)), "url_too_long"},
		{"selector too long", req("GET", ns+"pods?labelSelector="+strings.Repeat("a", 600)), "query_selector"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.Check(tc.r)
			if got := ruleOf(err); got != tc.rule {
				t.Fatalf("rule = %q (%v), want %q", got, err, tc.rule)
			}
		})
	}
}

func TestPolicyWritesOffAndClusterRead(t *testing.T) {
	ro := testPolicy(t, Config{Namespaces: []string{"apps"}})
	if _, err := ro.Check(req("POST", "/api/v1/namespaces/apps/services")); ruleOf(err) != "writes_off" {
		t.Fatalf("writes must be off, got %v", err)
	}
	if _, err := ro.Check(req("GET", "/api/v1/namespaces/apps/pods")); err != nil {
		t.Fatal(err)
	}
	cr := testPolicy(t, Config{Namespaces: []string{"apps"}, ClusterRead: true})
	for _, target := range []string{"/api/v1/nodes", "/api/v1/nodes/n1", "/api/v1/namespaces", "/api/v1/namespaces/apps", "/apis/networking.k8s.io/v1/ingresses"} {
		if _, err := cr.Check(req("GET", target)); err != nil {
			t.Errorf("%s: %v", target, err)
		}
	}
	if _, err := cr.Check(req("POST", "/apis/authorization.k8s.io/v1/selfsubjectrulesreviews")); err != nil {
		t.Errorf("rules review: %v", err)
	}
	if _, err := cr.Check(req("POST", "/api/v1/namespaces")); err == nil {
		t.Error("namespace create must be denied")
	}
	if _, err := cr.Check(req("GET", "/api/v1/nodes?watch=true")); err == nil {
		t.Error("cluster watch must be denied")
	}
}

func TestPolicyAllowAndClamp(t *testing.T) {
	lim := DefaultLimits()
	p := testPolicy(t, Config{Namespaces: []string{"apps", "web"}, Writes: true})
	for _, target := range []string{
		"/api/v1/namespaces/web/pods?labelSelector=app%3Dx&limit=50",
		"/api/v1/namespaces/apps/pods/p1/log?tailLines=10",
		"/api/v1/namespaces/apps/secrets/s1",
		"/apis/apps/v1/namespaces/apps/deployments/d1",
		"/apis/networking.k8s.io/v1/namespaces/apps/ingresses",
		"/version", "/readyz",
	} {
		if _, err := p.Check(req("GET", target)); err != nil {
			t.Errorf("%s: %v", target, err)
		}
	}
	d, err := p.Check(req("GET", "/apis/apps/v1/namespaces/apps/deployments?watch=true&timeoutSeconds=999999"))
	if err != nil || !d.Stream || d.Query.Get("timeoutSeconds") != "1800" {
		t.Fatalf("watch clamp: %+v %v", d, err)
	}
	d, err = p.Check(req("GET", "/api/v1/namespaces/apps/pods/p/log?follow=true&tailLines=999999"))
	if err != nil || !d.Stream || d.Query.Get("tailLines") != "2000" || d.Query.Get("limitBytes") == "" {
		t.Fatalf("log clamp: %+v %v", d, err)
	}
	d, err = p.Check(req("POST", "/api/v1/namespaces/apps/services?fieldManager=evil&dryRun=All"))
	if err != nil || d.Query.Get("fieldManager") != "levelrail" || d.Query.Get("dryRun") != "All" {
		t.Fatalf("manager forced: %+v %v", d, err)
	}
	_ = lim
}

func TestNewPolicyRejectsBadInput(t *testing.T) {
	if _, err := NewPolicy(Config{Namespaces: []string{"Bad_NS"}}, DefaultLimits()); err == nil {
		t.Error("bad namespace accepted")
	}
	if _, err := NewPolicy(Config{}, Limits{}); err == nil {
		t.Error("zero limits accepted")
	}
}
