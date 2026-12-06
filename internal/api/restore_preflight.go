package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	restorePreflightBodyLimit     = 32 << 10
	restorePreflightResponseLimit = 8 << 20
	restorePreflightTimeoutEnv    = "APP_RESTORE_PREFLIGHT_TIMEOUT"
	restorePreflightObjectsEnv    = "APP_RESTORE_PREFLIGHT_MAX_OBJECTS"
	restorePreflightSnapshotsEnv  = "APP_RESTORE_PREFLIGHT_MAX_SNAPSHOTS"
)

type restorePreflightRequest struct {
	SetupToken      string `json:"setup_token"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	PathStyle       bool   `json:"path_style"`
	Identity        string `json:"identity"`
}

type restorePreflightResponse struct {
	cpbackup.PreflightResult
	// Command restores the newest snapshot offline; it holds placeholders, never credentials.
	Command string `json:"command,omitempty"`
}

func restorePreflightTimeout() time.Duration {
	// ref: 931f2165cb5f
	if d, err := time.ParseDuration(os.Getenv(restorePreflightTimeoutEnv)); err == nil && d > 0 {
		return d
	}
	return 30 * time.Second
}

func restorePreflightLimit(name string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return fallback
}

type cappedTransport struct{ next http.RoundTripper }

// RoundTrip bounds every response so a hostile endpoint cannot exhaust memory.
func (t cappedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, restorePreflightResponseLimit), resp.Body}
	return resp, nil
}

// restorePreflightClient reaches a private object store but never loopback, link-local or metadata addresses.
func restorePreflightClient() *http.Client {
	c := netguard.NewClientPrivateNetworks()
	c.Transport = cappedTransport{next: c.Transport}
	return c
}

// restorePreflightAllowed refuses forever once any account exists.
func (rt *Router) restorePreflightAllowed(w http.ResponseWriter, r *http.Request) bool {
	n, err := rt.auth.CountUsers(r.Context())
	if err != nil {
		rt.internalError(w, "api: restore preflight: count users failed", err)
		return false
	}
	if n > 0 {
		writeError(w, http.StatusForbidden, "restore preflight is only available before the first admin exists")
		return false
	}
	return true
}

// handleRestorePreflight handles POST /api/v1/setup/restore-preflight. Secrets
// in the body live for this request only: never stored, logged or echoed.
func (rt *Router) handleRestorePreflight(w http.ResponseWriter, r *http.Request) {
	if !rt.restorePreflightAllowed(w, r) || rt.refuseInsecureLogin(w, r) {
		return
	}
	guessKey := clientIP(r)
	if allowed, retry := rt.setupTokenGuess.allow(guessKey); !allowed {
		writeRateLimited(w, retry)
		return
	}
	req, ok := decodeJSON[restorePreflightRequest](w, r, restorePreflightBodyLimit, decodeStrict())
	if !ok {
		return
	}
	valid, err := rt.setupTokenValid(req.SetupToken)
	if err != nil {
		rt.internalError(w, "api: restore preflight: read setup token failed", err)
		return
	}
	if !valid {
		rt.setupTokenGuess.recordFailure(guessKey)
		writeError(w, http.StatusForbidden, "a valid setup token is required; print it on the server with the setup-token subcommand")
		return
	}
	if req.Bucket == "" || req.AccessKeyID == "" || req.SecretAccessKey == "" || req.Identity == "" {
		writeError(w, http.StatusBadRequest, "bucket, access_key_id, secret_access_key and identity are required")
		return
	}
	if !shellSafe(req.Bucket) || !shellSafe(req.Endpoint) || !shellSafe(req.Region) {
		writeError(w, http.StatusBadRequest, "bucket, endpoint and region must not contain spaces, quotes or control characters")
		return
	}
	ids, err := cpbackup.ParseIdentityText(req.Identity)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.restorePreflightBusy.CompareAndSwap(false, true) {
		writeRateLimited(w, time.Second)
		return
	}
	defer rt.restorePreflightBusy.Store(false)

	pathStyle := req.PathStyle || req.Endpoint != ""
	httpClient := rt.restorePreflightHTTP
	if httpClient == nil {
		httpClient = restorePreflightClient()
	}
	client, err := objectstore.New(objectstore.Config{
		Endpoint: req.Endpoint, Region: req.Region, Bucket: req.Bucket,
		AccessKeyID: req.AccessKeyID, SecretAccessKey: req.SecretAccessKey,
		PathStyle: pathStyle, MaxAttempts: 2, HTTPClient: httpClient,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "the endpoint must be an http or https URL without embedded credentials")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), restorePreflightTimeout())
	defer cancel()
	res, err := cpbackup.Preflight(ctx, client, cpbackup.PreflightOptions{
		Prefix: req.Prefix, Identities: ids, Now: time.Now(),
		MaxObjects:   restorePreflightLimit(restorePreflightObjectsEnv, 10000),
		MaxSnapshots: restorePreflightLimit(restorePreflightSnapshotsEnv, 25),
	})
	if err != nil {
		// The underlying error may quote the server's reply, so only a fixed reason leaves this handler.
		reason := restorePreflightReason(err)
		rt.logger.Warn("api: restore preflight failed", slog.String("reason", reason))
		writeError(w, http.StatusBadGateway, reason)
		return
	}
	// An admin may have registered while the bucket was being read.
	if !rt.restorePreflightAllowed(w, r) {
		return
	}
	out := restorePreflightResponse{PreflightResult: res}
	if len(res.Snapshots) > 0 {
		out.Command = rt.restoreCommand(req, res.Snapshots[0].Key, pathStyle)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func restorePreflightReason(err error) string {
	var apiErr interface{ ErrorCode() string }
	switch {
	case errors.Is(err, netguard.ErrBlockedAddress):
		return "the endpoint resolves to a loopback, link-local or metadata address, which is refused"
	case errors.Is(err, context.DeadlineExceeded):
		return "the object store did not answer in time"
	case errors.As(err, &apiErr):
		switch apiErr.ErrorCode() {
		case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch":
			return "the object store refused the credentials"
		case "NoSuchBucket":
			return "the bucket does not exist"
		}
	}
	return "the bucket could not be listed: check the endpoint, region, bucket and path style"
}

func shellSafe(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == '\'' || r == '"' || r == '\\' || r == 0x7f })
}

func (rt *Router) restoreCommand(req restorePreflightRequest, key string, pathStyle bool) string {
	bin := rt.brand.BinaryName
	args := []string{
		"sudo --preserve-env=AWS_ACCESS_KEY_ID,AWS_SECRET_ACCESS_KEY env", "APP_DATA_DIR=" + shellQuote(rt.dataDir), bin, "restore",
		"--from", shellQuote("s3://" + req.Bucket + "/" + key),
		"--identity", "/path/to/identity.txt",
	}
	if req.Endpoint != "" {
		args = append(args, "--endpoint", shellQuote(req.Endpoint))
	}
	if req.Region != "" {
		args = append(args, "--region", shellQuote(req.Region))
	}
	if pathStyle {
		args = append(args, "--path-style")
	}
	return "read -r AWS_ACCESS_KEY_ID && read -rs AWS_SECRET_ACCESS_KEY && export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY\n" + strings.Join(args, " ")
}
