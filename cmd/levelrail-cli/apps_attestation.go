package main

import (
	"context"
	"fmt"
	"io"
)

// runAppsAttestation implements "apps attestation <name> [--build ID] [--verify] [--json]".
func runAppsAttestation(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5e6c62d1c7a9
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps attestation", "print the attestation as JSON", stderr)
	var buildID string
	var verify bool
	fs.StringVar(&buildID, "build", "latest", "build (deploy attempt) id, default the newest build with an image digest")
	fs.BoolVar(&verify, "verify", false, "check the signature and the image digest, exit 7 when either fails")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAttestationUsage(prog)) }

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps attestation", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	if !verify {
		data, err := client.DownloadBuildAttestation(ctx, name, buildID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get attestation of app %q: %w", name, err))
		}
		_, _ = stdout.Write(data)
		_, _ = fmt.Fprintln(stdout)
		return exitOK
	}
	att, err := client.GetBuildAttestation(ctx, name, buildID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("verify attestation of app %q: %w", name, err))
	}
	v := att.Verification
	if rerr := renderResult(stdout, of.Format, of.Query, att, func() {
		_, _ = fmt.Fprintf(stdout, "build %s: %s (key %s)\n", att.BuildID, v.Status, v.KeyID)
		_, _ = fmt.Fprintf(stdout, "attested digest %s, image digest %s, match=%v, running=%v\n", v.SubjectDigest, v.ImageDigest, v.DigestMatch, v.Running)
		if v.Reason != "" {
			_, _ = fmt.Fprintf(stdout, "reason: %s\n", v.Reason)
		}
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	if v.Status != "verified" || !v.DigestMatch {
		return exitDeployNotHealthy
	}
	return exitOK
}

func appsAttestationUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps attestation <name> [--build ID] [--verify] [--json] [flags]

Prints the signed build attestation: an in-toto statement with SLSA provenance
in a DSSE envelope, signed with the instance key. With --verify the server checks
the signature against the instance public key and the attested digest against
the build image, and the command exits 7 when either fails.

Flags:
  --build string        build (deploy attempt) id (default "latest", the newest build with a digest)
  --verify              check signature and digest instead of printing the envelope
  --json                print as JSON
  --token string        API token (default: %[2]s env var, then the credentials file)
  --api-url string      control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string      named credentials profile to read (overrides APP_PROFILE, default "default")
  -h, --help            show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
