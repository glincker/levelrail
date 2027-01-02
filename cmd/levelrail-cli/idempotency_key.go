package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Environment variables that bound the client retry of 429, 502, 503 and 504.
const (
	envRetryMax     = "LEVELRAIL_RETRY_MAX"      // retries after the first attempt, 0 disables
	envRetryMaxWait = "LEVELRAIL_RETRY_MAX_WAIT" // total wait budget, seconds or a Go duration
	defaultRetryMax = 3
	defaultMaxWait  = 60 * time.Second
	retryBaseDelay  = time.Second
)

// retryPolicyFromEnv reads the retry bounds, falling back to defaults on unset or malformed values.
func retryPolicyFromEnv(lookup func(string) (string, bool)) apiclient.RetryPolicy {
	p := apiclient.RetryPolicy{MaxRetries: defaultRetryMax, MaxWait: defaultMaxWait, BaseDelay: retryBaseDelay}
	if v, ok := lookup(envRetryMax); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			p.MaxRetries = n
		}
	}
	if v, ok := lookup(envRetryMaxWait); ok {
		v = strings.TrimSpace(v)
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			p.MaxWait = d
		} else if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			p.MaxWait = time.Duration(n) * time.Second
		}
	}
	return p
}

// requestDigest is a key part that follows every field of a request body. Secret
// values are left out, only their names count, so the key never carries them.
func requestDigest(body any) string {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Sprintf("%#v", body)
	}
	return string(b)
}

func secretNames(secrets map[string]string) []string {
	return slices.Sorted(maps.Keys(secrets))
}

// ciRunVars name the run id of each CI, in the order they are tried.
var ciRunVars = []struct{ env, attemptEnv, prefix string }{
	{"GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "gh:"},
	// A retried job keeps the run id, so its own id tells the retry apart.
	{"CI_PIPELINE_ID", "CI_JOB_ID", "ci:"},
	{"CIRCLE_WORKFLOW_ID", "CIRCLE_BUILD_NUM", "circle:"},
	{"BUILDKITE_BUILD_ID", "BUILDKITE_JOB_ID", "buildkite:"},
	{"BUILD_TAG", "", "jenkins:"},
}

// idempotencyKey derives a stable Idempotency-Key from op, the parts, and the CI run (the first
// of ciRunVars set). Outside CI it is empty, so a deliberate repeat of a command always runs.
func idempotencyKey(lookup func(string) (string, bool), op string, parts ...string) string {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	run := ""
	for _, v := range ciRunVars {
		if id := get(v.env); id != "" {
			run = v.prefix + id
			if v.attemptEnv != "" {
				run += ":" + get(v.attemptEnv)
			}
			break
		}
	}
	if run == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(op + "\x00" + strings.Join(parts, "\x00") + "\x00" + run))
	return "lr-" + hex.EncodeToString(sum[:16])
}
