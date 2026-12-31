package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// runUsersList implements "users list": GET /api/v1/users.
func runUsersList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "users list", "print users as a JSON array to stdout and nothing else", stderr)
	var query string
	fs.StringVar(&query, "q", "", "search user id, email and role")
	lo := registerListOpts(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usersListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	users, err := client.ListUsers(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list users: %w", err))
	}

	filtered := query != "" || lo.status != ""
	if filtered {
		users = filterRows(users, func(u userResource) bool {
			return matchesText(query, u.ID, u.Email, u.Role) && (lo.status == "" || strings.EqualFold(userState(u), lo.status))
		})
	}
	sorted := *lo
	sorted.status = ""
	users = applyListOpts(users, &sorted)

	return writeResult(stdout, stderr, of, users, func() {
		if filtered && len(users) == 0 {
			_, _ = fmt.Fprintln(stdout, "no users match")
			return
		}
		printUsersTable(stdout, users)
	})
}

func userState(u userResource) string {
	switch {
	case u.Disabled:
		return "disabled"
	case u.MustChangePassword:
		return "password change due"
	}
	return "active"
}

func printUsersTable(out io.Writer, users []userResource) {
	if len(users) == 0 {
		_, _ = fmt.Fprintln(out, "no users visible: listing every account needs a root token")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tEMAIL\tROLE\tABILITIES\tSTATE\tLAST SIGN-IN\tCREATED")
	for _, u := range users {
		role := u.Role
		if role == "" {
			role = "custom"
		}
		lastLogin := "never"
		if u.LastLoginAt != nil {
			lastLogin = u.LastLoginAt.Format("2006-01-02")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%v\t%s\t%s\t%s\n", u.ID, u.Email, role, u.Abilities, userState(u), lastLogin, u.CreatedAt.Format("2006-01-02"))
	}
	_ = tw.Flush()
}

func usersListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s users list [flags]

Lists every user with access to this control plane.

Flags:
  --q string                search user id, email and role
  --status string           only "active", "disabled" or "password change due"
  --sort string             sort by a JSON field such as email or created; prefix with - for descending
  --limit int               show at most this many rows; 0 means all
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print users as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
