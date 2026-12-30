package main

import (
	"context"
	"net"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDoctorOnTheManagedVM(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	in := doctorClientInput{Profile: apiclient.LocalProfile, APIURL: "http://levelrail.localhost:" + portOf(t, l.Addr())}
	in.Creds.APIURL = in.APIURL
	old := vmDashboardPort
	t.Cleanup(func() { vmDashboardPort = old })
	vmDashboardPort = func() int { n, _ := strconv.Atoi(portOf(t, l.Addr())); return n }
	tunnel, dev, prod := in, in, in
	tunnel.APIURL = "http://127.0.0.1:1"
	dev.Creds.LocalDevDataDir = "/tmp/dev"
	prod.Profile = "prod"
	if !doctorOnManagedVM(in) || doctorOnManagedVM(tunnel) || doctorOnManagedVM(dev) || doctorOnManagedVM(prod) {
		t.Fatal("wrong VM detection")
	}
	if doctorVMStopped(context.Background(), in, vmEnvMap(nil)) {
		t.Error("listening VM reported as stopped")
	}
	_ = l.Close()
	if !doctorVMStopped(context.Background(), in, vmEnvMap(nil)) {
		t.Error("stopped VM not noticed")
	}
	if apiclient.CheckPinnedCleartext(in.APIURL, vmEnvMap(nil)) != nil {
		t.Error("the local dashboard name is loopback")
	}
	got, hidden := markServerOnlyChecks(systemDoctorResource{Checks: []doctorCheckResource{
		{Code: "firewall", CheckID: "firewall", Status: "fail"},
		{Code: "tokens_hygiene", Status: "warn", Message: "1 tokens expire soon"},
		{Code: "ram", Status: "warn"},
		{Code: "exposure", CheckID: "exposure", Status: "warn"},
		{Code: "exposure_local_web", CheckID: "exposure", Status: "warn"},
		{Code: "exposure_worker1_db", CheckID: "exposure", Status: "warn"},
	}})
	shown := applicableChecks(got)
	if hidden != 3 || len(got.Checks) != 6 || len(shown.Checks) != 3 || !got.OK {
		t.Fatalf("%d %+v", hidden, got)
	}
	if s := summarizeDoctor(got); s.Fail != 0 || s.Warn != 3 {
		t.Fatalf("hidden rows must not count: %+v", s)
	}
}

func portOf(t *testing.T, a net.Addr) string {
	t.Helper()
	_, port, err := net.SplitHostPort(a.String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}
