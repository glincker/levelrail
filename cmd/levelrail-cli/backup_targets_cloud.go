package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envCloudClientSecret = "APP_CLOUD_CLIENT_SECRET" //nolint:gosec // variable name, not a credential
	cloudPollEvery       = 5 * time.Second
)

func runBackupTargetsConnectDrive(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9a8941142c27
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets connect-drive", "print the connected target as JSON to stdout", stderr)
	var req apiclient.CloudConnectRequest
	fs.StringVar(&req.Provider, "provider", "", "gdrive, dropbox or onedrive")
	fs.StringVar(&req.Name, "name", "", "name of the new target")
	fs.StringVar(&req.Folder, "folder", "", "folder name in the drive (default backups)")
	fs.StringVar(&req.ClientID, "client-id", "", "client id of your own OAuth app")
	fs.StringVar(&req.ClientSecret, "client-secret", "", "client secret (default: "+envCloudClientSecret+" env var)")
	fs.StringVar(&req.TargetID, "target-id", "", "reconnect this existing target instead of creating one")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s backup-targets connect-drive --provider gdrive|dropbox|onedrive --name NAME --client-id ID [flags]\n\nSigns in to a cloud drive and connects it as a backup target.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if req.Provider == "" || req.ClientID == "" || (req.Name == "" && req.TargetID == "") {
		fs.Usage()
		return exitUsage
	}
	if req.ClientSecret == "" {
		req.ClientSecret, _ = lookupEnv(envCloudClientSecret)
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	start, err := client.StartCloudConnect(ctx, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start cloud sign-in: %w", err))
	}
	// Instructions go to stderr so --json output stays clean.
	_, _ = fmt.Fprintf(stderr, "Open %s\n", start.URL)
	code := ""
	if start.PasteCode {
		_, _ = fmt.Fprint(stderr, "Paste the code shown there: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return reportError(stdout, stderr, jsonOut, errors.New("no code entered"))
		}
		code = strings.TrimSpace(line)
	} else {
		_, _ = fmt.Fprintf(stderr, "Enter the code %s, then wait here.\n", start.UserCode)
	}

	deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	for {
		st, err := client.FinishCloudConnect(ctx, start.Session, code)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("finish cloud sign-in: %w", err))
		}
		if st.Status == "connected" && st.Target != nil {
			if err := renderResult(stdout, of.Format, of.Query, st.Target, func() {
				_, _ = fmt.Fprintf(stdout, "connected backup target %q (%s)\n", st.Target.Name, st.Target.ID)
			}); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return exitCodeForError(err)
			}
			return exitOK
		}
		if time.Now().After(deadline) {
			return reportError(stdout, stderr, jsonOut, errors.New("the sign-in was not approved in time"))
		}
		time.Sleep(cloudPollEvery)
	}
}
