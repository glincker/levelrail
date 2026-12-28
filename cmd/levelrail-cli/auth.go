package main

import (
	"fmt"
	"io"
	"os"
)

// Own top-level command because it needs session-cookie routes, unlike the bearer-token commands.
func runAuth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, authUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, authUsage(prog))
		return exitOK
	case "login":
		return runAuthLogin(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "rotate":
		return runAuthRotate(prog, args[1:], stdout, stderr, lookupEnv)
	case "whoami":
		return runAuthWhoami(prog, args[1:], stdout, stderr, lookupEnv)
	case "access":
		return runAuthAccess(prog, args[1:], stdout, stderr, lookupEnv)
	case "status":
		return runAuthStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "trust-server":
		return runAuthTrustServer(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "2fa":
		return runAuthTwoFactor(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "passkeys":
		return runAuthPasskeys(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "open":
		return runAuthOpen(prog, args[1:], stdout, stderr, lookupEnv)
	case "login-link":
		return runAuthLoginLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "session-link":
		return runAuthSessionLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "code":
		return runAuthCode(prog, args[1:], stdout, stderr, lookupEnv)
	case "approve":
		return runAuthDecide(prog, args[1:], true, stdout, stderr, lookupEnv)
	case "deny":
		return runAuthDecide(prog, args[1:], false, stdout, stderr, lookupEnv)
	case "devices":
		return runAuthDevicesGroup(prog, args[1:], stdout, stderr, lookupEnv)
	case "sign-in-requests":
		return runAuthSignInRequests(prog, args[1:], stdout, stderr, lookupEnv)
	case "recovery":
		return runAuthRecovery(prog, args[1:], stdout, stderr, lookupEnv)
	case "code-login":
		return runAuthCodeLogin(prog, args[1:], stdout, stderr, lookupEnv)
	case "activity":
		return runAuthActivity(prog, args[1:], stdout, stderr, lookupEnv)
	case "preferences":
		return runAuthPreferences(prog, args[1:], stdout, stderr, lookupEnv)
	case "ui":
		return runAuthUI(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "export":
		return runAuthExport(prog, args[1:], stdout, stderr, lookupEnv)
	case "linked":
		return runAuthLinked(prog, args[1:], stdout, stderr, lookupEnv)
	case "link":
		return runAuthLink(prog, args[1:], stdout, stderr, lookupEnv)
	case "unlink":
		return runAuthUnlink(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "email-change":
		return runAuthEmailChange(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "delete-account":
		return runAuthDeleteAccount(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown auth subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, authUsage(prog))
		return exitUsage
	}
}

func authUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s auth login [flags]           authenticate and persist a new API token
  %[1]s auth rotate [flags]          replace the current token and update the saved profile
  %[1]s auth whoami [flags]          show who the current token authenticates as
  %[1]s auth access --user ID|--token-id ID  show what another user or token can reach, per project and app
  %[1]s auth status [flags]          show the server this profile is pinned to and check it
  %[1]s auth trust-server [flags]    pin the server at the profile's URL (after confirming its fingerprint)
  %[1]s auth 2fa <verb>             manage this account's own two-factor authentication
  %[1]s auth passkeys <verb>        list, rename or remove this account's passkeys
  %[1]s auth open [flags]            sign in to the dashboard from this terminal (one-time link)
  %[1]s auth login-link [flags]      print a one-time dashboard sign-in URL (list, revoke <id>)
  %[1]s auth session-link [flags]    mint a short-lived, single-use login link
  %[1]s auth code [flags]            show sign-in codes and new-browser sign-ins waiting for you
  %[1]s auth approve <id>            approve a new-browser sign-in
  %[1]s auth deny <id>               deny a new-browser sign-in, or cancel a code
  %[1]s auth devices [revoke <id>]   list or revoke browsers trusted for password sign-in
  %[1]s auth devices trusted list|revoke  the same, as list and revoke (revoke asks first)
  %[1]s auth sign-in-requests list|reveal  list waiting sign-ins, or print one code once
  %[1]s auth recovery status|test-email  check your ways back in, send a test email
  %[1]s auth code-login [flags]      show or change the auth.code_login setting
  %[1]s auth activity [flags]        show your own account activity feed
  %[1]s auth preferences get|set     your timezone, language, theme, landing page and avatar
  %[1]s auth ui mode|layout|view-mode <verb>   your usage mode, saved layout and view
  %[1]s auth export [flags]          download a zip of your own account data
  %[1]s auth linked [flags]          list your linked sign-in providers
  %[1]s auth link <provider>         open the page that links a provider
  %[1]s auth unlink <provider>       remove a linked sign-in provider (asks for your password)
  %[1]s auth email-change request|confirm  change your account email
  %[1]s auth delete-account [flags]  permanently delete your own account

Run "%[1]s auth <subcommand> -h" for a subcommand's own flags.
`, prog)
}
