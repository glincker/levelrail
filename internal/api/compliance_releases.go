package api

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/compliance"
	"github.com/glincker/levelrail/internal/supplychain"
)

// releaseChain feeds the evidence pack's releases section from the supply chain store.
type releaseChain struct{ store *supplychain.SQLStore }

func (c releaseChain) ReleaseRecords(ctx context.Context, ids []string) (map[string]compliance.ChainRecord, error) {
	// ref: d35833a540cc
	records, err := c.store.RecordsByAttempt(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]compliance.ChainRecord, len(records))
	for id, r := range records {
		rec := compliance.ChainRecord{SBOMBytes: r.SBOMBytes, Scanner: r.Scanner, ScannedAt: r.ScannedAt, HasProvenance: r.HasProvenance}
		if r.SBOMBytes > 0 {
			rec.SBOMFormat, rec.SBOMPackages = r.Summary.Format, r.Summary.PackageCount
		}
		if r.Scan != nil {
			rec.Scan = r.Scan
		}
		out[id] = rec
	}
	return out, nil
}

func (c releaseChain) ReleaseVEX(ctx context.Context, app string, now time.Time) (any, error) {
	list, err := c.store.ListExceptions(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("list scan exceptions: %w", err)
	}
	doc, err := supplychain.BuildVEX(app, "", "", list, now)
	if err != nil {
		return nil, fmt.Errorf("build vex: %w", err)
	}
	if len(doc.Statements) == 0 {
		return nil, nil
	}
	return &doc, nil
}
