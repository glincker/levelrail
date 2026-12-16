package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/iac"
)

// proxySettingsMap is the saved proxy settings in the shape the document renderer reads.
func proxySettingsMap(s apiclient.ProxyIntegrationSettings) map[string]string {
	// ref: e2deec06df4b
	return map[string]string{
		"integration": s.Integration, "dynamic_dir": s.DynamicDir, "entrypoint_http": s.EntrypointHTTP,
		"entrypoint_https": s.EntrypointHTTPS, "cert_resolver": s.CertResolver, "upstream_host": s.UpstreamHost,
		"container": s.Container, "cert_dir": s.CertDir, "webroot": s.Webroot,
	}
}

// runProxyExport prints the managed proxy as a ProxyIntegration document, ready for apply.
func runProxyExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy export", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, proxyUsage(prog)); fs.PrintDefaults() }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetProxyIntegration(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy export: %w", err))
	}
	doc, err := iac.RenderProxyDocument(proxySettingsMap(res.Settings))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy export: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"document": doc}, func() { _, _ = fmt.Fprint(stdout, doc) })
}
