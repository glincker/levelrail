//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/stressseed"
)

const (
	envPageBudgetFile       = "APP_PAGE_BUDGET_FILE"
	envPageBudgetTimeFactor = "APP_PAGE_BUDGET_TIME_FACTOR"
	pageBudgetFixture       = "testdata/page_budget.json"
	pageBudgetBootWait      = 90 * time.Second
	envPageBudgetChild      = "PAGE_BUDGET_CHILD"
	pageBudgetResultTag     = "page_budget_test.go:"
)

type pageBudgetFile struct {
	Fleet struct {
		Apps          int    `json:"apps"`
		Databases     int    `json:"databases"`
		Nodes         int    `json:"nodes"`
		Deploys       int    `json:"deploys"`
		EnvsPerApp    int    `json:"envs_per_app"`
		DomainsPerApp int    `json:"domains_per_app"`
		Seed          uint64 `json:"seed"`
	} `json:"fleet"`
	TimeRounds int `json:"time_rounds"`
	Pages      []struct {
		Name   string `json:"name"`
		Budget struct {
			Requests   int     `json:"requests"`
			ResponseKB float64 `json:"response_kb"`
			ServerMS   float64 `json:"server_ms"`
		} `json:"budget"`
		Requests []string `json:"requests"`
	} `json:"pages"`
}

var pageBudgetAgo = regexp.MustCompile(`\{ago:(\d+)\}`)

func expandAgo(target string, now time.Time) string {
	return pageBudgetAgo.ReplaceAllStringFunc(target, func(m string) string {
		n, _ := strconv.Atoi(pageBudgetAgo.FindStringSubmatch(m)[1])
		return now.Add(-time.Duration(n) * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	})
}

// TestPageRequestBudget boots the real control plane over a seeded small fleet, replays each
// main page's recorded cold load requests and holds count, response size and server time.
func TestPageRequestBudget(t *testing.T) {
	if os.Getenv(envPageBudgetChild) == "" {
		runPageBudgetChild(t)
		return
	}
	path := os.Getenv(envPageBudgetFile)
	if path == "" {
		path = pageBudgetFixture
	}
	raw, err := os.ReadFile(path) //nolint:gosec // test fixture path
	if err != nil {
		t.Fatal(err)
	}
	var fx pageBudgetFile
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	factor := 1.0
	if v, err := strconv.ParseFloat(os.Getenv(envPageBudgetTimeFactor), 64); err == nil && v > 0 {
		factor = v
	}
	base, client := bootBudgetControlPlane(t, fx)

	for _, page := range fx.Pages {
		t.Run(page.Name, func(t *testing.T) {
			if len(page.Requests) == 0 {
				t.Fatal("no recorded requests")
			}
			var bytes, largest int
			var largestTarget string
			// Round 0 is a warmup (sizes and statuses only): boot-time background work and cold
			// caches would otherwise land in the timed median on a busy runner.
			rounds := make([]time.Duration, max(fx.TimeRounds, 1)+1)
			for round := range rounds {
				for _, entry := range page.Requests {
					want, target, ok := strings.Cut(entry, " ")
					if !ok {
						t.Fatalf("bad entry %q", entry)
					}
					// Streams stay open: they count as a request but have no size or duration.
					if want == "SSE" {
						continue
					}
					status, n, took := budgetGet(t, client, base+expandAgo(target, time.Now()))
					rounds[round] += took
					if round > 0 {
						continue
					}
					bytes += n
					if n > largest {
						largest, largestTarget = n, target
					}
					if strconv.Itoa(status) != want {
						t.Errorf("GET %s = %d, fixture recorded %s", target, status, want)
					}
				}
			}
			rounds = rounds[1:]
			slices.Sort(rounds)
			kb := float64(bytes) / 1024
			ms := float64(rounds[len(rounds)/2].Microseconds()) / 1000
			t.Logf("MEASURED %s: requests=%d response_kb=%.1f server_ms=%.1f largest=%s (%d KB)", page.Name, len(page.Requests), kb, ms, largestTarget, largest/1024)
			if len(page.Requests) > page.Budget.Requests {
				t.Errorf("%d requests, budget %d", len(page.Requests), page.Budget.Requests)
			}
			if kb > page.Budget.ResponseKB {
				t.Errorf("%.1f KB of responses, budget %.0f", kb, page.Budget.ResponseKB)
			}
			// The race detector slows the server several times over; counts and sizes still hold.
			if limit := page.Budget.ServerMS * factor; !raceBuild && ms > limit {
				t.Errorf("%.1f ms server time, budget %.0f (%s=%.2f)", ms, limit, envPageBudgetTimeFactor, factor)
			}
		})
	}
}

// runPageBudgetChild re-runs the test with its own data home: Caddy fixes its storage
// path at process start, and booting must never touch the developer's certificates.
func runPageBudgetChild(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run", "^TestPageRequestBudget$", "-test.v", "-test.timeout", "5m") //nolint:gosec // re-runs this test binary
	cmd.Env = append(os.Environ(), envPageBudgetChild+"=1", "HOME="+home, "XDG_DATA_HOME="+home, "XDG_CONFIG_HOME="+home)
	out, err := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, pageBudgetResultTag) || strings.Contains(line, "--- FAIL") {
			if _, msg, ok := strings.Cut(line, "MEASURED "); ok {
				line = "MEASURED " + msg
			}
			t.Log(strings.TrimSpace(line))
		}
	}
	if err != nil {
		t.Fatalf("page budget run failed: %v", err)
	}
}

func budgetGet(t *testing.T, client *http.Client, url string) (int, int, time.Duration) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp.StatusCode, int(n), time.Since(began)
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// bootBudgetControlPlane seeds a temp data dir, runs the control plane on it with Docker
// unreachable and returns its base URL with a signed in client.
func bootBudgetControlPlane(t *testing.T, fx pageBudgetFile) (string, *http.Client) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(dir, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	f := fx.Fleet
	_, err = stressseed.Seed(context.Background(), db, stressseed.Config{
		Apps: f.Apps, Databases: f.Databases, Nodes: f.Nodes, Deploys: f.Deploys,
		EnvsPerApp: f.EnvsPerApp, DomainsPerApp: f.DomainsPerApp, Seed: f.Seed, NodeIDs: stressseed.NodeIDs(f.Nodes),
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}

	addr := freeLoopbackAddr(t)
	password := "page-budget-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	for k, v := range map[string]string{
		"APP_DATA_DIR": dir, "APP_BRAND_FILE": footprintBrandFile, "APP_HTTP_ADDR": addr,
		"APP_INGRESS_HTTP_ADDR": "127.0.0.1:0", "APP_INGRESS_HTTPS_ADDR": "127.0.0.1:0", "APP_AGENT_ADDR": "127.0.0.1:0",
		"APP_ADMIN_USERNAME": "budget", "APP_ADMIN_PASSWORD": password, "DOCKER_HOST": "unix:///nonexistent.sock",
		"APP_AUTO_PLACEMENT": "false", "APP_PUBLIC_IP_DETECT": "off", "APP_API_RATE_LIMIT_READ_RPM": "1000000",
	} {
		t.Setenv(k, v)
	}
	runErr := make(chan error, 1)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	t.Cleanup(stop)
	go func() { runErr <- run(ctx, stop, slog.New(slog.NewTextHandler(io.Discard, nil))) }()

	base := "http://" + addr
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	deadline := time.Now().Add(pageBudgetBootWait)
	for {
		select {
		case err := <-runErr:
			t.Fatalf("control plane exited during boot: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		resp, err := client.Get(base + "/api/v1/brand") //nolint:noctx // bounded by the client timeout
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("control plane not listening: %v", err)
		}
	}
	t.Cleanup(func() {
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		select {
		case err := <-runErr:
			if err != nil {
				t.Logf("control plane stopped: %v", err)
			}
		case <-time.After(60 * time.Second):
			t.Error("control plane did not stop")
		}
	})

	body := `{"username":"budget","password":"` + password + `"}`
	resp, err := client.Post(base+"/api/v1/auth/login", "application/json", strings.NewReader(body)) //nolint:noctx // bounded by the client timeout
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	return base, client
}
