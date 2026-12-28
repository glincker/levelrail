package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// DeviceSNMPSettings is the write only connection request.
type DeviceSNMPSettings struct {
	Version      string `json:"version"`
	Port         int    `json:"port,omitempty"`
	Username     string `json:"username,omitempty"`
	AuthProtocol string `json:"auth_protocol,omitempty"`
	PrivProtocol string `json:"priv_protocol,omitempty"`
	Secret       string `json:"secret,omitempty"`
	PrivSecret   string `json:"priv_secret,omitempty"`
}

// DeviceSNMPInterface is one network port.
type DeviceSNMPInterface struct {
	Name     string `json:"name"`
	Up       bool   `json:"up"`
	InBytes  int64  `json:"in_bytes"`
	OutBytes int64  `json:"out_bytes"`
}

// DeviceSNMPSupply is a printer consumable.
type DeviceSNMPSupply struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Warn    bool   `json:"warn"`
}

// DeviceSNMPTemp is one temperature sensor.
type DeviceSNMPTemp struct {
	Celsius int  `json:"celsius"`
	Warn    bool `json:"warn"`
}

// DeviceSNMPReport matches internal/api's snmpReportResource.
type DeviceSNMPReport struct {
	Configured    bool                  `json:"configured"`
	Error         string                `json:"error,omitempty"`
	Name          string                `json:"name,omitempty"`
	UptimeSeconds int64                 `json:"uptime_seconds"`
	Interfaces    []DeviceSNMPInterface `json:"interfaces"`
	Supplies      []DeviceSNMPSupply    `json:"supplies"`
	Temperatures  []DeviceSNMPTemp      `json:"temperatures"`
}

func deviceSNMPPath(id string) string {
	// ref: 37e02b2c9ac5
	return "/api/v1/network-devices/" + url.PathEscape(id) + "/snmp"
}

// GetDeviceSNMP reads a device over SNMP.
func (c *Client) GetDeviceSNMP(ctx context.Context, id string) (DeviceSNMPReport, error) {
	return getJSON[DeviceSNMPReport](ctx, c, deviceSNMPPath(id))
}

// SaveDeviceSNMP stores a device's SNMP settings.
func (c *Client) SaveDeviceSNMP(ctx context.Context, id string, s DeviceSNMPSettings) error {
	return c.do(ctx, http.MethodPut, deviceSNMPPath(id), s, nil)
}

// DeleteDeviceSNMP removes a device's SNMP settings.
func (c *Client) DeleteDeviceSNMP(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, deviceSNMPPath(id), nil, nil)
}
