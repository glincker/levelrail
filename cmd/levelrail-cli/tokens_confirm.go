package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
)

// tokenConfirmResult is the stdout JSON shape of tokens confirm.
type tokenConfirmResult struct {
	ID                 string `json:"id"`
	ConfirmDestructive bool   `json:"confirm_destructive"`
}

// SetTokenConfirm calls PUT /api/v1/auth/tokens/{id}/confirm.
func (c *authSessionClient) SetTokenConfirm(ctx context.Context, id string, required bool) (bool, error) {
	// ref: 75438fa97d5f
	body := struct {
		ConfirmDestructive bool `json:"confirm_destructive"`
	}{required}
	var out tokenConfirmResult
	err := c.do(ctx, http.MethodPut, "/api/v1/auth/tokens/"+pathEscape(id)+"/confirm", body, &out)
	return out.ConfirmDestructive, err
}

func runTokensConfirm(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	usage := fmt.Sprintf(`Usage:
  %[1]s tokens confirm <token-id> require|off [flags]

With require, destructive agent tools run on this token only after a person
confirms them in the MCP client; a client that cannot ask is refused. Needs a
signed-in session (--username/--password). --json prints a result object.
`, prog)
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "tokens confirm", "print a JSON result object to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	jsonOut := *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	pos := fs.Args()
	if len(pos) != 2 || (pos[1] != "require" && pos[1] != "off") {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	id := pos[0]
	if err := validateTokenID(id); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	ctx := context.Background()
	sc, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	required, err := sc.SetTokenConfirm(ctx, id, pos[1] == "require")
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set confirmation on token %q: %w", id, err))
	}
	res := tokenConfirmResult{ID: id, ConfirmDestructive: required}
	return writeScheduledTaskResult(stdout, stderr, outputFlags{format, *queryFlagP}, res, func() {
		state := "off"
		if required {
			state = "required"
		}
		_, _ = fmt.Fprintf(stdout, "token %s: confirmation %s\n", sanitizeServerText(id), state)
	})
}
