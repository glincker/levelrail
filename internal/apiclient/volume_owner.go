package apiclient

import (
	"context"
	"net/http"
)

// VolumeOwner is a volume ownership preview or result.
type VolumeOwner struct {
	App          string `json:"app"`
	Volume       string `json:"volume"`
	UID          int    `json:"uid"`
	GID          int    `json:"gid"`
	Files        int64  `json:"files"`
	Truncated    bool   `json:"files_truncated,omitempty"`
	TargetUID    int    `json:"target_uid"`
	TargetGID    int    `json:"target_gid"`
	NeedsChange  bool   `json:"needs_change"`
	Applied      bool   `json:"applied"`
	PreviousUID  int    `json:"previous_uid"`
	PreviousGID  int    `json:"previous_gid"`
	RestartError string `json:"restart_error,omitempty"`
	MixedOwners  bool   `json:"mixed_owners,omitempty"`
}

func volumeOwnerPath(app, volume string) string {
	// ref: 5510037e655d
	return "/api/v1/apps/" + PathEscape(app) + "/volumes/" + PathEscape(volume) + "/owner"
}

// GetVolumeOwner previews a volume ownership change.
func (c *Client) GetVolumeOwner(ctx context.Context, app, volume string) (VolumeOwner, error) {
	return getJSON[VolumeOwner](ctx, c, volumeOwnerPath(app, volume))
}

// ChangeVolumeOwner applies it; nil uid and gid mean the image's user. allowMixed accepts that
// a volume with several owners cannot be restored.
func (c *Client) ChangeVolumeOwner(ctx context.Context, app, volume string, uid, gid *int, confirm, allowMixed bool) (VolumeOwner, error) {
	body := map[string]any{"confirm": confirm}
	if allowMixed {
		body["allow_mixed"] = true
	}
	if uid != nil && gid != nil {
		body["uid"], body["gid"] = *uid, *gid
	}
	var out VolumeOwner
	err := c.do(ctx, http.MethodPost, volumeOwnerPath(app, volume), body, &out)
	return out, err
}
