package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// passwordCopyReasons explains in one sentence why a copy cannot become a link.
var passwordCopyReasons = map[string]string{
	"address":         "its address differs from the one a link gives, change it by hand",
	"weak_password":   "the password is too short or too common to match safely, change it by hand",
	"not_allowed":     "you may not change this app",
	"app_protected":   "the app is protected, unprotect it first",
	"compose":         "the compose file sets it, change it there",
	"approval":        "changes to this app need approval, promote the change instead",
	"other_server":    "the app runs on another server and needs the private network to use a link",
	"pending_changes": "the app has other saved changes that would go live too, deploy or undo them first",
	"secret_rules":    "this secret has its own rules or other uses, change it by hand",
}

// databasePasswordDryRun is what --dry-run prints: the restarts, then the copies.
type databasePasswordDryRun struct {
	apiclient.DatabasePasswordRotation
	PasswordCopies apiclient.DatabasePasswordCopies `json:"password_copies"`
}

// findPasswordCopies asks for the password once and keeps it for the rotation that follows.
func findPasswordCopies(ctx context.Context, c *apiclient.Client, name string, stderr io.Writer) (apiclient.DatabasePasswordCopies, *apiclient.StepUpProof, error) {
	// ref: 66d746e0ab80
	var used *apiclient.StepUpProof
	copies, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.DatabasePasswordCopies, error) {
		used = p
		return c.FindDatabasePasswordCopies(ctx, name, p)
	})
	return copies, used, err
}

// rotateWithCopies lists the copies, links or leaves them as the flags say, and rotates.
func rotateWithCopies(ctx context.Context, c *apiclient.Client, name string, link, leave bool, stderr io.Writer) (apiclient.DatabasePasswordRotation, error) {
	var none apiclient.DatabasePasswordRotation
	copies, proof, err := findPasswordCopies(ctx, c, name, stderr)
	if err != nil {
		return none, err
	}
	printPasswordCopies(stderr, copies)
	choice, err := passwordCopyChoice(copies, link, leave)
	if err != nil {
		return none, err
	}
	next := &apiclient.StepUpProof{Password: proof.Password}
	res, err := c.RotateDatabasePassword(ctx, name, next, choice)
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "step_up_code_required" {
		// A code works once, and the search used the last one.
		code, perr := promptHidden(stderr, "Next authenticator code: ")
		if perr != nil {
			return none, perr
		}
		next.Code = strings.TrimSpace(code)
		return c.RotateDatabasePassword(ctx, name, next, choice)
	}
	return res, err
}

func passwordCopyChoice(copies apiclient.DatabasePasswordCopies, link, leave bool) (*apiclient.DatabasePasswordCopyChoice, error) {
	if len(copies.HeldApps) > 0 {
		return nil, fmt.Errorf("nothing was changed: these apps are protected or have changes waiting for approval, and a rotation would restart them: %s", strings.Join(copies.HeldApps, ", "))
	}
	if copies.Restricted {
		return nil, errors.New("this password cannot be rotated from your account; ask an administrator to rotate it")
	}
	choice := &apiclient.DatabasePasswordCopyChoice{
		PlanHash: copies.PlanHash, Link: []apiclient.DatabasePasswordCopyRef{}, Keep: []apiclient.DatabasePasswordCopyRef{},
	}
	for _, row := range copies.Copies {
		ref := apiclient.DatabasePasswordCopyRef{App: row.App, Key: row.Key}
		switch {
		case link && row.Reason == "":
			choice.Link = append(choice.Link, ref)
		case leave:
			choice.Keep = append(choice.Keep, ref)
		case row.Reason == "":
			return nil, errors.New("nothing was changed: add --link-copies to turn these copies into links first")
		default:
			return nil, errors.New("nothing was changed: some copies cannot be linked; change them by hand, or add --leave-copies to rotate anyway, and those apps lose the database until you change them")
		}
	}
	return choice, nil
}

func printPasswordCopies(out io.Writer, copies apiclient.DatabasePasswordCopies) {
	switch {
	case copies.Restricted:
		_, _ = fmt.Fprintln(out, "copies:    this password cannot be rotated from your account, ask an administrator")
	case len(copies.Copies) == 0:
		_, _ = fmt.Fprintln(out, "copies:    no app here holds a copy of this password")
	default:
		_, _ = fmt.Fprintln(out, "copies:    these apps hold the password itself and would lose the database:")
	}
	for _, row := range copies.Copies {
		what := "can be linked"
		if row.Reason != "" {
			if what = passwordCopyReasons[row.Reason]; what == "" {
				what = "change it by hand"
			}
		}
		from := ""
		if row.Source != "env" && row.Source != "secret" {
			from = " from the " + row.Source + " variables"
		}
		_, _ = fmt.Fprintf(out, "  %s  %s%s: %s\n", row.App, cmp.Or(row.Key, "a write only secret"), from, what)
	}
	for _, ref := range copies.Unchecked {
		_, _ = fmt.Fprintf(out, "  %s  %s: not checked, the value could not be read here\n", ref.App, cmp.Or(ref.Key, "some settings"))
	}
	if len(copies.HeldApps) > 0 {
		_, _ = fmt.Fprintf(out, "blocked:   protected or waiting for approval, a rotation would restart them: %s\n", strings.Join(copies.HeldApps, ", "))
	}
	_, _ = fmt.Fprintln(out, "Apps on other platforms or on a laptop cannot be found.")
}
