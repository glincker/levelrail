package gpu

import (
	"context"
	"encoding/csv"
	"strconv"
	"strings"
)

// Reading is one GPU's live values.
type Reading struct {
	Index                                                      int
	Name                                                       string
	UtilizationPercent, VRAMUsedMiB, VRAMTotalMiB, TempCelsius float64
}

// Process is one compute process holding VRAM.
type Process struct {
	PID     int
	VRAMMiB float64
}

func queryCSV(ctx context.Context, r Runner, args ...string) ([][]string, bool) {
	// ref: b172c270dac7
	out, err := r.Run(ctx, "nvidia-smi", args...)
	if err != nil {
		return nil, false
	}
	cr := csv.NewReader(strings.NewReader(string(out)))
	cr.TrimLeadingSpace = true
	rows, err := cr.ReadAll()
	return rows, err == nil
}

// Readings returns nil on a host without a working nvidia-smi. A value the card does not report stays 0.
func Readings(ctx context.Context, r Runner) []Reading {
	rows, ok := queryCSV(ctx, r, "--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu", "--format=csv,noheader,nounits")
	if !ok {
		return nil
	}
	var out []Reading
	for _, f := range rows {
		if len(f) != 6 {
			continue
		}
		n := func(i int) float64 { v, _ := strconv.ParseFloat(strings.TrimSpace(f[i]), 64); return v }
		out = append(out, Reading{Index: int(n(0)), Name: strings.TrimSpace(f[1]), UtilizationPercent: n(2), VRAMUsedMiB: n(3), VRAMTotalMiB: n(4), TempCelsius: n(5)})
	}
	return out
}

// Processes lists the compute processes using VRAM.
func Processes(ctx context.Context, r Runner) []Process {
	rows, ok := queryCSV(ctx, r, "--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits")
	if !ok {
		return nil
	}
	var out []Process
	for _, f := range rows {
		if len(f) != 2 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(f[0]))
		if err != nil {
			continue
		}
		mib, _ := strconv.ParseFloat(strings.TrimSpace(f[1]), 64)
		out = append(out, Process{PID: pid, VRAMMiB: mib})
	}
	return out
}
