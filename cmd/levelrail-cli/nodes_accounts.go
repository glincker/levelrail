package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesAccounts implements "nodes accounts".
func runNodesAccounts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3bd70f90d486
	const label = "nodes accounts"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	user := fs.String("user", "", "account for --remove-key or --lock")
	removeKey := fs.String("remove-key", "", "remove the key with this fingerprint")
	lock := fs.Bool("lock", false, "lock the account")
	confirm := fs.String("confirm", "", "keep a pending removal by id, after checking you can still log in")
	revert := fs.String("revert", "", "put a pending removal back by id")
	otp := fs.String("otp", "", "authenticator code, needed by --remove-key and --lock")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes accounts <node-id> [flags]\n\nLists logins and SSH key fingerprints. Removals revert unless confirmed.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fs.Usage()
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var action apiclient.AccountAction
	switch {
	case *removeKey != "":
		action = apiclient.AccountAction{Action: "remove_key", Username: *user, Fingerprint: *removeKey}
	case *lock:
		action = apiclient.AccountAction{Action: "lock", Username: *user}
	case *confirm != "":
		action = apiclient.AccountAction{Action: "confirm", UndoID: *confirm}
	case *revert != "":
		action = apiclient.AccountAction{Action: "revert", UndoID: *revert}
	}
	var res apiclient.ServerAccounts
	var err error
	if action.Action != "" {
		res, err = client.ActOnServerAccount(apiclient.WithStepUpOTP(ctx, *otp), args[0], action)
		err = stepUpHint(err)
	} else {
		res, err = client.ListServerAccounts(ctx, args[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintln(stdout, "login review works on the control plane server only")
			return
		}
		for _, a := range res.Accounts {
			_, _ = fmt.Fprintf(stdout, "%s (uid %d, admin %t, first seen %s)\n", a.Name, a.UID, a.Admin, a.FirstSeen)
			for _, k := range a.Keys {
				_, _ = fmt.Fprintf(stdout, "  %s %s %s (first seen %s)\n", k.Type, k.Fingerprint, k.Comment, k.FirstSeen)
			}
		}
		for _, p := range res.Pending {
			_, _ = fmt.Fprintf(stdout, "pending %s on %s reverts at %s unless you run --confirm %s\n", p.Kind, p.Username, p.Deadline, p.ID)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
