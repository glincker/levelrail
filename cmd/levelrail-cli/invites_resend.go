package main

import (
	"fmt"
	"io"
)

// Renewing means revoke then create, and the server only lets a signed-in user create, which this
// CLI's token never is. So refuse before anything is revoked.
func runInvitesResend(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 25a2d4a452c8
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "invites resend", "print the error as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, invitesResendUsage(prog)) }

	_, _, _, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if _, ok := requireOneArg(fs, stderr, prog, "invites resend", "invite id"); !ok {
		return exitUsage
	}
	return reportError(stdout, stderr, jsonOut, newValidationError("an API token cannot create invites, so nothing was changed and the old invite is kept. Sign in to the dashboard and use New link under Settings, Users"))
}

func invitesResendUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s invites resend <id>

Renewing an instance invite needs a signed-in user, so this changes nothing
and tells you where to do it: New link under Settings, Users in the dashboard.
For a team invite use "%[1]s teams invites resend <team> <invite-id>".
`, prog)
}
