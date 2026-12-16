package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

const scanGateFailureKey = "supply_chain.gate_on_scan_failure"

func supplyChainUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s supply-chain gate show
  %[1]s supply-chain gate set open|closed [--yes]
  %[1]s supply-chain search <package|advisory-id> [--version V]
  %[1]s supply-chain policy get|set <project-id> [off|warn|enforce|inherit]

search finds the running apps that ship a package or advisory. gate controls what the scan gate does when a scan cannot finish (scanner error, timeout
or unreadable report). open lets the release through. closed blocks it for apps
whose gate is block_on_critical or block_on_high. The change applies at once.
%[2]s`, prog, commonFlagsHelp)
}

type scanGateResult struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Source  string `json:"source"`
	Changed bool   `json:"changed"`
}

func runSupplyChain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, supplyChainUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, supplyChainUsage(prog))
		return exitOK
	case "search":
		return runSupplyChainSearch(prog, args[1:], stdout, stderr, lookupEnv)
	case "policy":
		return runSupplyChainPolicy(prog, args[1:], stdout, stderr, lookupEnv)
	case "gate":
		if len(args) < 2 {
			_, _ = fmt.Fprint(stderr, supplyChainUsage(prog))
			return exitUsage
		}
		switch args[1] {
		case "show":
			return runSupplyChainGateShow(prog, args[2:], stdout, stderr, lookupEnv)
		case "set":
			return runSupplyChainGateSet(prog, args[2:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown supply-chain subcommand %q\n\n%s", prog, args[0], supplyChainUsage(prog))
	return exitUsage
}

func gateValue(s apiclient.RuntimeSettingResource) string {
	if v, ok := s.Value.(string); ok {
		return asciiOnly(v)
	}
	return asciiOnly(fmt.Sprint(s.Value))
}

func gateMeaning(v string) string {
	if v == "closed" {
		return "deploys of block_on_critical and block_on_high apps are blocked when the scan fails"
	}
	return "a release goes through when the scan fails"
}

func printScanGate(out io.Writer, r scanGateResult, note string) {
	_, _ = fmt.Fprintf(out, "%s: %s (source: %s)\n", r.Key, r.Value, r.Source)
	_, _ = fmt.Fprintf(out, "meaning: %s\n", gateMeaning(r.Value))
	if note != "" {
		_, _ = fmt.Fprintln(out, note)
	}
}

func runSupplyChainGateShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "supply-chain gate show", supplyChainUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 0 {
		return c.invalid("supply-chain gate show takes no arguments")
	}
	cur, err := c.client.GetRuntimeSetting(context.Background(), scanGateFailureKey)
	if err != nil {
		return c.fail(fmt.Errorf("supply-chain gate show: %w", err))
	}
	res := scanGateResult{Key: cur.Key, Value: gateValue(cur), Source: asciiOnly(cur.Source)}
	return c.render(res, func() { printScanGate(stdout, res, "") })
}

func runSupplyChainGateSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	c, code, ok := parseCLICall(prog, "supply-chain gate set", supplyChainUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "skip the confirmation")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 || (c.fs.Arg(0) != "open" && c.fs.Arg(0) != "closed") {
		return c.invalid("expected open or closed")
	}
	want := c.fs.Arg(0)
	ctx := context.Background()
	cur, err := c.client.GetRuntimeSetting(ctx, scanGateFailureKey)
	if err != nil {
		return c.fail(fmt.Errorf("supply-chain gate set: %w", err))
	}
	if gateValue(cur) == want {
		res := scanGateResult{Key: cur.Key, Value: want, Source: asciiOnly(cur.Source)}
		return c.render(res, func() { printScanGate(stdout, res, "already "+want+", nothing changed") })
	}
	q := "Set the scan gate to open: a release goes through when the scan fails"
	if want == "closed" {
		q = "Set the scan gate to closed: deploys of block_on_critical and block_on_high apps are blocked when the scan fails, so a scanner or registry outage stops them"
	}
	if err := confirmAction(stdinSource, stderr, q, yes, "--yes"); err != nil {
		return c.fail(err)
	}
	// Opening weakens the gate, so only that direction carries the weakening confirmation.
	upd, err := c.client.PutRuntimeSetting(ctx, scanGateFailureKey, apiclient.RuntimeSettingWrite{Value: want, ConfirmWeakening: want == "open" && cur.Risk == runtimeRiskWeakensSecurity})
	if err != nil {
		return c.fail(fmt.Errorf("supply-chain gate set %s: %w", want, err))
	}
	res := scanGateResult{Key: upd.Key, Value: gateValue(upd), Source: asciiOnly(upd.Source), Changed: true}
	return c.render(res, func() { printScanGate(stdout, res, "applied live") })
}
