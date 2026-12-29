package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Defensive floor so a malformed server response cannot spin the poll loop.
const defaultDevicePollInterval = 5 * time.Second

// devicePollSleep is swapped by tests so a login takes no real wait.
var devicePollSleep = time.Sleep

// deviceLoginOptions is what only a person at a terminal adds; the zero value changes nothing.
type deviceLoginOptions struct {
	openMode              string
	interactive, takeover bool
}

// Cookie-free JSON POSTs, so it works against a plain-http control plane.
func runAuthLoginDevice(prog, apiURLFlag, profileFlag, clientNameFlag, access string, reauth, printToken bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), of outputFlags, jsonOut bool) int {
	return runDeviceLogin(prog, apiURLFlag, profileFlag, clientNameFlag, access, reauth, printToken, stdout, stderr, lookupEnv, of, jsonOut, deviceLoginOptions{})
}

func runDeviceLogin(prog, apiURLFlag, profileFlag, clientNameFlag, access string, reauth, printToken bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), of outputFlags, jsonOut bool, o deviceLoginOptions) int {
	profile := resolveProfile(profileFlag, lookupEnv)
	apiURL := resolveAPIURL(apiURLFlag, lookupEnv, prog, profile)
	var opts []apiclient.Option
	if ua, ok := lookupEnv("APP_CLIENT_USER_AGENT"); ok && ua != "" {
		opts = append(opts, apiclient.WithUserAgent(ua))
	}
	client := NewClient(apiURL, "", opts...)
	serverInfo, err := checkLoginServer(prog, profile, apiURL, reauth, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	clientName := clientNameFlag
	if clientName == "" {
		if h, err := os.Hostname(); err == nil {
			clientName = h
		}
	}

	ctx := context.Background()
	started, err := client.StartDeviceAuth(ctx, deviceStartRequest{ClientName: clientName, Profile: access})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start device login: %w", err))
	}

	approvalURL := started.VerificationURIComplete
	if approvalURL == "" {
		approvalURL = started.VerificationURI
	}
	approvalURL, started.UserCode = sanitizeServerText(approvalURL), sanitizeServerText(started.UserCode)
	expiresAt := time.Now().UTC().Add(time.Duration(started.ExpiresIn) * time.Second)
	if jsonOut || of.Format == outputJSON {
		if err := writeDevicePendingLine(stdout, approvalURL, started, expiresAt); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("write pending line: %w", err))
		}
	}
	_, _ = fmt.Fprintf(stderr, "To finish logging in, open:\n\n  %s\n\nand confirm this code matches: %s\nThe approval page must show the same server fingerprint as printed above.\n\nThe code expires in %d minutes. Waiting for approval...\n", approvalURL, started.UserCode, (started.ExpiresIn+59)/60)
	if wantOpen(o.openMode, o.interactive, lookupEnv) {
		if !linkIsOnServer(approvalURL, apiURL) {
			_, _ = fmt.Fprintf(stderr, "The link is not on %s, so it was not opened. Check it before you open it yourself.\n", apiURL)
		} else if err := openBrowserFunc(ctx, approvalURL); err != nil {
			_, _ = fmt.Fprintf(stderr, "Could not open a browser (%v); open the link above yourself.\n", err)
		}
	}

	interval := time.Duration(started.Interval) * time.Second
	if interval <= 0 {
		interval = defaultDevicePollInterval
	}
	timeout := time.Duration(started.ExpiresIn) * time.Second

	granted, err := pollDeviceAuthUntilGranted(ctx, client, started.DeviceCode, interval, timeout, devicePollSleep)
	if errors.Is(err, errDeviceCodeExpired) {
		err = fmt.Errorf("%w, run: %s auth login --device --api-url %s --profile %s", errDeviceCodeExpired, prog, apiURL, profile)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if err := writeCredentialsFile(prog, profile, withServerPin(credentials{APIURL: apiURL, Token: granted.Token, TokenExpiresAt: expiryString(granted.ExpiresAt)}, serverInfo)); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save credentials: %w", err))
	}
	if o.takeover {
		defer makeProfileDefault(prog, profile, stderr)
	} else {
		defer offerProfileDefault(prog, profile, serverInfo, stderr)
	}

	// The token is already saved; keep it off stdout unless asked.
	shown := granted
	if !printToken {
		shown.Token = ""
	}
	if err := renderResult(stdout, of.Format, of.Query, shown, func() {
		dir, _ := configDir(prog)
		_, _ = fmt.Fprintln(stdout, "device login approved")
		printDashboardAddress(stdout, apiURL, granted.Token)
		_, _ = fmt.Fprintf(stdout, "token %q (id %s) created and saved to %s/%s under profile %q\n", granted.Name, granted.ID, dir, credentialsFileName, profile)
		if printToken {
			_, _ = fmt.Fprintf(stdout, "token value (shown once, not recoverable again): %s\n", granted.Token)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// linkIsOnServer reports whether link is a web page on the host at apiURL, never downgraded from https.
func linkIsOnServer(link, apiURL string) bool {
	l, err := url.Parse(link)
	if err != nil {
		return false
	}
	s, err := url.Parse(apiURL)
	if err != nil {
		return false
	}
	web := l.Scheme == "https" || (l.Scheme == "http" && s.Scheme == "http")
	return web && l.User == nil && l.Host != "" && strings.EqualFold(l.Host, s.Host)
}

var errDeviceCodeExpired = errors.New("device login code expired")

// sleep is injected so tests can drive the loop without a real wait.
func pollDeviceAuthUntilGranted(ctx context.Context, client *Client, deviceCode string, interval, timeout time.Duration, sleep func(time.Duration)) (deviceTokenResponse, error) {
	deadline := time.Now().Add(timeout)
	for {
		if time.Now().After(deadline) {
			return deviceTokenResponse{}, errDeviceCodeExpired
		}
		sleep(interval)

		granted, err := client.PollDeviceAuthToken(ctx, deviceCode)
		if err == nil {
			return granted, nil
		}

		var apiErr *apiError
		if errors.As(err, &apiErr) {
			switch apiErr.Message {
			case "authorization_pending":
				continue
			case "access_denied":
				return deviceTokenResponse{}, errors.New("device login was denied")
			case "expired_token":
				return deviceTokenResponse{}, errDeviceCodeExpired
			}
		}
		return deviceTokenResponse{}, fmt.Errorf("poll device login: %w", err)
	}
}

// devicePendingLine is the single machine-readable line "--json" prints
// before blocking, so an agent can relay the approval link to its user.
type devicePendingLine struct {
	Event           string    `json:"event"`
	VerificationURL string    `json:"verification_url"`
	UserCode        string    `json:"user_code"`
	ExpiresIn       int       `json:"expires_in"`
	ExpiresAt       time.Time `json:"expires_at"`
}

func writeDevicePendingLine(w io.Writer, approvalURL string, started deviceStartResponse, expiresAt time.Time) error {
	b, err := json.Marshal(devicePendingLine{
		Event: "device_login_pending", VerificationURL: approvalURL, UserCode: started.UserCode,
		ExpiresIn: started.ExpiresIn, ExpiresAt: expiresAt,
	})
	if err != nil {
		return fmt.Errorf("encode pending line: %w", err)
	}
	_, err = fmt.Fprintf(w, "%s\n", b)
	return err
}
