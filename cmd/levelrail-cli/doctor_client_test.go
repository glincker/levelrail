package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

var updateDoctorGolden = flag.Bool("update-doctor-golden", false, "rewrite the doctor client golden files")

const doctorTestToken = "lrt_SECRETTOKENVALUE123"

type fakeAPI struct {
	status  int
	version string
	date    string
	delay   time.Duration
	pin     apiclient.InstanceInfo
}

func (f *fakeAPI) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(f.delay)
		if f.date != "" {
			w.Header().Set("Date", f.date)
		}
		if r.URL.Path == "/api/v1/instance" {
			_ = json.NewEncoder(w).Encode(f.pin)
			return
		}
		if f.status != http.StatusOK {
			w.WriteHeader(f.status)
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.UpdatesResource{CurrentVersion: f.version})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func doctorTestDeps(srv *httptest.Server, env map[string]string) (doctorClientDeps, *[]string) {
	var recorded []string
	var cfg *tls.Config
	if srv != nil {
		pool := x509.NewCertPool()
		pool.AddCert(srv.Certificate())
		cfg = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return doctorClientDeps{
		LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		Now:       time.Now,
		LookupIPAddr: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("203.0.113.7")}}, nil
		},
		TLSConfig:     cfg,
		RecordVersion: func(u, v string) { recorded = append(recorded, u+"="+v) },
		CLIVersion:    "1.5.16",
	}, &recorded
}

func doctorTestInput(url string) doctorClientInput {
	return doctorClientInput{Prog: "lrail", Profile: "default", APIURL: url, Token: doctorTestToken,
		Creds: credentials{Token: doctorTestToken}}
}

func checkByID(t *testing.T, rep doctorClientReport, id string) doctorClientCheck {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no check %q in %+v", id, rep.Checks)
	return doctorClientCheck{}
}

func TestDoctorClient_FakeServer(t *testing.T) {
	prev := cliProg
	cliProg = "levelrail-cli-test"
	t.Cleanup(func() { cliProg = prev })
	ctx := context.Background()

	t.Run("all ok", func(t *testing.T) {
		srv := (&fakeAPI{status: 200, version: "1.5.16"}).serve(t)
		deps, rec := doctorTestDeps(srv, nil)
		rep := runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps)
		if !rep.OK {
			t.Fatalf("want ok, got %+v", rep.Checks)
		}
		for _, id := range []string{"profile", "tls", "api", "version", "clock"} {
			if c := checkByID(t, rep, id); c.Status != doctorOK {
				t.Errorf("%s = %s (%s)", id, c.Status, c.Message)
			}
		}
		if got := checkByID(t, rep, "dns").Status; got != doctorSkipped {
			t.Errorf("dns on an IP URL = %s, want skipped", got)
		}
		if len(*rec) != 1 || (*rec)[0] != srv.URL+"=1.5.16" {
			t.Errorf("recorded = %v", *rec)
		}
	})

	for _, tc := range []struct {
		name   string
		status int
		want   doctorStatus
		in     string
	}{
		{"401", 401, doctorFail, "expired, revoked or missing"},
		{"403", 403, doctorWarn, "ability"},
		{"404", 404, doctorFail, "base URL is wrong"},
		{"500", 500, doctorFail, "not your login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := (&fakeAPI{status: tc.status}).serve(t)
			deps, _ := doctorTestDeps(srv, nil)
			rep := runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps)
			c := checkByID(t, rep, "api")
			if c.Status != tc.want || !strings.Contains(c.Why, tc.in) || len(c.Next) == 0 {
				t.Errorf("api = %+v", c)
			}
		})
	}

	t.Run("slow server times out", func(t *testing.T) {
		srv := (&fakeAPI{status: 200, delay: 400 * time.Millisecond}).serve(t)
		deps, _ := doctorTestDeps(srv, map[string]string{envDoctorAPITimeout: "100ms"})
		c := checkByID(t, runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps), "api")
		if c.Status != doctorFail || !strings.Contains(c.Why, "timeout") {
			t.Errorf("api = %+v", c)
		}
	})

	t.Run("slow answer warns", func(t *testing.T) {
		srv := (&fakeAPI{status: 200, version: "1.5.16", delay: 30 * time.Millisecond}).serve(t)
		deps, _ := doctorTestDeps(srv, map[string]string{envDoctorSlowLatency: "5ms"})
		if c := checkByID(t, runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps), "api"); c.Status != doctorWarn {
			t.Errorf("api = %+v", c)
		}
	})

	t.Run("connection refused", func(t *testing.T) {
		srv := (&fakeAPI{status: 200}).serve(t)
		url := srv.URL
		srv.Close()
		deps, _ := doctorTestDeps(srv, nil)
		rep := runDoctorClientChecks(ctx, doctorTestInput(url), deps)
		if c := checkByID(t, rep, "tls"); c.Status != doctorFail || !strings.Contains(c.Why, "refused") {
			t.Errorf("tls = %+v", c)
		}
		if c := checkByID(t, rep, "api"); c.Status != doctorFail || rep.OK {
			t.Errorf("api = %+v ok=%v", c, rep.OK)
		}
	})

	t.Run("tls not trusted", func(t *testing.T) {
		srv := (&fakeAPI{status: 200}).serve(t)
		deps, _ := doctorTestDeps(nil, nil)
		rep := runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps)
		if c := checkByID(t, rep, "tls"); c.Status != doctorFail || !strings.Contains(c.Why, "not trusted") {
			t.Errorf("tls = %+v", c)
		}
		if c := checkByID(t, rep, "api"); c.Status != doctorFail || !strings.Contains(c.Why, "not trusted") {
			t.Errorf("api = %+v", c)
		}
	})

	t.Run("pin mismatch never sends the token", func(t *testing.T) {
		f := &fakeAPI{status: 200, pin: apiclient.InstanceInfo{InstanceID: "other-instance-id", Fingerprint: "bb", Name: "other"}}
		srv := f.serve(t)
		in := doctorTestInput(srv.URL)
		in.Creds.InstanceID, in.Creds.Fingerprint, in.Creds.ServerName = "pinned-instance-id", "aa", "prod"
		deps, _ := doctorTestDeps(srv, nil)
		rep := runDoctorClientChecks(ctx, in, deps)
		if c := checkByID(t, rep, "tls"); c.Status != doctorFail || !strings.Contains(c.Message, "different server") {
			t.Errorf("tls = %+v", c)
		}
		if c := checkByID(t, rep, "api"); c.Status != doctorSkipped {
			t.Errorf("api = %+v", c)
		}
	})

	t.Run("pin match", func(t *testing.T) {
		f := &fakeAPI{status: 200, version: "1.5.16", pin: apiclient.InstanceInfo{InstanceID: "pinned-instance-id", Fingerprint: "aa"}}
		srv := f.serve(t)
		in := doctorTestInput(srv.URL)
		in.Creds.InstanceID, in.Creds.Fingerprint = "pinned-instance-id", "aa"
		deps, _ := doctorTestDeps(srv, nil)
		c := checkByID(t, runDoctorClientChecks(ctx, in, deps), "tls")
		if c.Status != doctorOK || !strings.Contains(c.Detail, "matches the pinned server") {
			t.Errorf("tls = %+v", c)
		}
	})

	t.Run("clock skew", func(t *testing.T) {
		old := time.Now().Add(-10 * time.Minute).UTC().Format(http.TimeFormat)
		srv := (&fakeAPI{status: 200, version: "1.5.16", date: old}).serve(t)
		deps, _ := doctorTestDeps(srv, nil)
		c := checkByID(t, runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps), "clock")
		if c.Status != doctorWarn || !strings.Contains(c.Message, "ahead of") {
			t.Errorf("clock = %+v", c)
		}
	})

	t.Run("version skew warns and is recorded", func(t *testing.T) {
		srv := (&fakeAPI{status: 200, version: "1.6.2"}).serve(t)
		deps, rec := doctorTestDeps(srv, nil)
		c := checkByID(t, runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps), "version")
		if c.Status != doctorWarn || len(c.Next) == 0 || len(*rec) != 1 {
			t.Errorf("version = %+v rec=%v", c, *rec)
		}
	})

	t.Run("proxy env", func(t *testing.T) {
		look := func(m map[string]string) func(string) (string, bool) {
			return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
		}
		env := map[string]string{"HTTPS_PROXY": "http://user:" + "pw@proxy.corp:3128"}
		u, _ := doctorProxyFor(look(env), "https", "deploy.example.com", "443")
		if u == nil || u.Host != "proxy.corp:3128" || u.User != nil {
			t.Fatalf("proxy = %v", u)
		}
		env["NO_PROXY"] = ".example.com"
		if u, why := doctorProxyFor(look(env), "https", "deploy.example.com", "443"); u != nil || !strings.Contains(why, "NO_PROXY") {
			t.Errorf("no_proxy: %v %q", u, why)
		}
		if u, _ := doctorProxyFor(look(env), "https", "127.0.0.1", "443"); u != nil {
			t.Errorf("loopback used the proxy")
		}
		srv := (&fakeAPI{status: 200}).serve(t)
		deps, _ := doctorTestDeps(srv, map[string]string{"HTTPS_PROXY": "http://proxy.corp:3128"})
		if c := checkByID(t, runDoctorClientChecks(ctx, doctorTestInput(srv.URL), deps), "proxy"); c.Status != doctorOK {
			t.Errorf("loopback server proxy = %+v", c)
		}
		pr := &doctorClientRun{proxy: u}
		pr.proxy, _ = doctorProxyFor(look(map[string]string{"HTTPS_PROXY": "proxy.corp:3128"}), "https", "deploy.example.com", "443")
		if c := pr.checkProxy(); c.Status != doctorWarn || !strings.Contains(c.Message, "proxy.corp:3128") || strings.Contains(c.Message, "pw") {
			t.Errorf("proxy check = %+v", c)
		}
	})

	t.Run("dns failure", func(t *testing.T) {
		deps, _ := doctorTestDeps(nil, nil)
		deps.LookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) {
			return nil, &net.DNSError{Err: "no such host", Name: "bogus.invalid", IsNotFound: true}
		}
		in := doctorTestInput("https://bogus.invalid")
		deps.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		c := checkByID(t, runDoctorClientChecks(ctx, in, deps), "dns")
		if c.Status != doctorFail || !strings.Contains(c.Message, "no such host") {
			t.Errorf("dns = %+v", c)
		}
		deps.LookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) { return nil, context.DeadlineExceeded }
		if c := checkByID(t, runDoctorClientChecks(ctx, in, deps), "dns"); !strings.Contains(c.Message, "timed out") {
			t.Errorf("dns timeout = %+v", c)
		}
		deps.LookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("10.1.2.3")}}, nil
		}
		if c := checkByID(t, runDoctorClientChecks(ctx, in, deps), "dns"); c.Status != doctorWarn {
			t.Errorf("private dns = %+v", c)
		}
	})

	t.Run("no credentials", func(t *testing.T) {
		srv := (&fakeAPI{status: 200}).serve(t)
		in := doctorTestInput(srv.URL)
		in.Token, in.Creds = "", credentials{}
		deps, _ := doctorTestDeps(srv, nil)
		rep := runDoctorClientChecks(ctx, in, deps)
		if c := checkByID(t, rep, "profile"); c.Status != doctorWarn || len(c.Next) == 0 {
			t.Errorf("profile = %+v", c)
		}
		if c := checkByID(t, rep, "api"); c.Status != doctorSkipped {
			t.Errorf("api = %+v", c)
		}
		if !rep.OK {
			t.Error("missing credentials alone must not fail the run")
		}
	})

	t.Run("expired token", func(t *testing.T) {
		srv := (&fakeAPI{status: 200}).serve(t)
		in := doctorTestInput(srv.URL)
		in.Creds.TokenExpiresAt = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		deps, _ := doctorTestDeps(srv, nil)
		if c := checkByID(t, runDoctorClientChecks(ctx, in, deps), "profile"); c.Status != doctorFail {
			t.Errorf("profile = %+v", c)
		}
	})
}

func TestDoctorClient_NoSecretInOutput(t *testing.T) {
	srv := (&fakeAPI{status: 401}).serve(t)
	in := doctorTestInput(srv.URL)
	in.Creds.TrustedDevice = "device-cookie-SECRET"
	deps, _ := doctorTestDeps(srv, map[string]string{"HTTPS_PROXY": "http://u:" + "proxy-SECRET@proxy.corp:3128"})
	rep := runDoctorClientChecks(context.Background(), in, deps)
	var human bytes.Buffer
	printDoctorClientHuman(&human, clistyle.New(clistyle.ModeTrueColor, false), rep)
	js, _ := json.Marshal(rep)
	for _, out := range []string{human.String(), string(js)} {
		for _, secret := range []string{doctorTestToken, "device-cookie-SECRET", "proxy-SECRET", "Bearer"} {
			if strings.Contains(out, secret) {
				t.Errorf("output leaks %q: %s", secret, out)
			}
		}
	}
}

func goldenReport() doctorClientReport {
	return doctorClientReport{Profile: "default", Server: "https://deploy.example.com", Checks: []doctorClientCheck{
		{ID: "profile", Name: "Profile", Status: doctorOK, Message: `profile "default", https://deploy.example.com, signed in, token expires in 29 days`},
		{ID: "dns", Name: "DNS", Status: doctorWarn, Message: "deploy.example.com resolves to 1 address(es)", Detail: "10.1.2.3",
			Why: "the name resolves to a private address, it only works on that network or over its VPN", Next: []string{"connect to the VPN or network the server is on, or use its public name"}},
		{ID: "tls", Name: "TLS", Status: doctorFail, Message: "TLS handshake failed",
			Why: "the certificate is not trusted (self-signed or unknown issuer)", Next: []string{"fix the certificate on the server, then run lrail doctor"}},
		{ID: "api", Name: "Server API", Status: doctorSkipped, Message: "not sending the token to a server that does not match its pin"},
		{ID: "proxy", Name: "Proxy", Status: doctorOK, Message: "no proxy applies to this server"},
		{ID: "version", Name: "Version", Status: doctorSkipped, Message: "the server version is only read by a successful authenticated call"},
		{ID: "clock", Name: "Clock", Status: doctorOK, Message: "this machine's clock agrees with the server", Detail: "compared with the server's Date header"},
	}}
}

func TestDoctorClient_Golden(t *testing.T) {
	rep := goldenReport()
	js, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{"doctor_client.json.golden": append(js, '\n')}
	for name, mode := range map[string]clistyle.Mode{"none": clistyle.ModeNone, "16": clistyle.Mode16, "truecolor": clistyle.ModeTrueColor} {
		var b bytes.Buffer
		printDoctorClientHuman(&b, clistyle.New(mode, false), rep)
		cases["doctor_client_"+name+".golden"] = b.Bytes()
	}
	for name, got := range cases {
		path := filepath.Join("testdata", name)
		if *updateDoctorGolden {
			if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // test fixture
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path) //nolint:gosec // test fixture
		if err != nil {
			t.Fatalf("%v (run with -update-doctor-golden)", err)
		}
		if !bytes.Equal(want, got) {
			t.Errorf("%s differs:\n%s", name, got)
		}
	}
}
