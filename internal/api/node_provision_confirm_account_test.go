package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

func TestConfirmGoneDeletedAccount(t *testing.T) {
	if releasedUncheckedNote != apiclient.NodeProvisionUncheckedNote {
		t.Fatal("the CLI warning keys on the same note")
	}
	rt, db, cookie := tagFixture(t, &tagFake{})
	p := heldRow("g", "hetzner", "", "u1", 5*spendMicros)
	p.AccountID, p.ProviderServerID, p.Status = "acct-gone", "srv-1", store.NodeProvisionStatusReady
	saveUnknown(t, db, p)
	const path = "/api/v1/node-provisions/g/confirm-gone"

	rec := provReq(rt, cookie, t, http.MethodPost, path, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), confirmGoneNeedsCheck) || !spendHeld(getProv(t, db, "g")) {
		t.Fatalf("without the flag the budget stays held: %d %s", rec.Code, rec.Body.String())
	}
	rec = provReq(rt, cookie, t, http.MethodPost, path, `{"force_console_checked":true}`)
	got := getProv(t, db, "g")
	if rec.Code != http.StatusOK || spendHeld(got) || !strings.Contains(rec.Body.String(), releasedUncheckedNote) || !strings.HasPrefix(got.FailureReason, releasedUncheckedNote) {
		t.Fatalf("release: %d %s %+v", rec.Code, rec.Body.String(), got)
	}
	audit, _ := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	for _, e := range audit {
		if e.Action == AuditActionNodeProvisionConfirmGone && strings.Contains(e.Detail, `"outcome":"forced_account_deleted"`) {
			return
		}
	}
	t.Fatal("the release must be audited")
}

func TestConfirmGoneDeletedAccountKeepsCreateInFlight(t *testing.T) {
	rt, db, cookie := tagFixture(t, &tagFake{})
	p := heldRow("c", "hetzner", "", "u1", spendMicros)
	p.AccountID, p.Status = "acct-gone", store.NodeProvisionStatusCreating
	saveUnknown(t, db, p)
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/c/confirm-gone", `{"force_console_checked":true}`)
	if rec.Code != http.StatusConflict || !spendHeld(getProv(t, db, "c")) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestConfirmGoneAbsentProviderAndLiveNode(t *testing.T) {
	const force = `{"force_console_checked":true}`
	rt, db, cookie := tagFixture(t, &tagFake{})
	release := func(id, body string) (int, string) {
		rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/"+id+"/confirm-gone", body)
		return rec.Code, rec.Body.String()
	}
	for id, p := range map[string]store.NodeProvision{"do": unknownRow("do"), "pl": unknownRow("pl"), "el": unknownRow("el")} {
		switch id {
		case "do":
			p.Provider = "digitalocean"
		case "pl":
			p.Provider = "gonecloud"
		case "el":
			p.Elastic = true
		}
		saveUnknown(t, db, p)
	}
	rt.cloudPlugins = removedPluginHost{}
	for _, id := range []string{"do", "pl", "el"} {
		if code, body := release(id, ""); code != http.StatusConflict || !strings.Contains(body, confirmGoneNeedsCheck) || !spendHeld(getProv(t, db, id)) {
			t.Fatalf("%s without the flag: %d %s", id, code, body)
		}
		if code, body := release(id, force); code != http.StatusOK || !strings.Contains(body, releasedUncheckedNote) || spendHeld(getProv(t, db, id)) {
			t.Fatalf("%s: %d %s", id, code, body)
		}
	}

	live := heldRow("live", "hetzner", "", "u1", spendMicros)
	live.AccountID, live.NodeID = "acct-gone", "node-live"
	saveUnknown(t, db, live)
	seen := time.Now()
	if err := db.SaveNode(context.Background(), store.Node{ID: "node-live", Name: "live", Status: store.NodeStatusOffline, CreatedAt: seen, LastSeenAt: &seen}); err != nil {
		t.Fatal(err)
	}
	if code, body := release("live", force); code != http.StatusConflict || !strings.Contains(body, "remove the node") || !spendHeld(getProv(t, db, "live")) {
		t.Fatalf("a recently seen node must block: %d %s", code, body)
	}
}

type removedPluginHost struct{ *fcHost }

func (removedPluginHost) Get(context.Context, string) (plugin.Record, error) {
	return plugin.Record{}, plugin.ErrNotFound
}

func TestConfirmGoneRefusesWhenCredentialCheckFails(t *testing.T) {
	rt, db, cookie := tagFixture(t, &tagFake{})
	rt.nodeProviderSecrets = failingExists{rt.nodeProviderSecrets}
	p := unknownRow("t")
	p.Provider = "digitalocean"
	saveUnknown(t, db, p)
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/t/confirm-gone", `{"force_console_checked":true}`)
	if rec.Code == http.StatusOK || !spendHeld(getProv(t, db, "t")) {
		t.Fatalf("a read error must not release: %d %s", rec.Code, rec.Body.String())
	}
}

type failingExists struct{ NodeProviderSecrets }

func (failingExists) Exists(context.Context, string, string) (bool, error) {
	return false, errors.New("db busy")
}

func (failingExists) Resolve(context.Context, string, string) (string, error) {
	return "", errors.New("db busy")
}

func seenNode(t *testing.T, db *store.DB, name string) {
	t.Helper()
	now := time.Now()
	if err := db.SaveNode(context.Background(), store.Node{ID: "node-" + name, Name: name, Status: store.NodeStatusOnline, CreatedAt: now, LastSeenAt: &now}); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmGoneProviderReleasesRefuseLiveNode(t *testing.T) {
	const path, force = "/api/v1/node-provisions/n/confirm-gone", `{"force_console_checked":true}`
	for name, fake := range map[string]NodeProvisioner{"no tag search": &fakeNodeProvisioner{}, "provider says none": &tagFake{}} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := tagFixture(t, fake)
			p := unknownRow("n")
			p.NodeID = "node-n"
			saveUnknown(t, db, p)
			seenNode(t, db, "n")
			rec := provReq(rt, cookie, t, http.MethodPost, path, force)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "remove the node") || !spendHeld(getProv(t, db, "n")) {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestConfirmGoneAbsentProviderReleasesAnyHeldRow(t *testing.T) {
	rt, db, cookie := tagFixture(t, &tagFake{})
	for id, status := range map[string]string{"rdy": store.NodeProvisionStatusReady, "dst": store.NodeProvisionStatusDestroying, "fld": store.NodeProvisionStatusFailed} {
		p := heldRow(id, "digitalocean", "", "u1", spendMicros)
		p.Status, p.ProviderServerID = status, "srv-"+id
		saveUnknown(t, db, p)
		rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/"+id+"/confirm-gone", `{"force_console_checked":true}`)
		if rec.Code != http.StatusOK || spendHeld(getProv(t, db, id)) {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	// A connected provider keeps the narrow gate.
	saveUnknown(t, db, heldRow("kept", "hetzner", "", "u1", spendMicros))
	rec := provReq(rt, cookie, t, http.MethodPost, "/api/v1/node-provisions/kept/confirm-gone", `{"force_console_checked":true}`)
	if rec.Code != http.StatusConflict || !spendHeld(getProv(t, db, "kept")) {
		t.Fatalf("kept: %d %s", rec.Code, rec.Body.String())
	}
}

func TestConfirmGoneAdoptionRespectsNode(t *testing.T) {
	for name, online := range map[string]bool{"live node refuses": true, "offline node is recorded": false} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := tagFixture(t, &tagFake{refs: []plugin.ServerRef{{ID: "srv-9"}}})
			saveUnknown(t, db, unknownRow("n"))
			wantCode, wantServer, wantNode := http.StatusConflict, "", ""
			if online {
				seenNode(t, db, "n")
			} else {
				wantCode, wantServer, wantNode = http.StatusOK, "srv-9", "node-n"
				if err := db.SaveNode(context.Background(), store.Node{ID: "node-n", Name: "n", Status: store.NodeStatusOffline, CreatedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
			code, body := confirmGone(rt, cookie, t, "n")
			got := getProv(t, db, "n")
			if code != wantCode || got.ProviderServerID != wantServer || got.NodeID != wantNode || !spendHeld(got) {
				t.Fatalf("%d %s row = %+v", code, body, got)
			}
		})
	}
}

func TestConfirmGoneKnowsEveryNotFoundAnswer(t *testing.T) {
	for name, err := range map[string]error{
		"aws":    provision.ErrInstanceNotFound,
		"plugin": &plugin.CloudCallError{Op: "get", Plugin: "x", Code: codes.NotFound},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := tagFixture(t, &fakeNodeProvisioner{getErr: err})
			p := unknownRow("k")
			p.ProviderServerID = "srv-k"
			saveUnknown(t, db, p)
			if code, body := confirmGone(rt, cookie, t, "k"); code != http.StatusOK || spendHeld(getProv(t, db, "k")) {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
}
