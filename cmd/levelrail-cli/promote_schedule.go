package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsPromoteIfHealthy schedules a promotion that is canceled if the source turns unhealthy.
func runAppsPromoteIfHealthy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1f1dd2297931
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "apps promote-if-healthy", "print the scheduled promotion as JSON to stdout and nothing else", stderr)
	var req apiclient.ConditionalPromoteRequest
	var at string
	var healthy time.Duration
	fs.StringVar(&req.To, "to", "", "environment id to promote into, or next")
	fs.StringVar(&req.Target, "target", "", "app to promote into when the environment has more than one")
	fs.StringVar(&at, "at", "", `when to promote, RFC 3339 or a duration like "in 2h"`)
	fs.DurationVar(&healthy, "healthy", time.Hour, "how long the source must have been healthy at that time")
	fs.BoolVar(&req.IncludeEnv, "include-env", false, "also apply added and removed plain env keys")
	fs.BoolVar(&req.Confirm, "confirm", false, "confirm a protected environment")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps promote-if-healthy <app> --to ENV --at TIME [--healthy 1h] [--target APP] [--include-env] [--confirm] [--json]\n", prog)
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, stderr, singleArgCmd{prog, "apps promote-if-healthy", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if req.To == "" || at == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--to and --at are required"))
	}
	runAt, err := promoteRunAt(at, "")
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	req.RunAt, req.HealthyMinutes = runAt, int(healthy/time.Minute)
	res, err := client.SchedulePromotionIfHealthy(context.Background(), name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("schedule promotion of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res.Scheduled, func() {
		if sd := res.Scheduled; sd != nil {
			_, _ = fmt.Fprintf(stdout, "scheduled %s on %s at %s, canceled if %s turns unhealthy (id %s)\n",
				describeScheduledDeploy(*sd), sd.ServiceName, sd.RunAt.Local().Format(time.RFC3339), name, sd.ID)
		}
	})
}
