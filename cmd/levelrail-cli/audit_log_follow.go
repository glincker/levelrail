package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// followAuditLog prints the matching entries oldest first, then polls for newer
// ones until ctx ends. since is inclusive, so ids at the newest time are kept.
func followAuditLog(ctx context.Context, client *Client, opts listAuditLogOptions, interval time.Duration, of outputFlags, stdout io.Writer) error {
	seen := map[string]string{} // id to created_at
	newest := opts.Since
	first := true
	for {
		fresh, err := newAuditEntries(ctx, client, opts, seen, first)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		for i := len(fresh) - 1; i >= 0; i-- {
			if err := printFollowedEntry(stdout, of, fresh[i]); err != nil {
				return err
			}
		}
		if len(fresh) > 0 {
			newest = fresh[0].CreatedAt
			for id, at := range seen {
				if at != newest {
					delete(seen, id)
				}
			}
		}
		if first {
			first = false
			// Polls take full pages so a burst between them is not cut off.
			opts.Limit = auditCSVPageSize
		}
		opts.Since = newest
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

// newAuditEntries returns unseen entries newest first. Later polls page back
// with before until a page is short or holds nothing new.
func newAuditEntries(ctx context.Context, client *Client, opts listAuditLogOptions, seen map[string]string, first bool) ([]auditLogEntryResource, error) {
	var fresh []auditLogEntryResource
	for {
		page, err := client.ListAuditLog(ctx, opts)
		if err != nil {
			return nil, err
		}
		added := 0
		for _, e := range page {
			if _, ok := seen[e.ID]; !ok {
				seen[e.ID] = e.CreatedAt
				fresh = append(fresh, e)
				added++
			}
		}
		if first || added == 0 || len(page) < auditCSVPageSize {
			return fresh, nil
		}
		at, err := time.Parse(time.RFC3339Nano, page[len(page)-1].CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("parse entry time: %w", err)
		}
		opts.Before = at.Add(time.Nanosecond).UTC().Format(time.RFC3339Nano)
	}
}

// printFollowedEntry writes one line per entry, a JSON object for json and ndjson.
func printFollowedEntry(w io.Writer, of outputFlags, e auditLogEntryResource) error {
	if of.Format == outputJSON || of.Format == outputNDJSON {
		return json.NewEncoder(w).Encode(e)
	}
	_, err := fmt.Fprintf(w, "%s  %s  %s (%s)  %s  %s  %s  %d\n", e.ID, e.CreatedAt, e.ActorName, e.ActorType, dashIfEmpty(e.AgentName), e.Method, e.Path, e.StatusCode)
	return err
}
