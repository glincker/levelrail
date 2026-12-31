package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

// alertUpdateFields maps a flag to its wire field; flags with a shape of their own are handled separately.
var alertUpdateFields = []string{
	"name", "kind", "metric", "comparator", "threshold", "for-duration", "restart-count-threshold",
	"restart-window", "scheduled-task-id", "backup-resource-kind", "backup-database-name", "backup-volume-name",
	"channel-id", "notify-url", "notify-kind", "severity", "consecutive-failures", "flap-threshold",
	"flap-window", "escalate-channel-id", "escalate-after", "runbook", "action",
}

// alertUpdateBody builds the partial body from the supplied flags only, so omitted settings stay as stored.
func alertUpdateBody(fs *flag.FlagSet, appName string, noise *alertNoiseFlags, slo *sloFlags) (map[string]any, error) {
	// ref: 9f125bca40ff
	set := map[string]*flag.Flag{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = f })
	body := map[string]any{}
	for _, name := range alertUpdateFields {
		f, ok := set[name]
		if !ok {
			continue
		}
		getter, ok := f.Value.(flag.Getter)
		if !ok {
			return nil, fmt.Errorf("flag --%s has no value", name)
		}
		body[strings.ReplaceAll(name, "-", "_")] = getter.Get()
	}
	if f, ok := set["disabled"]; ok {
		body["enabled"] = f.Value.String() != "true"
	}
	// An empty --database moves the rule back to the app.
	if f, ok := set["database"]; ok {
		body["resource_id"] = databaseRuleResourceID(f.Value.String())
	}
	// A volume belongs to the app in the URL, the same as on create.
	if _, ok := set["backup-volume-name"]; ok {
		body["backup_service_name"] = appName
	}
	if _, ok := set["label"]; ok {
		labels, err := labelMap(noise.labels)
		if err != nil {
			return nil, err
		}
		body["labels"] = labels
	}
	cfg := map[string]any{}
	if _, ok := set["slo"]; ok {
		cfg["target"] = slo.target
	}
	if _, ok := set["slo-latency-ms"]; ok {
		full := slo.config()
		cfg["objective"], cfg["latency_ms"] = full.Objective, full.LatencyMs
	}
	if len(cfg) > 0 {
		body["slo"] = cfg
	}
	return body, nil
}

func runAppsAlertsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts update", "print the updated rule as JSON to stdout and nothing else", stderr)
	fs.String("name", "", "display name for the rule")
	fs.String("kind", "", "rule kind, see \"apps alerts create\"")
	fs.String("metric", "", "metric name (threshold rules)")
	fs.String("comparator", "", "one of >, <, >=, <= (threshold rules)")
	fs.Float64("threshold", 0, "threshold value")
	fs.String("for-duration", "", "how long the condition must hold before firing, e.g. \"2m\"")
	fs.Int("restart-count-threshold", 0, "restart or consecutive-failure count that triggers firing")
	fs.String("restart-window", "", "time window restarts are counted in, e.g. \"5m\"")
	fs.String("scheduled-task-id", "", "which of this app's scheduled tasks to watch")
	registerBackupMissingFlags(fs)
	fs.String("database", "", databaseRuleFlagUsage+", empty to watch the app again")
	fs.String("channel-id", "", "notification channel id or name, empty to detach (see \"channels list\")")
	fs.String("notify-url", "", "legacy alternative to --channel-id: a raw webhook URL/destination")
	fs.String("notify-kind", "", "legacy alternative to --channel-id, see \"apps alerts create\"")
	fs.Bool("disabled", false, "disable the rule, or enable it with --disabled=false")
	noise := registerAlertNoiseFlags(fs)
	slo := registerSLOFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsUpdateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, argsOK := requireArgs(fs, stderr, prog, "apps alerts update", "an app name and a rule id", 2)
	if !argsOK {
		return exitUsage
	}
	appName, id := rest[0], rest[1]

	body, err := alertUpdateBody(fs, appName, noise, slo)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if len(body) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("nothing to update: pass at least one setting flag"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	updated, err := client.PatchAlertRule(context.Background(), appName, id, body)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update alert rule %q for app %q: %w", id, appName, err))
	}

	return writeResult(stdout, stderr, of, updated, func() {
		_, _ = fmt.Fprintf(stdout, "alert rule %q (id %s, kind %s) updated for app %q\n", updated.Name, updated.ID, updated.Kind, appName)
	})
}
