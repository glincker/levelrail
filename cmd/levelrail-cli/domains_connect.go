package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func domainsConnectUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains connect <domain> [--preview] [--confirm] [--no-open] [--no-wait] [--timeout 15m] [--json]

Sets the DNS record through your DNS provider's own approval page, with no API token (Domain Connect).
It prints the link, opens it unless --no-open, then waits until the DNS check passes.
Needs the domainconnect.enabled setting. Pressing it sends the domain and this server's IP to the signer.
--preview connects the wildcard record for a preview domain. --confirm accepts replacing a record
that already exists. Exit 1 when the DNS check did not pass in time.
`, prog)
}

type domainsConnectResult struct {
	URL          string `json:"url"`
	ProviderName string `json:"provider_name,omitempty"`
	Opened       bool   `json:"opened"`
	DNSOK        bool   `json:"dns_ok"`
	Waited       bool   `json:"waited"`
	Error        string `json:"error,omitempty"`
}

func runDomainsConnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var preview, confirm, noOpen, noWait bool
	var timeout time.Duration
	c, code, ok := parseDBAccess(prog, "domains connect", "domains connect <domain> [--preview] [--confirm]", args, 1, "a domain", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&preview, "preview", false, "connect the wildcard record of a preview domain")
		fs.BoolVar(&confirm, "confirm", false, "replace a record that already exists at this name")
		fs.BoolVar(&noOpen, "no-open", false, "only print the link, never open a browser")
		fs.BoolVar(&noWait, "no-wait", false, "print the link and return without waiting for DNS")
		fs.DurationVar(&timeout, "timeout", 15*time.Minute, "give up waiting for the DNS check after this long")
	})
	if !ok {
		return code
	}
	domain := strings.ToLower(c.rest[0])
	kind := "app"
	if preview {
		kind = "preview"
	}
	ctx := context.Background()
	start, err := c.client.StartDomainConnect(ctx, domain, kind, confirm)
	if err != nil {
		return c.failDomainConnectStart(err)
	}
	res := domainsConnectResult{URL: start.URL, ProviderName: start.ProviderName}
	if !noOpen && !c.jsonOut {
		octx, cancel := context.WithTimeout(ctx, 10*time.Second)
		res.Opened = openBrowserFunc(octx, start.URL) == nil
		cancel()
	}
	if !c.jsonOut {
		_, _ = fmt.Fprintf(stdout, "Approve the DNS change for %s at %s:\n%s\n", domain, dashIfEmpty(start.ProviderName), start.URL)
	}
	if !noWait {
		res.Waited = true
		res.DNSOK, res.Error = waitDomainConnect(ctx, c, domain, kind, timeout)
	}
	rc := c.result(res, func() {
		switch {
		case !res.Waited:
		case res.DNSOK:
			_, _ = fmt.Fprintf(stdout, "DNS check passed for %s\n", domain)
		default:
			_, _ = fmt.Fprintf(stderr, "DNS check did not pass within %s: %s\n", timeout, dashIfEmpty(res.Error))
		}
	})
	if rc != exitOK {
		return rc
	}
	if res.Waited && !res.DNSOK {
		return exitCheckFailed
	}
	return exitOK
}

// waitDomainConnect polls until the DNS check passes. The provider redirect is only a hint.
func waitDomainConnect(ctx context.Context, c dbAccessCall, domain, kind string, timeout time.Duration) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		st, err := c.client.GetDomainConnectStatus(ctx, domain, kind)
		if err == nil {
			if st.DNSOK {
				return true, ""
			}
			if st.LastResult != nil && st.LastResult.Error != "" {
				return false, "the provider reported: " + st.LastResult.Error
			}
		}
		select {
		case <-ctx.Done():
			return false, "timed out"
		case <-time.After(defaultWaitPoll):
		}
	}
}

// failDomainConnectStart lists what a 409 would replace; the API returns the plan as the body.
func (c dbAccessCall) failDomainConnectStart(err error) int {
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		var body apiclient.DomainConnectStart
		if json.Unmarshal([]byte(apiErr.Message), &body) == nil && body.NeedsConfirm {
			_, _ = fmt.Fprintln(c.stderr, "conflict: this change would replace existing DNS records:")
			for _, r := range body.Conflicts {
				_, _ = fmt.Fprintf(c.stderr, "  %s  %s  %s\n", r.Type, r.Name, r.Value)
			}
			_, _ = fmt.Fprintln(c.stderr, "pass --confirm to continue")
			return exitCodeForError(err)
		}
	}
	return c.fail(fmt.Errorf("domains connect: %w", err))
}
