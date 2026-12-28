package apiclient

import (
	"context"
	"time"
)

// SyslogSender is one device heard from.
type SyslogSender struct {
	Address  string    `json:"address"`
	LastSeen time.Time `json:"last_seen"`
}

// SyslogStatus matches internal/api's syslogResource.
type SyslogStatus struct {
	Listening     string         `json:"listening,omitempty"`
	Error         string         `json:"error,omitempty"`
	Received      uint64         `json:"received"`
	DroppedSource uint64         `json:"dropped_source"`
	DroppedRate   uint64         `json:"dropped_rate"`
	Failed        uint64         `json:"failed"`
	Senders       []SyslogSender `json:"senders"`
}

// GetSyslogStatus reads the syslog receiver's state.
func (c *Client) GetSyslogStatus(ctx context.Context) (SyslogStatus, error) {
	// ref: 5815cb68ebd0
	return getJSON[SyslogStatus](ctx, c, "/api/v1/syslog")
}
