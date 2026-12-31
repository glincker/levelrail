package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/apiclient"
)

const pendingRecordTTL = 300

// runDomainsDNSPending prints, as one zone style block, the records every domain that does not resolve here still needs.
func runDomainsDNSPending(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var pending bool
	workers := checkAllWorkersDefault
	timeout := checkAllTimeoutDefault
	usage := fmt.Sprintf("Usage:\n  %s domains dns list --pending [--workers N] [--timeout 30s] [flags]\n\nPrints the DNS records every domain that does not reach this server still needs. Ready domains are left out.\n%s", prog, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, "domains dns list", usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&pending, "pending", false, "records still needed by domains that are not ready")
		fs.IntVar(&workers, "workers", checkAllWorkersDefault, "domains checked at the same time")
		fs.DurationVar(&timeout, "timeout", checkAllTimeoutDefault, "time allowed per domain")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() > 0 {
		return c.invalid("--pending takes no app or domain")
	}
	if workers < 1 || timeout <= 0 {
		return c.invalid("--workers and --timeout must be positive")
	}
	domains, err := c.client.ListDomains(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("list domains: %w", err))
	}
	var names []string
	for _, d := range domains {
		if !d.Automatic {
			names = append(names, strings.ToLower(d.Domain))
		}
	}
	slices.Sort(names)
	reports := make([]apiclient.DomainDoctorReport, len(names))
	errs := make([]error, len(names))
	slots := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			reports[i], errs[i] = c.client.DomainDiagnose(ctx, name)
		}()
	}
	wg.Wait()
	records := []apiclient.DoctorRecord{}
	exit := exitOK
	for i, rep := range reports {
		if errs[i] != nil {
			_, _ = fmt.Fprintf(stderr, "%s: check failed: %v\n", names[i], errs[i])
			exit = exitCheckFailed
			continue
		}
		if dnsPending(rep) {
			records = append(records, rep.Records...)
		}
	}
	if code := c.render(records, func() {
		if len(records) == 0 {
			_, _ = fmt.Fprintln(stderr, "no pending dns records")
			return
		}
		for _, r := range records {
			_, _ = fmt.Fprintln(stdout, zoneLine(r, pendingRecordTTL))
		}
	}); code != exitOK {
		return code
	}
	return exit
}

func dnsPending(rep apiclient.DomainDoctorReport) bool {
	for _, c := range rep.Checks {
		if c.State == "fail" && strings.HasPrefix(c.ID, "dns.") {
			return true
		}
	}
	return false
}

func zoneLine(r apiclient.DoctorRecord, ttl int) string {
	value := r.Value
	if r.Type == "CNAME" {
		value = strings.TrimSuffix(value, ".") + "."
	}
	return fmt.Sprintf("%s.\t%d\tIN\t%s\t%s", strings.TrimSuffix(r.Name, "."), ttl, r.Type, value)
}
