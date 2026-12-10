package hwhealth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Disk is what SMART said about one block device. A nil field was not reported,
// and Unavailable says why a disk has no data at all.
type Disk struct {
	Name        string
	Passed      *bool
	Reallocated *int64
	Pending     *int64
	MediaErrors *int64
	PercentUsed *int64
	Celsius     *int64
	Unavailable string
}

// SMART is the disk part of a read. Unavailable says why no disk was asked.
type SMART struct {
	Disks       []Disk
	Unavailable string
}

const (
	reasonNoTool       = "smartctl is not installed (package smartmontools, which Levelrail does not install for you)"
	reasonNotLinux     = "disk SMART is only read on Linux"
	reasonNoDisks      = "no fixed SATA or NVMe disk is visible (usual on virtual servers)"
	reasonPermission   = "permission denied, reading SMART needs root"
	reasonAsleep       = "asleep, not woken for this check"
	reasonUnreadable   = "smartctl returned no readable output (version 7.0 or newer is needed)"
	reasonNoData       = "the device reports no SMART data"
	reasonDidNotAnswer = "smartctl did not answer in time"
)

const (
	ataReallocatedSectors = 5
	ataPendingSectors     = 197
)

var physicalDisk = regexp.MustCompile(`^(sd[a-z]{1,3}|hd[a-z]|nvme[0-9]{1,4}n[0-9]{1,4})$`)

// physicalDisks lists fixed disks below root. Only names matching the pattern
// are ever passed to smartctl.
func physicalDisks(root string) []string {
	// ref: 823c5acf5b85
	entries, err := os.ReadDir(filepath.Join(root, "sys/block"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !physicalDisk.MatchString(e.Name()) {
			continue
		}
		if n, ok := readInt(filepath.Join(root, "sys/block", e.Name(), "removable")); ok && n == 1 {
			continue
		}
		out = append(out, e.Name())
	}
	return out
}

type smartctlOutput struct {
	Smartctl struct {
		Messages []struct {
			String string `json:"string"`
		} `json:"messages"`
	} `json:"smartctl"`
	SmartStatus *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current *int64 `json:"current"`
	} `json:"temperature"`
	ATA *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value *int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *struct {
		MediaErrors *int64 `json:"media_errors"`
		PercentUsed *int64 `json:"percentage_used"`
		Temperature *int64 `json:"temperature"`
	} `json:"nvme_smart_health_information_log"`
}

// parseSMART reads one `smartctl --json` document. smartctl encodes findings in
// its exit status, so the document is judged on its own.
func parseSMART(name string, raw []byte) Disk {
	var out smartctlOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return Disk{Name: name, Unavailable: reasonUnreadable}
	}
	d := Disk{Name: name}
	if out.SmartStatus != nil {
		d.Passed = out.SmartStatus.Passed
	}
	if out.Temperature != nil {
		d.Celsius = out.Temperature.Current
	}
	if out.ATA != nil {
		for _, a := range out.ATA.Table {
			switch a.ID {
			case ataReallocatedSectors:
				d.Reallocated = a.Raw.Value
			case ataPendingSectors:
				d.Pending = a.Raw.Value
			}
		}
	}
	if n := out.NVMe; n != nil {
		d.MediaErrors, d.PercentUsed = n.MediaErrors, n.PercentUsed
		if d.Celsius == nil {
			d.Celsius = n.Temperature
		}
	}
	if d.Passed != nil || d.Reallocated != nil || d.Pending != nil || d.MediaErrors != nil || d.PercentUsed != nil {
		return d
	}
	d.Unavailable = reasonNoData
	for _, m := range out.Smartctl.Messages {
		switch text := strings.ToLower(m.String); {
		case strings.Contains(text, "permission denied"), strings.Contains(text, "operation not permitted"):
			d.Unavailable = reasonPermission
		case strings.Contains(text, "standby"), strings.Contains(text, "sleep mode"):
			d.Unavailable = reasonAsleep
		}
	}
	return d
}
