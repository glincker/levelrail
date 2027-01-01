package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/leftovers"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
	"github.com/glincker/levelrail/internal/vmruntime/osupdates"
	"github.com/glincker/levelrail/internal/vmruntime/shareaccess"
	"github.com/glincker/levelrail/internal/vmruntime/sizeadvice"
	"github.com/glincker/levelrail/internal/vmruntime/speedcheck"
	"github.com/glincker/levelrail/internal/vmruntime/vmtop"
	"github.com/glincker/levelrail/kit/diskspace"
)

const (
	envVMQueryTimeout = "APP_VM_QUERY_TIMEOUT"
	defVMQueryTimeout = time.Minute

	envVMShareCheckTimeout = "APP_VM_SHARE_CHECK_TIMEOUT"
	defVMShareCheckTimeout = 15 * time.Second

	envVMSpeedFiles   = "APP_VM_SPEED_FILES"
	envVMSpeedHost    = "APP_VM_SPEED_HOST"
	envVMSpeedURL     = "APP_VM_SPEED_URL"
	envVMSpeedRatio   = "APP_VM_SPEED_RATIO"
	envVMSpeedFloor   = "APP_VM_SPEED_FLOOR"
	envVMSpeedTimeout = "APP_VM_SPEED_TIMEOUT"
	defVMSpeedFiles   = 500
	defVMSpeedHost    = "github.com"
	defVMSpeedURL     = "https://github.com"
	defVMSpeedRatio   = 3
	defVMSpeedFloor   = 200 * time.Millisecond
	defVMSpeedTimeout = time.Minute

	envVMLogMaxBytes = "APP_VM_LOG_MAX_BYTES"
	defVMLogMaxBytes = 1 << 20

	envMemAdviceWindow      = "APP_VM_MEMORY_ADVICE_WINDOW"
	envMemAdviceMinReadings = "APP_VM_MEMORY_ADVICE_MIN_READINGS"
	envMemAdviceLowPercent  = "APP_VM_MEMORY_ADVICE_LOW_PERCENT"
	envMemAdviceStep        = "APP_VM_MEMORY_ADVICE_STEP_MIB"
	envMemAdviceMin         = "APP_VM_MEMORY_ADVICE_MIN_MIB"
	defMemAdviceWindow      = 7 * 24 * time.Hour
	defMemAdviceMinReadings = 10
	defMemAdviceLowPercent  = 40
	defMemAdviceStep        = 1024
	defMemAdviceMin         = 2048

	vmMemoryHistory = "memory-history.json"

	envMemHistoryInterval = "APP_VM_MEMORY_HISTORY_INTERVAL"
	defMemHistoryInterval = 10 * time.Minute
	envMemHistoryMax      = "APP_VM_MEMORY_HISTORY_MAX"
	defMemHistoryMax      = 1008
)

func (e *vmEnv) guestPlain(ctx context.Context, argv ...string) ([]byte, error) {
	// ref: 298c2cdd9203
	return e.runner.Run(ctx, append([]string{"shell", vmInstance, "--"}, argv...)...)
}

func (e *vmEnv) top(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, durationEnv(lookupEnv, envVMQueryTimeout, defVMQueryTimeout))
	defer cancel()
	stats, err := e.guestRunner(ctx, vmtop.StatsCommand...)
	if err != nil {
		return fmt.Errorf("read container use: %w", err)
	}
	names, err := e.guestRunner(ctx, vmtop.NamesCommand...)
	if err != nil {
		return fmt.Errorf("read container names: %w", err)
	}
	var server *vmtop.Usage
	// The server is not a container; a failed reading just leaves its row out. Its processor time is
	// read twice, since ps only gives the average since it started.
	const script = `p=$(systemctl show "$1" -p MainPID --value); [ "$p" -gt 0 ] || exit 1
awk '{print $14+$15}' "/proc/$p/stat"; sleep 1; awk '{print $14+$15}' "/proc/$p/stat"; getconf CLK_TCK; ps -o rss= -p "$p"`
	if out, err := e.guestPlain(ctx, "sh", "-c", script, "sh", vmGuestUnit); err == nil {
		server = vmtop.ParseServer(string(out))
	}
	rows := vmtop.Rank(stats, names, server)
	if rows == nil {
		rows = []vmtop.Usage{}
	}
	if jsonOut {
		return writeJSONValue(stdout, rows)
	}
	_, _ = fmt.Fprintf(stdout, "%-40s %8s %12s\n", "NAME", "CPU %", "MEMORY MiB")
	for _, r := range rows {
		cpu, mem := fmt.Sprintf("%.1f", r.CPUPercent), fmt.Sprintf("%.0f", r.MemoryMiB)
		if r.CPUUnknown {
			cpu = "-"
		}
		if r.MemoryUnknown {
			mem = "-"
		}
		_, _ = fmt.Fprintf(stdout, "%-40s %8s %12s\n", r.Name, cpu, mem)
	}
	return nil
}

func (e *vmEnv) osUpdates(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, durationEnv(lookupEnv, envVMQueryTimeout, defVMQueryTimeout))
	defer cancel()
	var outs [3][]byte
	for i, argv := range [][]string{osupdates.SimulateCommand, osupdates.AutoCommand, osupdates.RebootCommand} {
		out, err := e.guestRunner(ctx, argv...)
		if err != nil {
			return fmt.Errorf("read update state: %w", err)
		}
		outs[i] = out
	}
	s := osupdates.Parse(outs[0], outs[1], outs[2])
	if jsonOut {
		return writeJSONValue(stdout, s)
	}
	_, _ = fmt.Fprintf(stdout, "Security updates waiting: %d\n", len(s.Security))
	if len(s.Security) > 0 && s.Automatic {
		_, _ = fmt.Fprintf(stdout, "They install by themselves once a day. To apply them now: `%s vm shell`, then `sudo unattended-upgrade`. --json lists them.\n", vmProg())
	}
	_, _ = fmt.Fprintf(stdout, "Automatic security updates: %t\nRestart needed: %t\n", s.Automatic, s.RestartNeed)
	if s.RestartsApps {
		_, _ = fmt.Fprintln(stdout, "Applying them updates Docker, which restarts your apps.")
	}
	return nil
}

func timed(f func() error) (time.Duration, error) {
	start := time.Now()
	err := f()
	return time.Since(start), err
}

func (e *vmEnv) speed(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	count := envInt(lookupEnv, envVMSpeedFiles, defVMSpeedFiles)
	host, url := defVMSpeedHost, defVMSpeedURL
	if v, ok := lookupEnv(envVMSpeedHost); ok && v != "" {
		host = v
	}
	if v, ok := lookupEnv(envVMSpeedURL); ok && v != "" {
		url = v
	}
	// Reaching into the VM has its own cost, which is not the job being measured.
	overhead, err := timed(func() error { _, err := e.guestPlain(ctx, "true"); return err })
	if err != nil {
		return fmt.Errorf("reach the VM: %w", err)
	}
	guestJob := func(argv ...string) speedcheck.Probe {
		return func(ctx context.Context) (time.Duration, error) {
			d, err := timed(func() error { _, err := e.guestPlain(ctx, argv...); return err })
			return max(d-overhead, 0), err
		}
	}
	jobs := []speedcheck.Job{
		{Kind: speedcheck.Write, VM: guestJob(speedcheck.WriteCommand(count)...), Mac: func(ctx context.Context) (time.Duration, error) {
			dir, err := os.MkdirTemp("", "speed-*")
			if err != nil {
				return 0, err
			}
			defer func() { _ = os.RemoveAll(dir) }()
			return timed(func() error { return writeSmallFiles(ctx, dir, count) })
		}},
		{Kind: speedcheck.Lookup, VM: guestJob("getent", "hosts", host), Mac: func(ctx context.Context) (time.Duration, error) {
			return timed(func() error { _, err := net.DefaultResolver.LookupHost(ctx, host); return err })
		}},
		{Kind: speedcheck.Download, VM: guestJob("curl", "-fsSL", "-o", "/dev/null", url), Mac: func(ctx context.Context) (time.Duration, error) {
			return timed(func() error {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
				if err != nil {
					return err
				}
				res, err := netguard.NewClientPrivateNetworks().Do(req)
				if err != nil {
					return err
				}
				defer func() { _ = res.Body.Close() }()
				if res.StatusCode >= http.StatusBadRequest {
					return errors.New(res.Status)
				}
				_, err = io.Copy(io.Discard, res.Body)
				return err
			})
		}},
	}
	results := speedcheck.Run(ctx, jobs, speedcheck.Limits{
		Ratio:   float64(envInt(lookupEnv, envVMSpeedRatio, defVMSpeedRatio)),
		Floor:   durationEnv(lookupEnv, envVMSpeedFloor, defVMSpeedFloor),
		Timeout: durationEnv(lookupEnv, envVMSpeedTimeout, defVMSpeedTimeout),
	})
	if jsonOut {
		return writeJSONValue(stdout, results)
	}
	printSpeed(stdout, results)
	return nil
}

// clean lists unused downloads and removes them only with --yes.
func (e *vmEnv) clean(ctx context.Context, yes, jsonOut bool, stdout io.Writer) error {
	inst, ierr := e.instance(ctx)
	// A failed lookup counts as running.
	stopped := ierr == nil && (inst == nil || inst.Status == "Stopped")
	s, err := e.load()
	// Without readable settings a setup may still need its downloads, so they are kept.
	unfinished := err != nil || s.Rebuilt || s.SetupIncomplete()
	items := leftovers.List(e.dataDir, leftovers.Keep{SetupUnfinished: unfinished, VMStopped: stopped})
	var images []leftovers.Item
	if !unfinished && e.homeDir != "" {
		e.releaseImages()
		images = leftovers.Images(e.dataDir, e.limaCacheDir())
		items = append(items, images...)
	}
	for _, p := range vmStagingPatterns {
		found, _ := filepath.Glob(filepath.Join(e.dataDir, p))
		items = append(items, leftovers.Items(found)...)
	}
	if items == nil {
		items = []leftovers.Item{}
	}
	var old []vmOldData
	var oldErr error
	if ierr == nil && inst != nil && inst.Status == "Running" {
		old, oldErr = e.oldData(ctx)
	}
	if yes {
		if err := leftovers.Remove(items); err != nil {
			return err
		}
		if len(images) > 0 {
			e.releaseImages()
		}
	}
	if jsonOut {
		return writeJSONValue(stdout, struct {
			Removed bool             `json:"removed"`
			Items   []leftovers.Item `json:"items"`
			// Never removed by --yes: these are the way back.
			VMOldData []vmOldData `json:"vm_old_data,omitempty"`
		}{yes, items, old})
	}
	var total int64
	for _, it := range items {
		total += it.Bytes
		_, _ = fmt.Fprintf(stdout, "%s  %s\n", humanBytes(it.Bytes), it.Path)
	}
	switch {
	case len(items) == 0:
		_, _ = fmt.Fprintln(stdout, "Nothing to clean.")
	case yes:
		_, _ = fmt.Fprintf(stdout, "Removed %s.\n", humanBytes(total))
	default:
		_, _ = fmt.Fprintf(stdout, "%s can be freed; add --yes to remove.\n", humanBytes(total))
	}
	if len(images) > 0 {
		_, _ = fmt.Fprintln(stdout, "The setup image is in this list. A later `"+vmProg()+" vm recreate` downloads it again.")
	}
	printOldData(stdout, old, oldErr)
	return nil
}

func (e *vmEnv) limaCacheDir() string { return filepath.Join(e.homeDir, "Library", "Caches", "lima") }

// claimImages is best effort: an unclaimed download is only never offered for removal.
func (e *vmEnv) claimImages(template string) {
	if e.homeDir == "" {
		return
	}
	raw, err := os.ReadFile(template) //nolint:gosec // the template we wrote
	if err != nil {
		return
	}
	_ = leftovers.ClaimImages(e.dataDir, e.limaCacheDir(), raw)
}

// releaseImages is best effort, like claimImages.
func (e *vmEnv) releaseImages() {
	if e.homeDir != "" {
		_ = leftovers.ReleaseMissing(e.dataDir, e.limaCacheDir())
	}
}

func (e *vmEnv) printSetupNeeds(w io.Writer) {
	_, _ = fmt.Fprintf(w, "Setup downloads the guest image (about %d MB) unless it is cached, and the VM uses about %d GB of disk afterwards.", lima.ImageDownloadMiB, lima.SetupUsedGiB)
	if free, err := diskspace.Free(e.dataDir); err == nil {
		_, _ = fmt.Fprintf(w, " Free now: %s.", humanBytes(free))
	}
	_, _ = fmt.Fprintln(w)
}

// printImageCache says what can be given back after setup. Nothing is removed by itself.
func (e *vmEnv) printImageCache(w io.Writer) {
	if e.homeDir == "" {
		return
	}
	var total int64
	for _, it := range leftovers.Images(e.dataDir, e.limaCacheDir()) {
		total += it.Bytes
	}
	if total > 0 {
		_, _ = fmt.Fprintf(w, "The downloaded setup image takes %s on this Mac. `%s vm clean --yes` removes it; a later `vm recreate` downloads it again.\n", humanBytes(total), vmProg())
	}
}

type vmOldData struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Since string `json:"since"`
}

const oldDataScript = `for d in "$1"/replaced-* "$1"/"$2"* "$3"; do if [ -d "$d" ]; then printf '%s\t%s\t%s\n' "$(du -sb -- "$d" | cut -f1)" "$(stat -c %Y -- "$d")" "$d"; fi; done`

// oldData lists copies kept inside the VM. It only reads.
func (e *vmEnv) oldData(ctx context.Context) ([]vmOldData, error) {
	out, err := e.guestRunner(ctx, "sh", "-c", oldDataScript, "sh", vmGuestRoot, vmBackupPrefix, vmGuestData+vmOldSuffix)
	if err != nil {
		return nil, err
	}
	var found []vmOldData
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.SplitN(strings.TrimSpace(line), "\t", 3)
		if len(f) != 3 || !strings.HasPrefix(f[2], vmGuestRoot+"/") {
			continue
		}
		size, serr := strconv.ParseInt(f[0], 10, 64)
		at, terr := strconv.ParseInt(f[1], 10, 64)
		if serr != nil || terr != nil {
			continue
		}
		found = append(found, vmOldData{Path: f[2], Bytes: size, Since: time.Unix(at, 0).UTC().Format("2006-01-02")})
	}
	return found, nil
}

func printOldData(w io.Writer, old []vmOldData, err error) {
	if err != nil {
		_, _ = fmt.Fprintln(w, "Old data in the VM could not be listed.")
		return
	}
	if len(old) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "Old data in the VM (kept as a way back, --yes does not remove it):")
	for _, o := range old {
		_, _ = fmt.Fprintf(w, "  %s  %s  %s\n", humanBytes(o.Bytes), o.Since, o.Path)
	}
	_, _ = fmt.Fprintf(w, "To delete one you no longer need: %s vm shell -- sudo rm -rf PATH\n", vmProg())
}

func vmLogMaxBytes(lookupEnv func(string) (string, bool)) int64 {
	return int64(envInt(lookupEnv, envVMLogMaxBytes, defVMLogMaxBytes))
}

func macEntries(_ context.Context, path string) (int, error) {
	entries, err := os.ReadDir(path)
	return len(entries), err
}

func (e *vmEnv) guestEntries(ctx context.Context, path string) (int, error) {
	out, err := e.guestPlain(ctx, "sudo", "find", path, "-mindepth", "1", "-maxdepth", "1", "-printf", ".")
	if err != nil {
		if msg := err.Error(); strings.Contains(msg, "Permission denied") || strings.Contains(msg, "Operation not permitted") {
			return 0, fs.ErrPermission
		}
		return 0, err
	}
	return len(strings.TrimSpace(string(out))), nil
}

// checkShares warns about folders that are shared but cannot be read. It never fails a start.
func (e *vmEnv) checkShares(ctx context.Context, shares []vmruntime.Share, stdout io.Writer, lookupEnv vmruntime.Lookup) {
	ctx, cancel := context.WithTimeout(ctx, durationEnv(lookupEnv, envVMShareCheckTimeout, defVMShareCheckTimeout))
	defer cancel()
	for _, sh := range shares {
		o, err := shareaccess.Check(ctx, macEntries, e.guestEntries, sh.HostPath, sh.GuestPath)
		if err == nil && o != shareaccess.OK {
			warnShare(stdout, sh.HostPath, o)
		}
	}
}

func warnShare(w io.Writer, path string, o shareaccess.Outcome) {
	_, _ = fmt.Fprintf(w, "warning: the VM cannot read %s. %s\n", path, shareaccess.Advice(o, "the app you ran this from"))
}

// writeByRename never leaves a half written file for a second command to read.
func writeByRename(path string, data []byte) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr != nil || cerr != nil || os.Rename(f.Name(), path) != nil {
		_ = os.Remove(f.Name())
	}
}

// memoryAdvice records one reading and suggests a size from the history. It changes nothing.
func (e *vmEnv) memoryAdvice(meminfo string, sizeMiB int, lookupEnv vmruntime.Lookup) string {
	now := time.Now
	if e.now != nil {
		now = e.now
	}
	r, ok := parseMemoryReading(meminfo, now())
	if !ok {
		return ""
	}
	l := sizeadvice.Limits{
		Window:      durationEnv(lookupEnv, envMemAdviceWindow, defMemAdviceWindow),
		MinReadings: envInt(lookupEnv, envMemAdviceMinReadings, defMemAdviceMinReadings),
		LowPercent:  envInt(lookupEnv, envMemAdviceLowPercent, defMemAdviceLowPercent),
		StepMiB:     envInt(lookupEnv, envMemAdviceStep, defMemAdviceStep),
		MinMiB:      envInt(lookupEnv, envMemAdviceMin, defMemAdviceMin),
		MaxMiB:      max(e.hostMemMiB/2, sizeMiB),
	}
	path := filepath.Join(e.dataDir, vmMemoryHistory)
	var history []sizeadvice.Reading
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // our data dir
		_ = json.Unmarshal(data, &history)
	}
	r.SizeMiB = sizeMiB
	history = sizeadvice.Record(history, r, l.Window, durationEnv(lookupEnv, envMemHistoryInterval, defMemHistoryInterval), envInt(lookupEnv, envMemHistoryMax, defMemHistoryMax))
	// Advice only, so a history that cannot be saved is not an error.
	if data, err := json.Marshal(history); err == nil {
		writeByRename(path, data)
	}
	size, why, ok := sizeadvice.Advise(history, sizeMiB, l, now())
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s; consider `%s vm set memory %d`", why, cliProg, size)
}

func parseMemoryReading(out string, at time.Time) (sizeadvice.Reading, bool) {
	v := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			v[strings.TrimSuffix(f[0], ":")], _ = strconv.Atoi(f[1])
		}
	}
	if v["MemTotal"] == 0 || v["MemAvailable"] == 0 {
		return sizeadvice.Reading{}, false
	}
	return sizeadvice.Reading{At: at, UsedMiB: (v["MemTotal"] - v["MemAvailable"]) / 1024, OOMKills: v["oom_kill"]}, true
}

// writeSmallFiles syncs what it writes, because the job in the VM ends with sync.
func writeSmallFiles(ctx context.Context, dir string, count int) error {
	for i := range count {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(dir, strconv.Itoa(i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // our temporary folder
		if err != nil {
			return err
		}
		_, werr := f.WriteString("x\n")
		if err := errors.Join(werr, syncFile(f), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func printSpeed(w io.Writer, results []speedcheck.Result) {
	const row = "%-20s %-10s %-10s %s\n"
	_, _ = fmt.Fprintf(w, row, "JOB", "MAC", "VM", "RESULT")
	for _, r := range results {
		mac, vm, verdict := r.Mac.Round(time.Millisecond).String(), r.VM.Round(time.Millisecond).String(), "about the same"
		switch {
		case r.Error != "":
			mac, vm, verdict = "-", "-", "failed on the "+r.Error
		case r.Slow != "":
			verdict = "slow on the " + r.Slow
		case r.Kind == speedcheck.Lookup:
			verdict = "not compared"
		}
		_, _ = fmt.Fprintf(w, row, r.Kind, mac, vm, verdict)
	}
}

// startFirstUpgrade applies waiting security updates after the first setup, in the background. It is
// best effort: offline it fails quietly and the daily timer runs it later.
func (e *vmEnv) startFirstUpgrade(ctx context.Context) {
	_, _ = e.guestRunner(ctx, "systemd-run", "--no-block", "--collect", "--unit=lr-first-upgrade", "sh", "-c", "apt-get update && unattended-upgrade")
}
