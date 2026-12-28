package truenas

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Share protocols.
const (
	ProtocolNFS = "nfs"
	ProtocolSMB = "smb"
)

// Pool is one storage pool.
type Pool struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Healthy   bool   `json:"healthy"`
	Size      int64  `json:"size"`
	Allocated int64  `json:"allocated"`
	Free      int64  `json:"free"`
}

// Dataset is one filesystem or volume.
type Dataset struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Mountpoint string `json:"mountpoint"`
}

// Disk is one physical disk.
type Disk struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Serial string `json:"serial"`
	Size   int64  `json:"size"`
}

// Alert is one active TrueNAS alert.
type Alert struct {
	Level     string `json:"level"`
	Formatted string `json:"formatted"`
	Dismissed bool   `json:"dismissed"`
}

// Overview is what the NAS reports.
type Overview struct {
	Pools    []Pool    `json:"pools"`
	Datasets []Dataset `json:"datasets"`
	Disks    []Disk    `json:"disks"`
	Alerts   []Alert   `json:"alerts"`
}

// Share is a created dataset and its share.
type Share struct {
	Dataset  string `json:"dataset"`
	Protocol string `json:"protocol"`
	Path     string `json:"path"`
	Name     string `json:"name"`
}

// Overview reads pools, datasets, disks and alerts that are not dismissed.
func (s *Session) Overview(ctx context.Context) (Overview, error) {
	// ref: 893d1f99f86f
	out := Overview{}
	var alerts []Alert
	for _, q := range []struct {
		method string
		into   any
	}{{"pool.query", &out.Pools}, {"pool.dataset.query", &out.Datasets}, {"disk.query", &out.Disks}, {"alert.list", &alerts}} {
		if err := s.Call(ctx, q.into, q.method); err != nil {
			return Overview{}, err
		}
	}
	out.Alerts = []Alert{}
	for _, a := range alerts {
		if !a.Dismissed {
			out.Alerts = append(out.Alerts, a)
		}
	}
	return out, nil
}

var datasetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)+$`)

// CheckShare validates a new dataset path (pool/name) and protocol.
func CheckShare(dataset, protocol string) error {
	if !datasetName.MatchString(dataset) {
		return fmt.Errorf("%w: dataset must look like pool/name", ErrInvalid)
	}
	if protocol != ProtocolNFS && protocol != ProtocolSMB {
		return fmt.Errorf("%w: protocol must be nfs or smb", ErrInvalid)
	}
	return nil
}

// CreateShare makes a new dataset and shares it. It never reuses an existing dataset.
func (s *Session) CreateShare(ctx context.Context, dataset, protocol string) (Share, error) {
	if err := CheckShare(dataset, protocol); err != nil {
		return Share{}, err
	}
	if err := s.Call(ctx, nil, "pool.dataset.create", map[string]any{"name": dataset}); err != nil {
		return Share{}, err
	}
	out := Share{Dataset: dataset, Protocol: protocol, Path: "/mnt/" + dataset, Name: dataset[strings.LastIndex(dataset, "/")+1:]}
	method, args := "sharing.nfs.create", map[string]any{"path": out.Path}
	if protocol == ProtocolSMB {
		method, args = "sharing.smb.create", map[string]any{"path": out.Path, "name": out.Name}
	}
	if err := s.Call(ctx, nil, method, args); err != nil {
		return out, fmt.Errorf("dataset %s was created but the share failed: %w", dataset, err)
	}
	return out, nil
}
