package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

const vmDiskFull = 100

// vmNext is the command that fixes what status shows, or "" when nothing needs doing.
func vmNext(r vmStatusReport) string {
	// ref: b8341dcd9b36
	if r.Operation != "" || r.SetupIncomplete {
		return ""
	}
	switch r.State {
	case "stopped", "broken":
		return "`" + cliProg + " vm start`"
	case "not created":
		return "`" + cliProg + " vm init`"
	}
	if used, ok := dfUsedPercent(r.DiskUsage); ok && diskNeedsAttention(used) {
		// Always the local profile, so a cleanup never runs against another server.
		gc := "`" + cliProg + " disk gc --apply --profile " + apiclient.LocalProfile + "`"
		if !hasLocalProfile() {
			gc = "`" + cliProg + " vm login`, then " + gc
		}
		return fmt.Sprintf("disk is %d%% full: %s, then `%s vm set disk N` (N above %d) if it stays full", used, gc, cliProg, r.DiskGiB)
	}
	return ""
}

var hasLocalProfile = func() bool {
	c, err := readCredentialsFile(cliProg, apiclient.LocalProfile)
	return err == nil && c.APIURL != ""
}

// dfUsedPercent reads the trailing Use% value of the collapsed df output.
func dfUsedPercent(usage string) (int, bool) {
	fields := strings.Fields(usage)
	if len(fields) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(fields[len(fields)-1], "%"))
	if err != nil || n < 0 || n > vmDiskFull {
		return 0, false
	}
	return n, true
}

// diskNeedsAttention asks the attention list, so both use one threshold.
func diskNeedsAttention(used int) bool {
	items := attention.Build(attention.Input{Status: apiclient.SystemStatusResource{DataDirTotalBytes: vmDiskFull, DataDirFreeBytes: int64(vmDiskFull - used)}})
	for _, it := range items {
		if it.Kind == "disk" {
			return true
		}
	}
	return false
}

// dfValues drops the header df prints, leaving used, size and percent.
func dfValues(out string) string {
	f := strings.Fields(out)
	return strings.Join(f[max(len(f)-3, 0):], " ")
}

func diskLine(usage string) string {
	f := strings.Fields(usage)
	if len(f) != 3 {
		return usage
	}
	return f[0] + " of " + f[1] + " used (" + f[2] + ")"
}
