package main

import (
	"fmt"
	"io"
)

// The server only lets a signed-in user create an instance invite, which this CLI's token never is.
// So refuse before sending anything. The flags stay declared so old scripts get this answer.
func runInvitesCreate(prog string, args []string, stdout, stderr io.Writer, _ func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "invites create", "print the error as JSON", stderr)
	fs.String("email", "", "email to invite")
	fs.String("role", "", "curated role preset")
	fs.String("abilities", "", "comma-separated ability list")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, invitesCreateUsage(prog)) }

	_, _, _, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	return reportError(stdout, stderr, jsonOut, newValidationError("an API token cannot create instance invites, so nothing was sent. Sign in to the dashboard and invite under Settings, Users, or run \"%s teams invites create <team> --role ROLE --email EMAIL\" to invite someone to a team", prog))
}

func invitesCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s invites create

An instance invite needs a signed-in user, so this sends nothing and tells you
where to do it: Settings, Users in the dashboard. To invite someone to a team
use "%[1]s teams invites create <team> --role ROLE --email EMAIL".
The --email, --role and --abilities flags are accepted and ignored.
`, prog)
}
