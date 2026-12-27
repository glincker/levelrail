package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envSelftestImage   = "APP_SELFTEST_IMAGE"
	envSelftestPoll    = "APP_CLI_SELFTEST_POLL_INTERVAL"
	envSelftestTimeout = "APP_CLI_SELFTEST_WAIT_TIMEOUT"

	// selftestDefaultImage is a tiny HTTP server that listens on port 80.
	selftestDefaultImage   = "traefik/whoami"
	selftestImagePort      = 80
	selftestPollDefault    = 2 * time.Second
	selftestTimeoutDefault = 3 * time.Minute
	selftestRequestTimeout = 10 * time.Second
)

// selftestName is unique per run so a selftest never touches an existing resource.
func selftestName() (string, error) {
	// ref: 09a8a84ef9aa
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random name: %w", err)
	}
	return "selftest-" + hex.EncodeToString(b), nil
}

func selftestDeployStep(c cliCall, opts selftestOptions) selftestStep {
	return selftestStep{
		id:  "deploy",
		fix: opts.prog + " doctor",
		run: func(ctx context.Context, r *selftestRun) (string, error) {
			if !opts.yes {
				return "", selftestSkip{reason: "creates a temporary app", fix: opts.prog + " doctor selftest --yes"}
			}
			name, err := selftestName()
			if err != nil {
				return "", err
			}
			image := selftestDefaultImage
			if v, ok := opts.lookupEnv(envSelftestImage); ok && v != "" {
				image = v
			}
			// Registered first: a create that times out may still have happened.
			r.cleanup("delete-app", opts.prog+" apps delete "+name, func(ctx context.Context) error {
				if err := c.client.DeleteApp(ctx, name); err != nil && !isNotFound(err) {
					return fmt.Errorf("delete %s: %w", name, err)
				}
				return nil
			})
			if _, err := c.client.CreateApp(ctx, apiclient.AppResource{Name: name, Image: image, Port: selftestImagePort}); err != nil {
				return "", fmt.Errorf("create %s: %w", name, err)
			}
			if err := waitSelftestApp(ctx, c.client, name, opts.lookupEnv); err != nil {
				return "", err
			}
			return requestSelftestApp(ctx, c.client, name, opts.prog)
		},
	}
}

func waitSelftestApp(ctx context.Context, client *apiclient.Client, name string, lookupEnv func(string) (string, bool)) error {
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(lookupEnv, envSelftestTimeout, selftestTimeoutDefault))
	defer cancel()
	tick := time.NewTicker(envDurationOr(lookupEnv, envSelftestPoll, selftestPollDefault))
	defer tick.Stop()
	for {
		st, err := client.GetAppStatus(ctx, name)
		if err != nil {
			return fmt.Errorf("status of %s: %w", name, err)
		}
		switch st.Outcome {
		case apiclient.DeployOutcomeHealthy:
			return nil
		case "", apiclient.DeployOutcomeInProgress:
		default:
			return fmt.Errorf("deploy ended %s: %s", st.Outcome, st.OutcomeReason)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("deploy of %s did not finish: %w", name, ctx.Err())
		case <-tick.C:
		}
	}
}

// requestSelftestApp passes when any published address answers below 500.
func requestSelftestApp(ctx context.Context, client *apiclient.Client, name, prog string) (string, error) {
	urls, err := client.GetAppURLs(ctx, name)
	if err != nil {
		return "", fmt.Errorf("addresses of %s: %w", name, err)
	}
	hc := &http.Client{Timeout: selftestRequestTimeout}
	var failures []string
	for _, a := range urls.Addresses {
		if a.URL == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		resp, err := hc.Do(req)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode < http.StatusInternalServerError {
			return fmt.Sprintf("%s answered %d", a.URL, resp.StatusCode), nil
		}
		failures = append(failures, fmt.Sprintf("%s answered %d", a.URL, resp.StatusCode))
	}
	if len(failures) == 0 {
		return "", selftestSkip{reason: "deploy healthy, but the app has no URL to request", fix: prog + " doctor reachability"}
	}
	return "", errors.New(strings.Join(failures, "; "))
}
