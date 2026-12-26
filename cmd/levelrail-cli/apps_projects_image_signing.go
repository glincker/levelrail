package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsProjectsImageSigning(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f3e5f762fbdf
	if len(args) == 0 || (args[0] != "get" && args[0] != "set" && args[0] != "verify") {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s projects image-signing get <project>\n  %[1]s projects image-signing set <project> [--mode off|warn|enforce] [--key-file PEM]...\n  %[1]s projects image-signing verify <project> <image>\n", prog)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "projects image-signing "+sub, "print as JSON", stderr)
	var mode string
	var keyFiles stringList
	if sub == "set" {
		fs.StringVar(&mode, "mode", "", "off, warn, enforce, or empty to follow the instance default")
		fs.Var(&keyFiles, "key-file", "PEM public key file, repeat for more keys; \"none\" clears the keys, omit to keep them")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want := 1
	if sub == "verify" {
		want = 2
	}
	if len(fs.Args()) != want {
		_, _ = fmt.Fprintf(stderr, "%s: projects image-signing %s needs %d argument(s)\n", prog, sub, want)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	project := resolveProjectID(client, fs.Args()[0])
	if sub == "verify" {
		out, err := client.VerifyImageSigning(ctx, project, fs.Args()[1])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("image signing verify: %w", err))
		}
		return renderImageSigning(stdout, stderr, of, out, func() {
			if out.Verified {
				_, _ = fmt.Fprintf(stdout, "verified %s with key %s\n", out.Digest, out.KeyFingerprint)
				return
			}
			_, _ = fmt.Fprintf(stdout, "not verified (%s): %s\n", out.Reason, out.Detail)
		})
	}
	var (
		out apiclient.ImageSigning
		err error
	)
	if sub == "get" {
		out, err = client.GetImageSigning(ctx, project)
	} else {
		keys := make([]string, 0, len(keyFiles))
		// The PUT replaces the policy, so keep the stored mode or keys not passed.
		if anyUnset(fs, "mode", "key-file") {
			cur, gerr := client.GetImageSigning(ctx, project)
			if gerr != nil && !isAPINotFound(gerr) {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("read image signing: %w", gerr))
			}
			if !flagWasSet(fs, "mode") {
				mode = cur.Mode
			}
			if !flagWasSet(fs, "key-file") {
				for _, k := range cur.Keys {
					keys = append(keys, k.PEM)
				}
			}
		}
		if len(keyFiles) == 1 && keyFiles[0] == "none" {
			keyFiles = nil
		}
		for _, f := range keyFiles {
			raw, rerr := os.ReadFile(f) //nolint:gosec // operator named key file
			if rerr != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("read key file: %w", rerr))
			}
			keys = append(keys, string(raw))
		}
		out, err = client.PutImageSigning(ctx, project, apiclient.PutImageSigningRequest{Mode: mode, Keys: keys})
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("image signing %s: %w", sub, err))
	}
	return renderImageSigning(stdout, stderr, of, out, func() {
		_, _ = fmt.Fprintf(stdout, "mode=%q effective=%s keys=%d\n", out.Mode, out.EffectiveMode, len(out.Keys))
		for _, k := range out.Keys {
			_, _ = fmt.Fprintf(stdout, "  %s\n", k.Fingerprint)
		}
	})
}

func renderImageSigning(stdout, stderr io.Writer, of outputFlags, v any, human func()) int {
	if err := renderResult(stdout, of.Format, of.Query, v, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
