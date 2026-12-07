package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runCertsCT(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9445712938bf
	label := "certs ct"
	usage := fmt.Sprintf("Usage:\n  %s %s [--run] [flags]\n\nCertificates in public Certificate Transparency logs for your domains that this server did not issue. --run checks now (root ability).\n\nFlags:\n  --run   run the check now\n%s", prog, label, commonFlagsHelp)
	var run bool
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&run, "run", false, "run the check now")
	})
	if !ok {
		return code
	}
	var (
		st  = c.client.GetCTWatch
		err error
	)
	if run {
		st = c.client.RunCTWatch
	}
	s, err := st(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("certificate transparency watch: %w", err))
	}
	return c.render(s, func() {
		if !s.Enabled {
			_, _ = fmt.Fprintln(stdout, "off (set the runtime setting ct_watch.enabled to turn it on)")
			return
		}
		last := "never"
		if s.LastRun != nil {
			last = s.LastRun.Format("2006-01-02 15:04")
		}
		_, _ = fmt.Fprintf(stdout, "on, every %s, last run %s, %d domains checked\n", s.Interval, last, s.Checked)
		if s.LastError != "" {
			_, _ = fmt.Fprintf(stdout, "last error: %s\n", s.LastError)
		}
		for _, f := range s.Findings {
			_, _ = fmt.Fprintf(stdout, "unknown  %s  serial %s  issuer %s  from %s\n", f.Domain, f.Serial, f.Issuer, f.NotBefore.Format("2006-01-02"))
		}
		if len(s.Findings) == 0 {
			_, _ = fmt.Fprintln(stdout, "no unknown certificates")
		}
	})
}
