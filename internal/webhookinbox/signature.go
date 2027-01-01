// Package webhookinbox verifies, filters and resends the webhooks kept for an app.
package webhookinbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/webhook"
)

// Signature schemes a hook can require. There is no unsigned mode.
const (
	ModeGitHub      = "github"
	ModeTimestamped = "timestamped"
	ModeStripe      = "stripe"
	ModeSlack       = "slack"
	ModeGitLab      = "gitlab" // GitLab signing tokens follow Standard Webhooks
	ModeStandard    = "standard-webhooks"
)

// Headers of the signature schemes and of a replayed call.
const (
	HeaderGitHubSignature = "X-Hub-Signature-256"
	HeaderTimestamp       = "X-Webhook-Timestamp"
	HeaderSignature       = "X-Webhook-Signature"

	HeaderStripeSignature = "Stripe-Signature"
	HeaderSlackTimestamp  = "X-Slack-Request-Timestamp"
	HeaderSlackSignature  = "X-Slack-Signature"

	HeaderStandardID        = "Webhook-Id"
	HeaderStandardTimestamp = "Webhook-Timestamp"
	HeaderStandardSignature = "Webhook-Signature"

	HeaderReplayDelivery  = "X-Webhook-Inbox-Delivery"
	HeaderReplayAttempt   = "X-Webhook-Inbox-Attempt"
	HeaderReplayTimestamp = "X-Webhook-Inbox-Timestamp"
	HeaderReplaySignature = "X-Webhook-Inbox-Signature"
)

// ValidMode reports whether mode is a known signature scheme.
func ValidMode(mode string) bool {
	// ref: d53ce0cbb942
	switch mode {
	case ModeGitHub, ModeTimestamped, ModeStripe, ModeSlack, ModeGitLab, ModeStandard:
		return true
	}
	return false
}

// ValidSecret reports whether secret can be used as a key for mode. GitLab and
// Standard Webhooks secrets are base64 text, usually prefixed with whsec_.
func ValidSecret(mode, secret string) bool {
	if mode == ModeGitLab || mode == ModeStandard {
		_, ok := standardKey([]byte(secret))
		return ok
	}
	return secret != ""
}

// Sign returns the timestamped signature of body.
func Sign(secret []byte, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks the raw request bytes. On success it returns the dedupe key,
// which is built only from data the signature covers.
func Verify(mode string, secret []byte, h http.Header, body []byte, now time.Time, tolerance time.Duration) (string, bool) {
	if len(secret) == 0 {
		return "", false
	}
	switch mode {
	case ModeGitHub:
		if !webhook.VerifySignature(secret, body, h.Get(HeaderGitHubSignature)) {
			return "", false
		}
		return digest("", body), true
	case ModeTimestamped:
		ts := strings.TrimSpace(h.Get(HeaderTimestamp))
		if !fresh(ts, now, tolerance) {
			return "", false
		}
		if !hmac.Equal([]byte(Sign(secret, ts, body)), []byte(h.Get(HeaderSignature))) {
			return "", false
		}
		return digest(ts, body), true
	case ModeStripe:
		return verifyStripe(secret, h, body, now, tolerance)
	case ModeSlack:
		return verifySlack(secret, h, body, now, tolerance)
	case ModeGitLab, ModeStandard:
		return verifyStandard(secret, h, body, now, tolerance)
	}
	return "", false
}

// fresh reports whether the unix timestamp ts is within tolerance of now.
func fresh(ts string, now time.Time, tolerance time.Duration) bool {
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	age := now.Sub(time.Unix(sec, 0))
	return age <= tolerance && age >= -tolerance
}

func sum256(key []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, key)
	for _, p := range parts {
		mac.Write(p)
	}
	return mac.Sum(nil)
}

// verifyStripe accepts any of the v1 values, as Stripe sends one per secret
// while a secret is being rolled. A retry is signed with a new timestamp, so the
// dedupe key covers only the body.
func verifyStripe(secret []byte, h http.Header, body []byte, now time.Time, tolerance time.Duration) (string, bool) {
	var ts string
	var signatures []string
	for _, item := range strings.Split(h.Get(HeaderStripeSignature), ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(item), "=")
		switch key {
		case "t":
			if ts != "" {
				return "", false
			}
			ts = value
		case "v1":
			signatures = append(signatures, value)
		}
	}
	if !fresh(ts, now, tolerance) {
		return "", false
	}
	want := []byte(hex.EncodeToString(sum256(secret, []byte(ts+"."), body)))
	for _, signature := range signatures {
		if hmac.Equal(want, []byte(signature)) {
			return digest("", body), true
		}
	}
	return "", false
}

// verifySlack checks the v0 scheme. The dedupe key covers only the body, so a
// retry with a new timestamp is recognized.
func verifySlack(secret []byte, h http.Header, body []byte, now time.Time, tolerance time.Duration) (string, bool) {
	ts := h.Get(HeaderSlackTimestamp)
	if !fresh(ts, now, tolerance) {
		return "", false
	}
	want := "v0=" + hex.EncodeToString(sum256(secret, []byte("v0:"+ts+":"), body))
	if !hmac.Equal([]byte(want), []byte(h.Get(HeaderSlackSignature))) {
		return "", false
	}
	return digest("", body), true
}

func standardKey(secret []byte) ([]byte, bool) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(secret), "whsec_"))
	return key, err == nil && len(key) > 0
}

// verifyStandard checks the symmetric v1 scheme of Standard Webhooks. The header
// is a space separated list, and the signed message id is the dedupe key.
func verifyStandard(secret []byte, h http.Header, body []byte, now time.Time, tolerance time.Duration) (string, bool) {
	key, ok := standardKey(secret)
	id, ts := h.Get(HeaderStandardID), h.Get(HeaderStandardTimestamp)
	if !ok || id == "" || !fresh(ts, now, tolerance) {
		return "", false
	}
	want := []byte("v1," + base64.StdEncoding.EncodeToString(sum256(key, []byte(id+"."+ts+"."), body)))
	for _, signature := range strings.Fields(h.Get(HeaderStandardSignature)) {
		if hmac.Equal(want, []byte(signature)) {
			return digest(id, nil), true
		}
	}
	return "", false
}

func digest(timestamp string, body []byte) string {
	sum := sha256.New()
	sum.Write([]byte(timestamp))
	sum.Write([]byte{0})
	sum.Write(body)
	return hex.EncodeToString(sum.Sum(nil))
}
