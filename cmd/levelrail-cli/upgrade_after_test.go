package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func afterApps(labels map[string]string) map[string]apiclient.AppStatusSummary {
	variants := map[string]string{"Healthy": "success", "Attention needed": "destructive"}
	out := map[string]apiclient.AppStatusSummary{}
	for name, label := range labels {
		out[name] = apiclient.AppStatusSummary{Label: label, Variant: variants[label]}
	}
	return out
}

func afterSmoke(status map[string]string) apiclient.SelfUpgradeSmoke {
	var out apiclient.SelfUpgradeSmoke
	for _, id := range afterItemIDs {
		out.Items = append(out.Items, apiclient.SelfUpgradeSmokeItem{ID: id, Status: status[id], Message: id + " message"})
	}
	return out
}

func TestCompareAfterUpgrade(t *testing.T) {
	allPass := map[string]string{"apps": "pass", "domains": "pass", "certificates": "pass", "backups": "pass"}
	base := upgradeBaseline{
		apps:  afterApps(map[string]string{"web": "Healthy", "nap": "Healthy", "old": "Attention needed"}),
		items: map[string]string{"apps": "fail", "domains": "fail", "certificates": "pass", "backups": "skipped"},
	}
	smoke := afterSmoke(map[string]string{"apps": "fail", "domains": "fail", "certificates": "fail", "backups": "skipped"})
	now := afterApps(map[string]string{"web": "Attention needed", "nap": "Asleep", "old": "Attention needed"})

	res := compareAfterUpgrade(base, now, nil, smoke, nil, "lr")
	if res.OK || len(res.BrokenApps) != 1 || res.BrokenApps[0].Command != "lr apps diagnose web" {
		t.Fatalf("res = %+v", res)
	}
	if len(res.AlreadyFailing) != 1 || res.AlreadyFailing[0] != "old" {
		t.Fatalf("already failing = %v", res.AlreadyFailing)
	}
	if !res.Items[1].FailedBefore || res.Items[2].FailedBefore || res.Items[3].Status != afterNotChecked || !res.Items[3].SkippedBefore {
		t.Fatalf("items = %+v", res.Items)
	}

	// Only older failures left: the upgrade is not blamed for them.
	now = afterApps(map[string]string{"web": "Healthy", "nap": "Healthy", "old": "Attention needed"})
	smoke = afterSmoke(map[string]string{"apps": "fail", "domains": "fail", "certificates": "pass", "backups": "skipped"})
	if res = compareAfterUpgrade(base, now, nil, smoke, nil, "lr"); !res.OK {
		t.Fatalf("older failures blamed on the upgrade: %+v", res)
	}

	res = compareAfterUpgrade(base, nil, io.EOF, afterSmoke(allPass), io.EOF, "lr")
	for _, it := range res.Items {
		if it.Status != afterNotChecked {
			t.Fatalf("unreadable check reported as %q: %+v", it.Status, it)
		}
	}
	if res.OK {
		t.Fatal("unreadable check reported ok")
	}
}

func TestRun_UpgradeApplyNamesWhatBroke(t *testing.T) {
	savedInterval, savedSettle, savedLimit := upgradeAfterInterval, upgradeAfterMinSettle, upgradeAfterLimit
	upgradeAfterInterval, upgradeAfterMinSettle, upgradeAfterLimit = 1, 0, 0
	t.Cleanup(func() {
		upgradeAfterInterval, upgradeAfterMinSettle, upgradeAfterLimit = savedInterval, savedSettle, savedLimit
	})

	started := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		label := "Healthy"
		if started {
			label = "Attention needed"
		}
		switch r.URL.Path {
		case "/api/v1/updates/self-upgrade/plan":
			_ = json.NewEncoder(w).Encode(apiclient.SelfUpgradePlan{CurrentVersion: "v1.0.0", TargetVersion: "v1.1.0", CanApply: true})
		case "/api/v1/updates/self-upgrade":
			started = true
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"status":"started","target_version":"v1.1.0"}`)
		case "/api/v1/updates/self-upgrade/attempts":
			list := apiclient.SelfUpgradeAttempts{}
			if started {
				list.Attempts = []apiclient.SelfUpgradeAttempt{{ID: "su-1", ToVersion: "v1.1.0", Outcome: "succeeded"}}
			}
			_ = json.NewEncoder(w).Encode(list)
		case "/api/v1/apps":
			status := afterApps(map[string]string{"web": label})["web"]
			_ = json.NewEncoder(w).Encode([]apiclient.AppResource{{Name: "web", Status: &status}})
		default:
			http.NotFound(w, r) // the smoke check is unavailable
		}
	}))
	t.Cleanup(srv.Close)

	var out, errOut bytes.Buffer
	code := run("lr", []string{"upgrade", "--apply", "--json", "--api-url", srv.URL}, &out, &errOut, envMap())
	var got upgradeResult
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v: %s %s", err, out.String(), errOut.String())
	}
	if code != exitCheckFailed || got.Outcome != "succeeded" || got.PostUpgrade == nil || got.PostUpgrade.OK {
		t.Fatalf("code=%d got=%+v", code, got)
	}
	if len(got.PostUpgrade.BrokenApps) != 1 || !strings.HasSuffix(got.PostUpgrade.BrokenApps[0].Command, "apps diagnose web") {
		t.Fatalf("broken = %+v", got.PostUpgrade.BrokenApps)
	}
	if got.PostUpgrade.Items[1].Status != afterNotChecked {
		t.Fatalf("items = %+v", got.PostUpgrade.Items)
	}
}
