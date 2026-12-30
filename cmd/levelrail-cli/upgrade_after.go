package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Vars so tests can shorten the waits. Apps keep settling after a restart, and
// a status read right after it can still be the one recorded before.
var (
	upgradeAfterInterval  = 3 * time.Second
	upgradeAfterMinSettle = 30 * time.Second
	upgradeAfterLimit     = 2 * time.Minute
)

const (
	afterPass       = "pass"
	afterWarn       = "warn"
	afterFail       = "fail"
	afterNotChecked = "not_checked"

	afterAppsID      = "apps"
	afterAsleepLabel = "Asleep"
)

var afterItemIDs = []string{afterAppsID, "domains", "certificates", "backups"}

// upgradeBaseline is what was true before the upgrade, so older failures are
// not blamed on it. A nil map means that read failed.
type upgradeBaseline struct {
	apps  map[string]apiclient.AppStatusSummary
	items map[string]string
}

type upgradeAfter struct {
	// OK is true only when everything was checked and nothing newly failed.
	OK             bool               `json:"ok"`
	Items          []upgradeAfterItem `json:"items"`
	BrokenApps     []upgradeAfterApp  `json:"broken_apps"`
	AlreadyFailing []string           `json:"already_failing"`
}

type upgradeAfterItem struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Message      string `json:"message"`
	FailedBefore bool   `json:"failed_before,omitempty"`
	// SkippedBefore marks a check the server could not run before the upgrade either.
	SkippedBefore bool `json:"skipped_before,omitempty"`
}

type upgradeAfterApp struct {
	Name    string `json:"name"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Command string `json:"command,omitempty"`
}

func readAppStatuses(ctx context.Context, client *Client) (map[string]apiclient.AppStatusSummary, error) {
	// ref: 1192fd01c1d2
	apps, err := client.ListApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	out := make(map[string]apiclient.AppStatusSummary, len(apps))
	for _, a := range apps {
		if a.Status != nil {
			out[a.Name] = *a.Status
		} else {
			out[a.Name] = apiclient.AppStatusSummary{}
		}
	}
	return out, nil
}

func captureUpgradeBaseline(ctx context.Context, client *Client) upgradeBaseline {
	var base upgradeBaseline
	if apps, err := readAppStatuses(ctx, client); err == nil {
		base.apps = apps
	}
	if smoke, err := client.GetSelfUpgradeSmoke(ctx); err == nil {
		base.items = map[string]string{}
		for _, it := range smoke.Items {
			base.items[it.ID] = it.Status
		}
	}
	return base
}

// checkAfterUpgrade polls until everything that worked before works again, or
// the limit passes.
func checkAfterUpgrade(ctx context.Context, client *Client, base upgradeBaseline, prog string) upgradeAfter {
	start := time.Now()
	for {
		apps, appsErr := readAppStatuses(ctx, client)
		smoke, smokeErr := client.GetSelfUpgradeSmoke(ctx)
		res := compareAfterUpgrade(base, apps, appsErr, smoke, smokeErr, prog)
		elapsed := time.Since(start)
		if (res.OK && elapsed >= upgradeAfterMinSettle) || elapsed >= upgradeAfterLimit {
			return res
		}
		select {
		case <-ctx.Done():
			res.OK = false
			return res
		case <-time.After(upgradeAfterInterval):
		}
	}
}

func compareAfterUpgrade(base upgradeBaseline, apps map[string]apiclient.AppStatusSummary, appsErr error, smoke apiclient.SelfUpgradeSmoke, smokeErr error, prog string) upgradeAfter {
	res := upgradeAfter{OK: true, BrokenApps: []upgradeAfterApp{}, AlreadyFailing: []string{}}
	server := map[string]apiclient.SelfUpgradeSmokeItem{}
	if smokeErr == nil {
		for _, it := range smoke.Items {
			server[it.ID] = it
		}
	}
	for _, id := range afterItemIDs {
		var item upgradeAfterItem
		if id == afterAppsID && base.apps != nil {
			item = compareApps(&res, base.apps, apps, appsErr, prog)
		} else {
			item = compareSmokeItem(base, id, server, smokeErr)
		}
		if (item.Status == afterNotChecked && !item.SkippedBefore) || (item.Status == afterFail && !item.FailedBefore) {
			res.OK = false
		}
		res.Items = append(res.Items, item)
	}
	return res
}

func compareSmokeItem(base upgradeBaseline, id string, server map[string]apiclient.SelfUpgradeSmokeItem, smokeErr error) upgradeAfterItem {
	it, found := server[id]
	out := upgradeAfterItem{ID: id, Status: it.Status, Message: it.Message}
	switch {
	case smokeErr != nil:
		out.Status, out.Message = afterNotChecked, "could not read the check: "+smokeErr.Error()
	case !found:
		out.Status, out.Message = afterNotChecked, "the server did not report this check"
	case it.Status == afterFail:
		if base.items[id] == afterFail {
			out.FailedBefore = true
			out.Message += " (failing before the upgrade too)"
		} else if base.items == nil {
			out.Message += " (state before the upgrade unknown)"
		}
	case it.Status != afterPass && it.Status != afterWarn:
		// The server also skips a check that has nothing to run on.
		out.Status = afterNotChecked
		out.SkippedBefore = base.items[id] != "" && base.items[id] != afterPass && base.items[id] != afterWarn && base.items[id] != afterFail
	}
	return out
}

func compareApps(res *upgradeAfter, before, after map[string]apiclient.AppStatusSummary, readErr error, prog string) upgradeAfterItem {
	item := upgradeAfterItem{ID: afterAppsID, Status: afterPass}
	if readErr != nil {
		item.Status, item.Message = afterNotChecked, "could not read app status: "+readErr.Error()
		return item
	}
	names := make([]string, 0, len(before))
	for name := range before {
		names = append(names, name)
	}
	sort.Strings(names)
	healthy, unknown := 0, 0
	for _, name := range names {
		was := before[name]
		now, listed := after[name]
		switch {
		case was.Variant == "success":
			healthy++
			switch {
			case !listed:
				res.BrokenApps = append(res.BrokenApps, upgradeAfterApp{Name: name, Before: was.Label, After: "no longer listed"})
			case now.Label == "":
				unknown++
			case now.Variant != "success" && now.Label != afterAsleepLabel:
				res.BrokenApps = append(res.BrokenApps, upgradeAfterApp{Name: name, Before: was.Label, After: now.Label, Command: prog + " apps diagnose " + name})
			}
		case was.Variant == "destructive" && now.Variant == "destructive":
			res.AlreadyFailing = append(res.AlreadyFailing, name)
		case was.Label == "":
			unknown++
		}
	}
	switch {
	case len(res.BrokenApps) > 0:
		item.Status = afterFail
		item.Message = fmt.Sprintf("%d of %d app(s) that were healthy before the upgrade are not now", len(res.BrokenApps), healthy)
	case unknown > 0:
		item.Status = afterNotChecked
		item.Message = fmt.Sprintf("status of %d app(s) could not be read", unknown)
	default:
		item.Message = fmt.Sprintf("%d app(s) healthy before the upgrade are still healthy or asleep", healthy)
	}
	return item
}

func printUpgradeAfter(out io.Writer, res upgradeAfter) {
	out = termWriter(out)
	_, _ = fmt.Fprintln(out, "after the upgrade:")
	words := map[string]string{afterPass: "ok", afterWarn: "warn", afterFail: "FAIL", afterNotChecked: "not checked"}
	for _, it := range res.Items {
		_, _ = fmt.Fprintf(out, "  %-13s %-12s %s\n", it.ID, words[it.Status], it.Message)
		if it.ID != afterAppsID {
			continue
		}
		for _, a := range res.BrokenApps {
			_, _ = fmt.Fprintf(out, "    %s: %s (was %s)\n", a.Name, a.After, a.Before)
			if a.Command != "" {
				_, _ = fmt.Fprintf(out, "      run: %s\n", a.Command)
			}
		}
		for _, name := range res.AlreadyFailing {
			_, _ = fmt.Fprintf(out, "    %s: already failing before the upgrade\n", name)
		}
	}
}
