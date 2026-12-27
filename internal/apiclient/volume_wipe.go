package apiclient

import (
	"context"
	"net/http"
)

// VolumeWipeRequest repeats the volume name and carries the owner's step-up.
type VolumeWipeRequest struct {
	ConfirmName string       `json:"confirm_name"`
	StepUp      *StepUpProof `json:"step_up,omitempty"`
}

// VolumeWipeResult names what was deleted and what was left behind.
type VolumeWipeResult struct {
	App    string `json:"app"`
	Volume string `json:"volume"`
	Note   string `json:"note"`
}

// WipeAppVolume permanently deletes a stopped app's volume data.
func (c *Client) WipeAppVolume(ctx context.Context, app, volume string, req VolumeWipeRequest) (VolumeWipeResult, error) {
	// ref: 3588863bca60
	var out VolumeWipeResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/volumes/"+PathEscape(volume)+"/wipe", req, &out)
	return out, err
}
