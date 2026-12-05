package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUsersRole dispatches "users role set <user> <role>" (experimental access-roles).
func runUsersRole(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] != "set" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s users role set <user> <role> [--expires 8h|TIME] [flags]\n", prog)
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users role set", "print the updated user as JSON to stdout and nothing else", stderr)
	var expires string
	fs.StringVar(&expires, "expires", "", "make the role temporary: a duration such as 8h, or an RFC3339 time; the user then returns to the prior role")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s users role set <user> <role> [--expires 8h|TIME] [flags]\n\nAssigns a stored role (id or name) and copies its abilities onto the user.\n--expires makes it temporary and asks for the token owner's password.\nRefused for your own user and when it would remove the last root user.\n"+rolesFlagsHelp, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "users role set", "a user id and a role", 2)
	if !ok {
		return exitUsage
	}
	expiresIn, err := roleExpiresIn(expires, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	role, err := findRole(ctx, client, rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	updated, err := setRoleWithStepUp(ctx, stderr, client, rest[0], apiclient.SetUserRoleRequest{RoleID: role.ID, ExpiresIn: expiresIn})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set role for user %q: %w", rest[0], err))
	}
	if expiresIn != "" && updated.RoleExpiresAt == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("the server did not confirm an expiry for user %q: check their role now", rest[0]))
	}
	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		if updated.RoleExpiresAt != nil {
			_, _ = fmt.Fprintf(stdout, "user %q is %q until %s\n", updated.Email, role.Name, updated.RoleExpiresAt.UTC().Format(time.RFC3339))
			return
		}
		_, _ = fmt.Fprintf(stdout, "user %q is now %q\n", updated.Email, role.Name)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// roleExpiresIn turns --expires (a duration or an RFC3339 time) into the API's duration.
func roleExpiresIn(v string, now time.Time) (string, error) {
	if v == "" {
		return "", nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		at, terr := time.Parse(time.RFC3339, v)
		if terr != nil {
			return "", newValidationError("--expires takes a duration such as 8h or an RFC3339 time")
		}
		d = at.Sub(now).Round(time.Second)
	}
	if d <= 0 {
		return "", newValidationError("--expires must be in the future")
	}
	return d.String(), nil
}

// setRoleWithStepUp asks for the password when the server requires it: always for a
// temporary grant, and for a permanent role that carries root.
func setRoleWithStepUp(ctx context.Context, stderr io.Writer, client *apiclient.Client, userID string, req apiclient.SetUserRoleRequest) (apiclient.UserResource, error) {
	if req.ExpiresIn == "" {
		out, err := client.SetUserRole(ctx, userID, req)
		var apiErr *apiclient.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "step_up_required" {
			return out, err
		}
	}
	return withStepUp(stderr, func(proof *apiclient.StepUpProof) (apiclient.UserResource, error) {
		req.StepUp = proof
		return client.SetUserRole(ctx, userID, req)
	})
}

// runUsersGrants dispatches "users grants get|set <user>" (experimental access-roles).
func runUsersGrants(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "get" && args[0] != "set") {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s users grants get <user> [flags]\n  %[1]s users grants set <user> [--environment ID ...] [flags]\n", prog)
		return exitUsage
	}
	verb := args[0]
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users grants "+verb, "print the grants as JSON to stdout and nothing else", stderr)
	var envs stringList
	if verb == "set" {
		fs.Var(&envs, "environment", "environment id to grant (repeatable; none clears every grant)")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s users grants get <user> [flags]\n  %[1]s users grants set <user> [--environment ID ...] [flags]\n\nGrants list the environments a user whose role has granted visibility (guest) can see.\nset replaces the whole list.\n"+rolesFlagsHelp, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	userID, ok := requireOneArg(fs, stderr, prog, "users grants "+verb, "user id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var grants apiclient.EnvironmentGrants
	var err error
	if verb == "get" {
		grants, err = client.GetUserEnvironmentGrants(context.Background(), userID)
	} else {
		grants, err = client.SetUserEnvironmentGrants(context.Background(), userID, envs)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s environment grants for user %q: %w", verb, userID, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, grants, func() {
		if len(grants.EnvironmentIDs) == 0 {
			_, _ = fmt.Fprintln(stdout, "no environments granted")
			return
		}
		_, _ = fmt.Fprintln(stdout, strings.Join(grants.EnvironmentIDs, "\n"))
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
