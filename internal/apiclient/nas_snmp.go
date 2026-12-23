package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const nasSNMPPath = "/api/v1/nas/snmp"

// NASSNMPSettings is one NAS's SNMPv3 monitoring settings. Passwords are never returned.
type NASSNMPSettings struct {
	Host              string `json:"host"`
	Port              int    `json:"port,omitempty"`
	Username          string `json:"username"`
	AuthProtocol      string `json:"auth_protocol"`
	PrivProtocol      string `json:"priv_protocol"`
	TimeoutSeconds    int    `json:"timeout_seconds,omitempty"`
	Retries           int    `json:"retries,omitempty"`
	DiskTempWarnC     int    `json:"disk_temp_warn_c,omitempty"`
	DiskTempCritC     int    `json:"disk_temp_crit_c,omitempty"`
	VolumeWarnPercent int    `json:"volume_warn_percent,omitempty"`
	VolumeCritPercent int    `json:"volume_crit_percent,omitempty"`
}

// SaveNASSNMPRequest adds the write only passwords; blank keeps the stored one.
type SaveNASSNMPRequest struct {
	NASSNMPSettings
	AuthPassword string `json:"auth_password,omitempty"`
	PrivPassword string `json:"priv_password,omitempty"`
}

// NASDisk is one drive in a health report.
type NASDisk struct {
	Name         string `json:"name"`
	Model        string `json:"model,omitempty"`
	Status       string `json:"status"`
	Health       string `json:"health,omitempty"`
	TemperatureC int    `json:"temperature_c,omitempty"`
	Level        string `json:"level"`
}

// NASVolume is one volume or storage pool.
type NASVolume struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	TotalBytes  uint64 `json:"total_bytes"`
	FreeBytes   uint64 `json:"free_bytes"`
	UsedPercent int    `json:"used_percent"`
	Level       string `json:"level"`
}

// NASSystem is the chassis summary.
type NASSystem struct {
	Model        string `json:"model,omitempty"`
	Version      string `json:"version,omitempty"`
	TemperatureC int    `json:"temperature_c,omitempty"`
	Status       string `json:"status"`
}

// NASHealth is one live reading of a NAS.
type NASHealth struct {
	Host      string      `json:"host"`
	Reachable bool        `json:"reachable"`
	Message   string      `json:"message,omitempty"`
	CheckedAt string      `json:"checked_at"`
	Status    string      `json:"status"`
	Problems  []string    `json:"problems"`
	System    NASSystem   `json:"system"`
	Disks     []NASDisk   `json:"disks"`
	Volumes   []NASVolume `json:"volumes"`
}

// ListNASSNMP calls GET /api/v1/nas/snmp.
func (c *Client) ListNASSNMP(ctx context.Context) ([]NASSNMPSettings, error) {
	out, err := getJSON[struct {
		Hosts []NASSNMPSettings `json:"hosts"`
	}](ctx, c, nasSNMPPath)
	return out.Hosts, err
}

// SaveNASSNMP calls PUT /api/v1/nas/snmp.
func (c *Client) SaveNASSNMP(ctx context.Context, req SaveNASSNMPRequest) (NASSNMPSettings, error) {
	var out NASSNMPSettings
	err := c.do(ctx, http.MethodPut, nasSNMPPath, req, &out)
	return out, err
}

// DeleteNASSNMP calls DELETE /api/v1/nas/snmp.
func (c *Client) DeleteNASSNMP(ctx context.Context, host string) error {
	return c.del(ctx, nasSNMPPath+"?host="+url.QueryEscape(host))
}

// GetNASHealth calls GET /api/v1/nas/snmp/health.
func (c *Client) GetNASHealth(ctx context.Context, host string) (NASHealth, error) {
	return getJSON[NASHealth](ctx, c, nasSNMPPath+"/health?host="+url.QueryEscape(host))
}

// NASHealthSample is one scheduled reading of a NAS.
type NASHealthSample struct {
	CheckedAt            string   `json:"checked_at"`
	Reachable            bool     `json:"reachable"`
	Status               string   `json:"status"`
	Problems             []string `json:"problems"`
	MaxDiskTempC         int      `json:"max_disk_temp_c,omitempty"`
	MaxVolumeUsedPercent int      `json:"max_volume_used_percent,omitempty"`
}

// GetNASHistory calls GET /api/v1/nas/snmp/history; limit 0 uses the server default.
func (c *Client) GetNASHistory(ctx context.Context, host string, limit int) ([]NASHealthSample, error) {
	path := nasSNMPPath + "/history?host=" + url.QueryEscape(host)
	if limit > 0 {
		path += "&limit=" + strconv.Itoa(limit)
	}
	out, err := getJSON[struct {
		Samples []NASHealthSample `json:"samples"`
	}](ctx, c, path)
	return out.Samples, err
}
