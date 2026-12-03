package apiclient

import (
	"context"
	"net/url"
)

// ProxyOption is one proxy choice and what it changes.
type ProxyOption struct {
	Kind            string `json:"kind"`
	Title           string `json:"title"`
	Recommended     bool   `json:"recommended"`
	Selected        bool   `json:"selected"`
	Detected        bool   `json:"detected"`
	HTTPS           string `json:"https"`
	Deploys         string `json:"deploys"`
	RestartRequired bool   `json:"restart_required"`
}

// ProxySwitchCommand is one step to run, and why.
type ProxySwitchCommand struct {
	Run string `json:"run"`
	Why string `json:"why"`
}

// ProxySwitch is how to move to one choice.
type ProxySwitch struct {
	Use             string               `json:"use"`
	RestartRequired bool                 `json:"restart_required"`
	Commands        []ProxySwitchCommand `json:"commands"`
	Notes           []string             `json:"notes"`
	Plan            *ReverseProxyPlan    `json:"plan,omitempty"`
}

// ProxyOptions mirrors GET /api/v1/system/proxy-options.
type ProxyOptions struct {
	Detected string               `json:"detected_proxy"`
	Holders  []ReverseProxyHolder `json:"holders"`
	Current  string               `json:"current"`
	Options  []ProxyOption        `json:"options"`
	Switch   *ProxySwitch         `json:"switch,omitempty"`
}

// GetProxyOptions calls GET /api/v1/system/proxy-options. A non-empty use adds
// the steps to move to it, with configuration for domain or app.
func (c *Client) GetProxyOptions(ctx context.Context, use, domain, app string) (ProxyOptions, error) {
	// ref: ba53ae093b76
	q := url.Values{}
	for k, v := range map[string]string{"use": use, "domain": domain, "app": app} {
		if v != "" {
			q.Set(k, v)
		}
	}
	path := "/api/v1/system/proxy-options"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[ProxyOptions](ctx, c, path)
}
