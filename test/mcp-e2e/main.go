// Command mcp-e2e drives a freshly built levelrail-mcp over stdio against a freshly built control plane.
// Everything lives in a temp dir and on loopback ports: no Docker, no real host, no cloud.
// Run it with: go run ./test/mcp-e2e
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type check struct {
	name string
	ok   bool
	note string
}

var results []check

func record(name string, ok bool, note string) {
	results = append(results, check{name, ok, note})
	status := "PASS"
	if !ok {
		status = "FAIL"
	}
	fmt.Printf("%s  %s  %s\n", status, name, note)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mcp-e2e:", err)
		os.Exit(1)
	}
	failed := 0
	for _, r := range results {
		if !r.ok {
			failed++
		}
	}
	fmt.Printf("\n%d checks, %d failed\n", len(results), failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func run() error {
	root, err := os.MkdirTemp("", "lr-mcp-e2e-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	dataDir := filepath.Join(root, "data")

	for _, b := range []struct{ out, pkg string }{{"levelrail", "./cmd/levelrail"}, {"levelrail-mcp", "./cmd/levelrail-mcp"}} {
		cmd := exec.CommandContext(context.Background(), //nolint:gosec // temp-dir binaries built by this program
			"go", "build", "-o", filepath.Join(root, b.out), b.pkg)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build %s: %w", b.pkg, err)
		}
	}

	ports := make([]string, 4)
	for i := range ports {
		p, err := freeAddr()
		if err != nil {
			return err
		}
		ports[i] = p
	}
	apiAddr := ports[0]
	cp := exec.CommandContext(context.Background(), //nolint:gosec // temp-dir binaries built by this program
		filepath.Join(root, "levelrail"))
	cp.Env = append(os.Environ(), "APP_DATA_DIR="+dataDir, "APP_HTTP_ADDR="+apiAddr, "APP_AGENT_ADDR="+ports[1],
		"APP_INGRESS_HTTP_ADDR="+ports[2], "APP_INGRESS_HTTPS_ADDR="+ports[3])
	// Control plane logs can mention config; keep them in the temp dir, never on the console.
	logf, err := os.Create(filepath.Join(root, "cp.log")) //nolint:gosec // temp dir
	if err != nil {
		return err
	}
	defer func() { _ = logf.Close() }()
	cp.Stdout, cp.Stderr = logf, logf
	if err := cp.Start(); err != nil {
		return err
	}
	defer func() { _ = cp.Process.Kill(); _ = cp.Wait() }()

	base := "http://" + apiAddr
	if err := waitReady(base + "/api/v1/auth/setup-status"); err != nil {
		return err
	}
	record("control plane boots without Docker", true, "listening on loopback")

	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	setup, err := os.ReadFile(filepath.Join(dataDir, "setup-token")) //nolint:gosec // temp dir
	if err != nil {
		return fmt.Errorf("read setup token: %w", err)
	}
	pw := randHex(16) + "Aa1!"
	st, body := postJSON(hc, base+"/api/v1/auth/register", map[string]any{
		"username": "mcp-e2e@example.test", "password": pw, "setup_token": strings.TrimSpace(string(setup)),
	})
	record("first-run register (setup token)", st == http.StatusCreated, fmt.Sprintf("status %d", st))
	if st != http.StatusCreated {
		return fmt.Errorf("register failed: %s", body)
	}
	readTok, err := createToken(hc, base, "mcp-e2e-read", []string{"read"})
	if err != nil {
		return err
	}
	rootTok, err := createToken(hc, base, "mcp-e2e-root", []string{"read", "write", "write:sensitive", "deploy"})
	if err != nil {
		return err
	}
	record("scoped API tokens created", true, "read-only and read/write/deploy")

	mcpBin := filepath.Join(root, "levelrail-mcp")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	s, err := connect(ctx, mcpBin, base, readTok, "--all", "--mode", "full", "--allow-write")
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	tools, err := listTools(ctx, s)
	if err != nil {
		return err
	}
	record("initialize + tools/list (read-only token)", len(tools) > 0, fmt.Sprintf("%d tools visible", len(tools)))
	_, hasWrite := tools["set_app_domains"]
	record("write tool hidden from read-only token", !hasWrite, "set_app_domains not listed")

	for _, name := range []string{"list_apps", "get_system_doctor", "get_system_status", "whoami", "get_onboarding_status"} {
		if _, ok := tools[name]; !ok {
			record("call "+name, false, "tool not listed")
			continue
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		record("call "+name, err == nil && !res.IsError, outcome(res, err))
	}

	// list_nodes is a read tool that needs root, so a read token is refused at the API.
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "list_nodes", Arguments: map[string]any{}})
	record("denied: root-only read tool with read-only token", err == nil && res.IsError && strings.Contains(outcome(res, err), "forbidden"), outcome(res, err))

	// Unknown app: proves the 404 path is a clean tool error, not a crash.
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "get_app_traffic", Arguments: map[string]any{"name": "no-such-app"}})
	record("call get_app_traffic (unknown app)", err == nil && res.IsError, "clean tool error: "+outcome(res, err))

	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "get_app_sleep", Arguments: map[string]any{"name": "web"}})
	record("call get_app_sleep", err == nil && !res.IsError, outcome(res, err))
	_, hasSleepWrite := tools["set_app_sleep"]
	record("set_app_sleep hidden from read-only token", !hasSleepWrite, "set_app_sleep not listed")

	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "set_app_domains", Arguments: map[string]any{"name": "no-such-app", "domains": []string{"x.example.test"}}})
	refused := err != nil || res.IsError
	record("denied: write call with read-only token", refused, outcome(res, err))

	st, _ = authedPost(hc, base+"/api/v1/apps", readTok, map[string]any{"name": "denied-app", "image": "nginx:latest"})
	record("denied: direct API write with read-only token", st == http.StatusForbidden, fmt.Sprintf("status %d", st))

	s2, err := connect(ctx, mcpBin, base, rootTok, "--all", "--mode", "full", "--allow-write")
	if err != nil {
		return err
	}
	defer func() { _ = s2.Close() }()
	tools2, err := listTools(ctx, s2)
	if err != nil {
		return err
	}
	_, hasWrite2 := tools2["set_app_domains"]
	record("write tool visible to write token", hasWrite2, fmt.Sprintf("%d tools visible", len(tools2)))
	return nil
}

func connect(ctx context.Context, bin, base, token string, args ...string) (*mcp.ClientSession, error) {
	cmd := exec.CommandContext(ctx, //nolint:gosec // temp-dir binaries built by this program
		bin, args...)
	cmd.Env = append(os.Environ(), "APP_API_URL="+base, "APP_API_TOKEN="+token)
	c := mcp.NewClient(&mcp.Implementation{Name: "mcp-e2e", Version: "0"}, nil)
	return c.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
}

func listTools(ctx context.Context, s *mcp.ClientSession) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	for t, err := range s.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		out[t.Name] = struct{}{}
	}
	return out, nil
}

func outcome(res *mcp.CallToolResult, err error) string {
	if err != nil {
		return "protocol error: " + trunc(err.Error())
	}
	if res.IsError {
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				return "tool error: " + trunc(t.Text)
			}
		}
		return "tool error"
	}
	return "ok"
}

func trunc(s string) string {
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

func freeAddr() (string, error) {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String(), nil
}

var probe = &http.Client{Timeout: 5 * time.Second}

func waitReady(url string) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, url, nil) //nolint:noctx // loopback readiness probe
		resp, err := probe.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("control plane did not become ready")
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func postJSON(hc *http.Client, url string, v any) (int, string) {
	return authedPost(hc, url, "", v)
}

func authedPost(hc *http.Client, url, token string, v any) (int, string) {
	b, _ := json.Marshal(v)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b)) //nolint:noctx // loopback only
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		// A bearer call must not ride the admin session cookie.
		hc = &http.Client{Timeout: hc.Timeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func createToken(hc *http.Client, base, name string, abilities []string) (string, error) {
	st, body := postJSON(hc, base+"/api/v1/auth/tokens", map[string]any{"name": name, "abilities": abilities})
	if st != http.StatusCreated && st != http.StatusOK {
		return "", fmt.Errorf("create token %s: status %d", name, st)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("create token %s: no token in response", name)
	}
	return out.Token, nil
}
