package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// The server does not export this kind.
const kindSecurityTxtFix = "security_txt_expiry"

// attentionFixParity covers the dashboard's one-click fixes that need more than one kind of call.
func attentionFixParity(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 3e0ab604b402
	switch it.Kind {
	case attention.KindEventWebhookDead:
		return attentionResendDead(ctx, c, prog, stderr, it, f)
	case kindSecurityTxtFix:
		return attentionExtendSecurityTxt(ctx, c, prog, stderr, it, f)
	}
	return noAttentionFix(it, it.Command)
}

func deadDeliveries(ctx context.Context, c *Client, webhook string) ([]apiclient.EventDeliveryResource, error) {
	all, err := c.ListEventWebhookDeliveries(ctx, webhook)
	if err != nil {
		return nil, fmt.Errorf("list deliveries of event webhook %q: %w", webhook, err)
	}
	all = slices.DeleteFunc(all, func(d apiclient.EventDeliveryResource) bool { return d.State != "dead" })
	slices.SortFunc(all, func(a, b apiclient.EventDeliveryResource) int { return strings.Compare(a.CreatedAt, b.CreatedAt) })
	return all, nil
}

// The web dialog stops after this many failures in a row.
const resendProblemLimit = 3

func attentionResendDead(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	webhook := it.Subject
	dead, err := deadDeliveries(ctx, c, webhook)
	if err != nil {
		return nil, nil, err
	}
	if len(dead) == 0 {
		return nil, nil, newValidationError("event webhook %s has no failed deliveries left", webhook)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     fmt.Sprintf("send a test to event webhook %s, then resend %d failed deliveries, oldest first", webhook, len(dead)),
		question: "Resend these deliveries", refusal: "re-run with --yes to resend the failed deliveries",
		status: actionStarted, detail: "failed deliveries queued again", next: prog + " event-webhooks deliveries " + attention.ShellArg(webhook),
		run: func() error { return resendDead(ctx, c, webhook, dead) },
	})
}

func resendDead(ctx context.Context, c *Client, webhook string, shown []apiclient.EventDeliveryResource) error {
	test, err := c.TestEventWebhook(ctx, webhook)
	if err != nil {
		return fmt.Errorf("test event webhook %q: %w", webhook, err)
	}
	// The receiver's error text can carry its URL, so only the status is shown.
	if !test.OK {
		return fmt.Errorf("the receiver failed the test (status %d), nothing was resent", test.Status)
	}
	failed, inARow := 0, 0
	for _, d := range shown {
		now, err := deadDeliveries(ctx, c, webhook)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(now, func(n apiclient.EventDeliveryResource) bool { return n.ID == d.ID }) {
			continue
		}
		_, err = c.ReplayEventWebhookDelivery(ctx, d.ID)
		if err == nil {
			inARow = 0
			continue
		}
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
			return fmt.Errorf("resend delivery %q: %w", d.ID, err)
		}
		failed, inARow = failed+1, inARow+1
		if inARow >= resendProblemLimit {
			return fmt.Errorf("stopped after %d failures in a row, last: %w", inARow, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d deliveries could not be resent", failed)
	}
	return nil
}

var securityTxtExpires = regexp.MustCompile(`(?im)^([ \t]*expires[ \t]*:)([^\r\n]*)`)

func readSecurityTxt(ctx context.Context, c *Client, app, domain string) (string, error) {
	res, err := c.GetDomainWellKnown(ctx, app, domain)
	if err != nil {
		return "", fmt.Errorf("read security.txt of %q: %w", domain, err)
	}
	for _, file := range res.Files {
		if file.Kind == "security.txt" {
			return file.Content, nil
		}
	}
	return "", newValidationError("%s has no security.txt now", domain)
}

func attentionExtendSecurityTxt(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, domain := it.Params["app"], it.Subject
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	content, err := readSecurityTxt(ctx, c, app, domain)
	if err != nil {
		return nil, nil, err
	}
	// Editing a signed file would break its signature.
	if strings.Contains(content, "-----BEGIN PGP SIGNED MESSAGE-----") {
		return nil, nil, newValidationError("security.txt of %s is PGP signed, sign a new one with a later Expires date and upload it", domain)
	}
	old := securityTxtExpires.FindStringSubmatch(content)
	if old == nil {
		return noAttentionFix(it, it.Command)
	}
	until := time.Now().UTC().AddDate(1, 0, 0).Format(time.RFC3339)
	next := securityTxtExpires.ReplaceAllString(content, "${1} "+until)
	return applyOneCall(stderr, it, f, oneCall{
		plan:     fmt.Sprintf("replace security.txt of %s: Expires %s becomes %s", domain, strings.TrimSpace(old[2]), until),
		question: "Replace this file", refusal: "re-run with --yes to replace security.txt",
		status: actionDone, detail: "security.txt now expires " + until, next: prog + " attention",
		run: func() error {
			now, err := readSecurityTxt(ctx, c, app, domain)
			if err != nil {
				return err
			}
			if now != content {
				return newValidationError("security.txt changed since it was shown, nothing was written")
			}
			if _, err := c.SetDomainWellKnown(ctx, app, domain, "security.txt", next); err != nil {
				return fmt.Errorf("save security.txt of %q: %w", domain, err)
			}
			return nil
		},
	})
}
