package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
)

func scanVEXUsage(prog string) string {
	// ref: 7a93d0f3564e
	return fmt.Sprintf(`Usage:
  %[1]s apps scan exceptions export <app> [--status affected|not_affected] [--product PURL]

Writes the live exceptions of one app as an OpenVEX document; expired ones are
left out. The default status is affected (risk accepted). Use not_affected only
when the reasons show the code cannot be exploited. Set --product to the package
URL your scanner uses for the image.
%[2]s`, prog, commonFlagsHelp)
}

func runScanExceptionsExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var status, product string
	c, code, ok := parseCLICall(prog, "apps scan exceptions export", scanVEXUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&status, "status", "", "affected (default) or not_affected")
		fs.StringVar(&product, "product", "", "package URL the statements apply to")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one app name")
	}
	doc, err := c.client.GetScanExceptionsVEX(context.Background(), c.fs.Arg(0), status, product)
	if err != nil {
		return c.fail(fmt.Errorf("apps scan exceptions export for %q: %w", c.fs.Arg(0), err))
	}
	return c.render(doc, func() {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(doc)
	})
}
