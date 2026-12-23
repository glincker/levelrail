package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// requestCreateCert asks for a real certificate for each domain of a just created app,
// through the same call "domains cert" makes.
func requestCreateCert(ctx context.Context, client *Client, app string, domains []string, stderr io.Writer, jsonOut bool) error {
	// ref: a1deb7636518
	for _, d := range domains {
		domain := strings.ToLower(d)
		st, err := client.GetCertificate(ctx, domain, apiclient.GetCertRequest{})
		if err != nil {
			return fmt.Errorf("app %q was created but requesting a certificate for %q failed: %w (retry with \"domains cert %s\")", app, domain, err, domain)
		}
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, "certificate for %s: %s (follow it with \"domains cert %s --wait\")\n", domain, st.State, domain)
		}
	}
	return nil
}
