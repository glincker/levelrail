package baseimage

import (
	"encoding/json"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// Image is one base image of the running build as shown to users.
type Image struct {
	Ref          string `json:"ref"`
	BuiltDigest  string `json:"built_digest"`
	LatestDigest string `json:"latest_digest,omitempty"`
	Updated      bool   `json:"updated"`
	// SecurityFix is true only when scans show fewer findings in the new base.
	SecurityFix     bool                `json:"security_fix"`
	CheckedAt       *time.Time          `json:"checked_at,omitempty"`
	Error           string              `json:"error,omitempty"`
	CurrentFindings *supplychain.Counts `json:"current_findings,omitempty"`
	NewFindings     *supplychain.Counts `json:"new_findings,omitempty"`
}

// Report is the base image state of one app.
type Report struct {
	Images          []Image `json:"images"`
	UpdateAvailable bool    `json:"update_available"`
	SecurityFix     bool    `json:"security_fix"`
}

// Describe reports only records of runningImage, so a rollback or an image
// switch never shows another build's bases.
func Describe(rows []store.BaseImage, runningImage string) Report {
	// ref: 9b321c65ab82
	out := Report{Images: []Image{}}
	worse := false
	for _, r := range rows {
		if r.Image != runningImage {
			continue
		}
		img := Image{
			Ref: r.Ref, BuiltDigest: r.Digest, LatestDigest: r.LatestDigest, Error: r.CheckError,
			Updated: r.LatestDigest != "" && r.LatestDigest != r.Digest,
		}
		if !r.CheckedAt.IsZero() {
			at := r.CheckedAt
			img.CheckedAt = &at
		}
		if img.Updated && r.ScannedDigest == r.LatestDigest {
			before, after := decodeCounts(r.OldCounts), decodeCounts(r.NewCounts)
			if before != nil && after != nil {
				img.CurrentFindings, img.NewFindings = before, after
				noWorse := after.Critical <= before.Critical && after.High <= before.High
				img.SecurityFix = noWorse && after.Total() < before.Total()
				worse = worse || !noWorse
			}
		}
		out.UpdateAvailable = out.UpdateAvailable || img.Updated
		out.SecurityFix = out.SecurityFix || img.SecurityFix
		out.Images = append(out.Images, img)
	}
	// A rebuild takes every base at once, so one worse base voids the claim.
	out.SecurityFix = out.SecurityFix && !worse
	return out
}

func decodeCounts(s string) *supplychain.Counts {
	var c supplychain.Counts
	if s == "" || json.Unmarshal([]byte(s), &c) != nil {
		return nil
	}
	return &c
}
