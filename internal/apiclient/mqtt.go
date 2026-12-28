package apiclient

import (
	"context"
	"net/http"
	"time"
)

// MQTTState is one state topic the publisher sends.
type MQTTState struct {
	Topic   string `json:"topic"`
	Payload string `json:"payload"`
}

// MQTTStatus matches internal/api's mqttStatusResource.
type MQTTStatus struct {
	Enabled     bool        `json:"enabled"`
	Broker      string      `json:"broker,omitempty"`
	HasPassword bool        `json:"has_password"`
	PublishedAt *time.Time  `json:"published_at,omitempty"`
	Entities    int         `json:"entities"`
	Error       string      `json:"error,omitempty"`
	States      []MQTTState `json:"states"`
}

const mqttPath = "/api/v1/mqtt"

// GetMQTT reads the publisher status and the state topics.
func (c *Client) GetMQTT(ctx context.Context) (MQTTStatus, error) {
	// ref: 631d7a81bb78
	return getJSON[MQTTStatus](ctx, c, mqttPath)
}

// SetMQTTPassword stores the broker password.
func (c *Client) SetMQTTPassword(ctx context.Context, password string) error {
	return c.do(ctx, http.MethodPut, mqttPath+"/password", map[string]string{"password": password}, nil)
}

// PublishMQTT publishes once now.
func (c *Client) PublishMQTT(ctx context.Context) (MQTTStatus, error) {
	var out MQTTStatus
	err := c.do(ctx, http.MethodPost, mqttPath+"/publish", nil, &out)
	return out, err
}
