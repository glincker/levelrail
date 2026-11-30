package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// exitPartial: the lock took hold but some sessions or tokens could not be revoked; run it again.
const exitPartial = 9

// lockReasonMax mirrors the server's reason cap so a long reason fails before any request.
const lockReasonMax = 500

type lockSpec struct {
	verb, word, effect string
}

var (
	lockSpecLock   = lockSpec{"lock", "LOCK", "This freezes every deploy and ends every other session and API token except the ones you are using now."}
	lockSpecUnlock = lockSpec{"unlock", "UNLOCK", "This lifts the deploy freeze only; sessions and tokens ended by the lock stay revoked."}
)

// lockStdinIsTTY is a variable so tests can fake a terminal on a plain reader.
var lockStdinIsTTY = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
}

func validateLockReason(raw string) (string, error) {
	r := strings.TrimSpace(raw)
	switch {
	case r == "":
		return "", errors.New("--reason is required: say why the instance is being locked or unlocked")
	case !utf8.ValidString(r) || strings.IndexFunc(r, unicode.IsControl) >= 0:
		return "", errors.New("--reason must be plain text without control characters")
	case len(r) > lockReasonMax:
		return "", fmt.Errorf("--reason is too long: at most %d bytes", lockReasonMax)
	}
	return r, nil
}

// confirmLockWord needs the exact word typed; --yes never stands in for it.
func confirmLockWord(stdin io.Reader, stderr io.Writer, spec lockSpec, given string) error {
	if given != "" {
		if given != spec.word {
			return newValidationError("--confirm must be exactly %s; nothing was sent", spec.word)
		}
		return nil
	}
	if ciMode || !lockStdinIsTTY(stdin) {
		return newValidationError("security %s needs the word %s typed out but input is disabled: pass --confirm %s (--yes does not replace it)", spec.verb, spec.word, spec.word)
	}
	_, _ = fmt.Fprintf(stderr, "%s\nType %s to continue: ", spec.effect, spec.word)
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	if strings.TrimSpace(line) != spec.word {
		return newValidationError("cancelled: the word %s was not typed; nothing was sent", spec.word)
	}
	return nil
}

type lockOutput struct {
	apiclient.EmergencyLockResult
	Partial  bool `json:"partial"`
	ExitCode int  `json:"exit_code"`
}

func lockWhen(s apiclient.EmergencyLockState) string {
	if s.LockedAt == nil {
		return ""
	}
	return s.LockedAt.UTC().Format("2006-01-02 15:04:05 UTC") + " (" + ago(*s.LockedAt) + ")"
}

func printLockState(w io.Writer, s apiclient.EmergencyLockState) {
	if !s.Locked {
		_, _ = fmt.Fprintln(w, "unlocked")
		return
	}
	_, _ = fmt.Fprintln(w, "locked")
	_, _ = fmt.Fprintf(w, "  since   %s\n", lockWhen(s))
	_, _ = fmt.Fprintf(w, "  by      %s\n", sanitizeServerText(s.LockedBy))
	_, _ = fmt.Fprintf(w, "  reason  %s\n", sanitizeServerText(s.Reason))
}

func runSecurityLockAction(prog string, spec lockSpec, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var reason, confirm string
	client, _, jsonOut, of, code, ok := securityCommand(prog, "security "+spec.verb, "print the result as JSON to stdout and nothing else", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "why the instance is being "+spec.verb+"ed (required)")
		fs.StringVar(&confirm, "confirm", "", "the word "+spec.word+", needed when there is no terminal to type it")
		fs.Bool("yes", false, "accepted for scripts; does not replace the typed word")
	})
	if !ok {
		return code
	}
	reason, err := validateLockReason(reason)
	if err != nil {
		return usageError(stderr, prog, err.Error())
	}
	if err := confirmLockWord(stdinSource, stderr, spec, confirm); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	ctx := context.Background()
	if spec == lockSpecUnlock {
		st, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.EmergencyLockState, error) {
			return client.EmergencyUnlock(ctx, apiclient.EmergencyLockBody{Confirm: spec.word, Reason: reason, StepUp: p})
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("security unlock: %w", err))
		}
		return renderLockOutcome(stdout, stderr, of, st, func() {
			_, _ = fmt.Fprintln(stdout, "Emergency lock lifted. Deploys run again.")
			_, _ = fmt.Fprintln(stdout, "Revoked sessions and tokens stay revoked: sign in again or mint new tokens, and push again for pushes refused during the lock.")
		})
	}
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.EmergencyLockResult, error) {
		return client.EmergencyLock(ctx, apiclient.EmergencyLockBody{Confirm: spec.word, Reason: reason, StepUp: p})
	})
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusLocked && apiErr.Code == "emergency_locked" {
		return showAlreadyLocked(ctx, client, stdout, stderr, of)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("security lock: %w", err))
	}
	partial := res.SessionRevokeFailures > 0 || res.TokenRevokeFailures > 0
	exit := exitOK
	if partial {
		exit = exitPartial
	}
	if rerr := renderResult(stdout, of.Format, of.Query, lockOutput{res, partial, exit}, func() { printLockResult(stdout, res, partial, prog) }); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	return exit
}

func renderLockOutcome(stdout, stderr io.Writer, of outputFlags, data apiclient.EmergencyLockState, table func()) int {
	if err := renderResult(stdout, of.Format, of.Query, struct {
		apiclient.EmergencyLockState
		ExitCode int `json:"exit_code"`
	}{data, exitOK}, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// showAlreadyLocked turns the server's 423 into the current state, not an error.
func showAlreadyLocked(ctx context.Context, client *apiclient.Client, stdout, stderr io.Writer, of outputFlags) int {
	st, err := client.GetEmergencyLock(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stdout, "Already locked. Read the details with the lock-status command.")
		return exitOK
	}
	return renderLockOutcome(stdout, stderr, of, st, func() {
		_, _ = fmt.Fprintln(stdout, "Already locked; nothing changed.")
		printLockState(stdout, st)
	})
}

func printLockResult(w io.Writer, r apiclient.EmergencyLockResult, partial bool, prog string) {
	if partial {
		_, _ = fmt.Fprintln(w, "Emergency lock engaged, but not every revocation worked.")
	} else {
		_, _ = fmt.Fprintln(w, "Emergency lock engaged. Every deploy is frozen.")
	}
	_, _ = fmt.Fprintf(w, "  sessions  %d revoked, %d failed\n", r.SessionsRevoked, r.SessionRevokeFailures)
	_, _ = fmt.Fprintf(w, "  tokens    %d revoked, %d failed (%d control plane tokens kept)\n", r.TokensRevoked, r.TokenRevokeFailures, r.InternalTokensKept)
	if partial {
		_, _ = fmt.Fprintf(w, "The server reports counts only, no per-item reasons; the audit log row emergency.lock and the server log have the detail.\nNext: run %s security lock again to retry the failed revocations (nothing is undone), then check %s security lock-status.\n", prog, prog)
		return
	}
	_, _ = fmt.Fprintf(w, "Lift it with: %s security unlock --reason <why>\n", prog)
}

func runSecurityLockStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	client, _, jsonOut, of, code, ok := securityCommand(prog, "security lock-status", "print the result as JSON to stdout and nothing else", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	st, err := client.GetEmergencyLock(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("security lock-status: %w", err))
	}
	return renderLockOutcome(stdout, stderr, of, st, func() { printLockState(stdout, st) })
}
