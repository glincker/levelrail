package deploy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Gate policies and results.
const (
	GatePolicyPass = "pass"
	GatePolicyFail = "fail"

	GatePassed  = "passed"
	GateFailed  = "failed"
	GateTimeout = "timeout"

	// GateSignatureHeader carries "sha256=" + HMAC(secret, timestamp + "." + body).
	GateSignatureHeader = "X-Levelrail-Signature"
	GateTimestampHeader = "X-Levelrail-Timestamp"

	gateResponseLimit = 8 << 10
	gateReasonLimit   = 300
)

// ErrGateRefused marks a deploy the app's external gate did not allow.
var ErrGateRefused = errors.New("external deploy gate refused")

// GatePayload is what the gate is asked about.
type GatePayload struct {
	App       string `json:"app"`
	DeployID  string `json:"deploy_id,omitempty"`
	Image     string `json:"image,omitempty"`
	CommitSHA string `json:"commit_sha,omitempty"`
}

// GateResult is the gate's answer; Allowed already applies the timeout policy.
type GateResult struct {
	Allowed        bool
	Status, Reason string
}

// SignGate returns the signature header value for body at timestamp.
func SignGate(secret, timestamp string, body []byte) string {
	// ref: d6f0c1cd5c70
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// CallGate asks url whether the deploy may go live. client must be SSRF guarded.
// A 2xx passes unless it answers {"pass": false}; other statuses fail; no answer follows onTimeout.
func CallGate(ctx context.Context, client *http.Client, url, secret string, timeout time.Duration, onTimeout string, p GatePayload) GateResult {
	body, err := json.Marshal(p)
	if err != nil {
		return GateResult{Status: GateFailed, Reason: "could not encode the request"}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return GateResult{Status: GateFailed, Reason: "the gate URL is not valid"}
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(GateTimestampHeader, ts)
	req.Header.Set(GateSignatureHeader, SignGate(secret, ts, body))
	// A redirect would resend the signed body to another host.
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req) //nolint:gosec // the caller passes the SSRF-guarded client
	if err != nil {
		return GateResult{Allowed: onTimeout == GatePolicyPass, Status: GateTimeout, Reason: "the gate did not answer"}
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct {
		Pass   *bool  `json:"pass"`
		Reason string `json:"reason"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, gateResponseLimit))
	_ = json.Unmarshal(raw, &answer)
	reason := answer.Reason
	if len(reason) > gateReasonLimit {
		reason = reason[:gateReasonLimit]
	}
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300 && (answer.Pass == nil || *answer.Pass)
	if ok {
		return GateResult{Allowed: true, Status: GatePassed, Reason: reason}
	}
	if reason == "" {
		reason = fmt.Sprintf("the gate answered status %d", resp.StatusCode)
	}
	return GateResult{Status: GateFailed, Reason: reason}
}
