package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestInventoryNeedsThePinnedCertificateAndMatchesServers(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!lr=s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/interfaces") {
			_, _ = fmt.Fprint(w, `{"data":[{"inet":"192.168.1.9/24"}]}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"type":"node","node":"pve","status":"online"},
			{"type":"qemu","vmid":100,"name":"Web","node":"pve","status":"running"},
			{"type":"lxc","vmid":101,"name":"ct","node":"pve","status":"running"},
			{"type":"qemu","vmid":900,"name":"tpl","node":"pve","status":"stopped","template":1}]}`)
	}))
	defer srv.Close()
	cfg := Config{URL: srv.URL, TokenID: "root@pam!lr", Secret: "s3cret"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	var untrusted *tlspin.UntrustedError
	if _, err := New(cfg, time.Second*5).Resources(context.Background()); !errors.As(err, &untrusted) {
		t.Fatalf("want an untrusted certificate, got %v", err)
	}
	cfg.Fingerprint = untrusted.Fingerprint
	inv, err := New(cfg, time.Second*5).Inventory(context.Background(),
		[]Server{{ID: "a", Name: "web"}, {ID: "b", Name: "other", Address: "192.168.1.9:8443"}}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Guests) != 2 || inv.Guests[0].ServerID != "a" || inv.Guests[1].ServerID != "b" || len(inv.Nodes) != 1 {
		t.Fatalf("inventory = %+v", inv)
	}
}
