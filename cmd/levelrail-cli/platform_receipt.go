package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runPlatformReceipt implements "platform-receipt".
func runPlatformReceipt(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 34a64beb9fb2
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "platform-receipt", "print the result as JSON to stdout and nothing else", stderr)
	days := fs.Int("days", 7, "window length in days, 1 to 30")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s platform-receipt [flags]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	receipt, err := client.GetPlatformReceipt(context.Background(), *days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("platform receipt: %w", err))
	}
	return writeResult(stdout, stderr, of, receipt, func() {
		printPlatformReceipt(stdout, receipt)
	})
}

func receiptText(status, value string) string {
	switch status {
	case apiclient.ReceiptNotMeasured:
		return notMeasured
	case apiclient.ReceiptAtLeast:
		return "at least " + value
	}
	return value
}

func receiptDuration(seconds int64) string {
	return (time.Duration(seconds) * time.Second).String()
}

func printPlatformReceipt(out io.Writer, r apiclient.PlatformReceipt) {
	memory := notMeasured
	if v := r.IdleSleep.MemoryGiBHours; v != nil {
		memory = receiptText(r.IdleSleep.Status, fmt.Sprintf("%.1f GiB-hours (%s of the time asleep had a sample)", *v, receiptDuration(r.IdleSleep.MeasuredSeconds)))
	}
	wakeTime := notMeasured
	if p50, p95 := r.Wakes.P50Ms, r.Wakes.P95Ms; p50 != nil && p95 != nil {
		wakeTime = fmt.Sprintf("p50 %d ms, p95 %d ms over %d timed wakes", *p50, *p95, r.Wakes.Timed)
	}
	count := func(c apiclient.ReceiptCount) string { return receiptText(c.Status, strconv.Itoa(c.Count)) }

	_, _ = fmt.Fprintf(out, "%s to %s\n", r.From.Format(time.DateOnly), r.To.Format(time.DateOnly))
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	for _, row := range [][2]string{
		{"Idle sleeps", receiptText(r.IdleSleep.Status, strconv.Itoa(r.IdleSleep.Sleeps))},
		{"Time asleep", receiptText(r.IdleSleep.Status, receiptDuration(r.IdleSleep.AsleepSeconds))},
		{"Memory not held while asleep", memory},
		{"Wakes on demand", receiptText(r.Wakes.Status, fmt.Sprintf("%d (%d failed)", r.Wakes.Wakes, r.Wakes.Failed))},
		{"Wake time", wakeTime},
		{"Restarts after failed health checks", count(r.UnhealthyRestarts)},
		{"Restarts of stopped containers", count(r.StoppedRestarts)},
		{"Automatic rollbacks", count(r.AutoRollbacks)},
		{"Backups proven by restore", count(r.RestoreProvenBackups)},
		{"Requests served on wake", count(r.RequestsServedOnWake)},
	} {
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", row[0], row[1])
	}
	_ = tw.Flush()
}
