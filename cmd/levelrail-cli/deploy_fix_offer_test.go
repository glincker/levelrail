package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/failure"
)

// fixServer is a failed deploy "b1" of an app on port 3000; a redeploy records "d2".
type fixServer struct {
	*fakeUp
	diagnosis apiclient.DiagnosisResource
	second    string
	failCode  string
	deployed  bool
}

func newFixServer(t *testing.T, fx apiclient.DiagnosisFix) (*fixServer, *httptest.Server) {
	t.Helper()
	f := &fixServer{
		fakeUp:    &fakeUp{dbs: map[string]bool{}, calls: map[string]int{}, secrets: map[string]string{}},
		diagnosis: apiclient.DiagnosisResource{Causes: []apiclient.DiagnosisCause{{Confidence: "high", Fixes: []apiclient.DiagnosisFix{fx}}}},
		second:    "healthy",
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fixServer) serve(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	image := "shop:abc"
	switch {
	case strings.HasSuffix(r.URL.Path, "/diagnose"):
		reply(f.diagnosis)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deploys"):
		f.deployed = true
		w.WriteHeader(http.StatusAccepted)
		reply(map[string]any{})
	case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/deploys/"):
		if f.deployed {
			reply(map[string]any{"id": "d2", "image": image, "outcome": f.second})
			return
		}
		d := map[string]any{"id": "b1", "image": image, "outcome": "failed"}
		if f.failCode != "" {
			d["failure"] = map[string]any{"code": f.failCode}
		}
		reply(d)
	default:
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps" {
			defer func() { f.app.Image = image }()
		}
		f.fakeUp.serve(w, r)
		if strings.HasSuffix(r.URL.Path, "/builds") && f.failCode == "" {
			f.app.Image = image
		}
	}
}

func portFix() apiclient.DiagnosisFix {
	return apiclient.DiagnosisFix{N: 1, Label: "Change the app port from 3000 to 8080", Kind: "patch", Redeploy: true,
		Changes: []apiclient.DiagnosisChange{{Field: "port", From: "3000", To: "8080"}}}
}

func TestDeployFixOffer(t *testing.T) {
	const command = "apps diagnose shop --deploy b1 --apply-fix 1 --redeploy"
	needsValue := apiclient.DiagnosisFix{N: 1, Label: "Set DB_PASSWORD", Kind: "input", Redeploy: true,
		Changes: []apiclient.DiagnosisChange{{Field: "env.DB_PASSWORD", NeedsInput: true}}}
	tests := []struct {
		name, answer, second, failCode string
		fix                            apiclient.DiagnosisFix
		terminal                       bool
		extra                          []string
		wantCode, wantPort             int
		want, unwanted                 []string
	}{
		{name: "yes applies and follows", terminal: true, answer: "y\n", fix: portFix(), wantCode: exitOK, wantPort: 8080,
			want: []string{"port: 3000 -> 8080", "deploy d2: healthy"}},
		{name: "second failure stops", terminal: true, answer: "y\n", second: "failed", fix: portFix(), wantCode: exitDeployNotHealthy, wantPort: 8080,
			want: []string{"deploy d2: failed"}},
		{name: "answer no", terminal: true, answer: "\n", fix: portFix(), wantCode: exitDeployNotHealthy, wantPort: 3000,
			want: []string{"nothing changed", command}},
		{name: "no terminal", answer: "y\n", fix: portFix(), wantCode: exitDeployNotHealthy, wantPort: 3000,
			want: []string{command}, unwanted: []string{"Apply and redeploy?"}},
		{name: "json never asks", terminal: true, answer: "y\n", fix: portFix(), extra: []string{"--json"}, wantCode: exitDeployNotHealthy, wantPort: 3000,
			want: []string{"fix_command", command}, unwanted: []string{"Apply and redeploy?"}},
		{name: "needs a value", terminal: true, answer: "y\n", fix: needsValue, wantCode: exitDeployNotHealthy, wantPort: 3000,
			extra: []string{"--ref", "dev"},
			want:  []string{"up --name 'shop' --api-url 'http://", "--ref 'dev' --env-file PATH '", "(put DB_PASSWORD", "also pass again: --token"}, unwanted: []string{"Apply and redeploy?"}},
		{name: "failed build", terminal: true, answer: "y\n", failCode: failure.CodeCompileError, fix: portFix(), wantCode: exitDeployNotHealthy, wantPort: 3000,
			want: []string{"apps diagnose shop --deploy b1 --apply-fix 1\n"}, unwanted: []string{"Apply and redeploy?", "--redeploy"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFixServer(t, tc.fix)
			f.failCode = tc.failCode
			if tc.second != "" {
				f.second = tc.second
			}
			old := deployFixAsks
			t.Cleanup(func() { deployFixAsks = old })
			deployFixAsks = func(_ io.Reader, _, jsonOut bool) bool { return tc.terminal && !jsonOut }
			args := append([]string{newUpProject(t), "--api-url", srv.URL, "--token", "t", "--name", "shop", "--port", "3000", "--allow-unpushed"}, tc.extra...)
			var out, errb bytes.Buffer
			code := runUp("levelrail-cli-test", args, &out, &errb, envMap(), strings.NewReader(tc.answer))
			all := out.String() + errb.String()
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d\n%s", code, tc.wantCode, all)
			}
			if f.app.Port != tc.wantPort {
				t.Errorf("port = %d, want %d\n%s", f.app.Port, tc.wantPort, all)
			}
			if f.deployed != (tc.wantPort == 8080) {
				t.Errorf("redeployed = %v\n%s", f.deployed, all)
			}
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("output lacks %q:\n%s", w, all)
				}
			}
			for _, w := range tc.unwanted {
				if strings.Contains(all, w) {
					t.Errorf("output must not contain %q:\n%s", w, all)
				}
			}
		})
	}
}

// After a failed rollout GET shows the serving image; the fix must not write it back.
func TestDeployFixKeepsPendingImage(t *testing.T) {
	var put map[string]any
	var deployed struct {
		Image string `json:"image"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodPut:
			_ = json.NewDecoder(r.Body).Decode(&put)
			reply(put)
		case r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&deployed)
			reply(map[string]any{})
		case strings.Contains(r.URL.Path, "/deploys/"):
			reply(map[string]any{"id": "b1", "image": "shop:b", "outcome": "failed"})
		default:
			reply(map[string]any{"name": "shop", "port": 3000, "image": "shop:a", "pending_image": "shop:b"})
		}
	}))
	t.Cleanup(srv.Close)
	client := apiClientFromFlags("levelrail-cli-test", srv.URL, "t", "", envMap())
	o := &deployFixOffer{app: "shop", deployID: "b1", fix: portFix()}
	if err := o.canRedeploy(context.Background(), client); err != nil {
		t.Fatalf("canRedeploy: %v", err)
	}
	if _, err := client.ApplyDiagnosisFix(context.Background(), "shop", o.deployID, o.fix, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, sent := put["image"]; sent || put == nil {
		t.Errorf("PUT must omit image: %v", put)
	}
	if _, err := redeployAfterFix(context.Background(), client, "shop"); err != nil {
		t.Fatal(err)
	}
	put = nil
	app := appResource{Name: "shop", Image: "shop:a", PendingImage: "shop:b"}
	plan := createPlan{CreateBody: appResource{Replicas: 2}}
	if err := updateExistingApp(context.Background(), client, app, plan, upInference{}, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if put["image"] != "shop:b" {
		t.Errorf("up wrote image %v, want shop:b", put["image"])
	}
	if deployed.Image != "shop:b" {
		t.Errorf("redeployed %q, want shop:b", deployed.Image)
	}
}

func TestRetryFlags(t *testing.T) {
	flags, named := retryFlags([]string{"--memory", "1Gi", "--profile=prod", "--token", "tok-value",
		"--secret", "KEY=hidden-value", "--env=A=plain-value", "--build-env", "NPM_TOKEN=hidden-value",
		"--include", "dist", "--port", "3000", "--repo", "https://u:pw@example.com/r.git", "."})
	got := flags + " " + strings.Join(named, ",")
	want := " --memory '1Gi' --profile 'prod' --include 'dist' --repo 'https://example.com/r.git' --token,--secret KEY,--env A,--build-env NPM_TOKEN"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
