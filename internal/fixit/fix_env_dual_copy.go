package fixit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// DualCopyFixID removes the plain copy of keys that are also stored as secrets.
const DualCopyFixID = "apps.env.dual_copy.remove"

// DualCopyParamPrefix starts the param name that carries the previewed list's fingerprint.
const DualCopyParamPrefix = "dual_copy."

const dualCopyParamValue = "remove"

// dualCopyParam names the exact list of copies an apply was reviewed against.
func dualCopyParam(removable []DualCopy) string {
	// ref: 54f0e754b9bd
	ids := make([]string, len(removable))
	for i, c := range removable {
		ids[i] = c.App + "/" + c.Key
	}
	sort.Strings(ids)
	return DualCopyParamPrefix + Fingerprint("env_dual_copy", Applicability{Signature: strings.Join(ids, ",")})
}

// removableDualCopies are the copies the caller may read that can safely go.
func removableDualCopies(all []DualCopy, see func(string) bool) []DualCopy {
	var out []DualCopy
	for _, c := range all {
		if c.Blocked == "" && see != nil && see(c.App) {
			out = append(out, c)
		}
	}
	return out
}

// DualCopy names one key held as both a plain variable and a secret; it never carries a value.
type DualCopy struct {
	App string
	Key string
	// Blocked says why the plain copy must stay; empty means it can go.
	Blocked string
}

// DualCopyDeps lists the dual copies and removes one plain copy.
type DualCopyDeps struct {
	List func(ctx context.Context) ([]DualCopy, error)
	// Visible returns which apps the caller may read; a nil filter names none of them.
	Visible func(ctx context.Context) func(app string) bool
	Remove  func(ctx context.Context, c DualCopy, actor string) error
}

// DualCopyFix drops the plain copy and keeps the secret.
func DualCopyFix(d DualCopyDeps) Fix {
	return Fix{
		ID: DualCopyFixID, CheckID: "env_dual_copy", Subject: "env", Kind: KindAuto,
		Title: "Remove the plain copy and keep the secret",
		Why:   "The two values can drift apart, and an edit to one is silently ignored.",
		// The plain value is gone afterwards, so a person looks at the list first.
		Risk: RiskRestarts, Reversible: false, NoStanding: true, Needs: "root",
		Detect: func(ctx context.Context) (Applicability, error) { return detectDualCopy(ctx, d) },
		Run:    func(ctx context.Context, in Input) error { return runDualCopy(ctx, d, in) },
	}
}

func detectDualCopy(ctx context.Context, d DualCopyDeps) (Applicability, error) {
	all, err := d.List(ctx)
	if err != nil {
		return Applicability{}, err
	}
	a := Applicability{Detail: "no key is stored as both a plain variable and a secret", Signature: "ok", Changes: []Change{}}
	if len(all) == 0 {
		return a, nil
	}
	var see func(string) bool
	if d.Visible != nil {
		see = d.Visible(ctx)
	}
	ids := make([]string, 0, len(all))
	removable := 0
	for _, c := range all {
		ids = append(ids, c.App+"/"+c.Key+"/"+c.Blocked)
		if c.Blocked == "" {
			removable++
		}
		if see == nil || !see(c.App) {
			continue
		}
		if c.Blocked != "" {
			a.Changes = append(a.Changes, Change{Label: "Leave " + c.App + " " + c.Key + " as is", Detail: c.Blocked})
			continue
		}
		a.Changes = append(a.Changes, Change{Label: "Remove the plain copy of " + c.Key + " from " + c.App, Detail: "the secret stays; the plain value cannot be restored from here"})
	}
	if listed := removableDualCopies(all, see); len(listed) > 0 {
		a.Param = &Param{Name: dualCopyParam(listed), Default: dualCopyParamValue,
			Options: []Option{{Value: dualCopyParamValue, Label: "Remove the listed plain copies"}}}
	}
	sort.Strings(ids)
	// Detail is kept in attempt memory, so it carries counts and no names.
	a.Failing, a.Targets = true, removable
	a.Detail = fmt.Sprintf("%d key(s) are stored as both a plain variable and a secret", len(all))
	a.Signature = strings.Join(ids, ",")
	if removable == 0 {
		a.Kind, a.Reason = KindManual, "none of the plain copies can be removed safely, see each app's environment"
	}
	return a, nil
}

func runDualCopy(ctx context.Context, d DualCopyDeps, in Input) error {
	var see func(string) bool
	if d.Visible != nil {
		see = d.Visible(ctx)
	}
	if d.Remove == nil || see == nil {
		return ErrCannotFixHere
	}
	all, err := d.List(ctx)
	if err != nil {
		return err
	}
	listed := removableDualCopies(all, see)
	if len(listed) == 0 {
		return nil
	}
	if in.Params[dualCopyParam(listed)] == "" {
		return fmt.Errorf("the list of plain copies changed or was not reviewed, preview it again: %w", ErrNotReady)
	}
	failed := 0
	var first error
	for _, c := range listed {
		if err := d.Remove(ctx, c, in.Actor); err != nil {
			failed++
			if first == nil {
				first = err
			}
		}
	}
	if failed == 0 {
		return nil
	}
	// The message is shown to every reader of the fix, so it carries no error text, which can name apps.
	if errors.Is(first, ErrCannotFixHere) {
		return fmt.Errorf("%d plain copies were not removed: %w", failed, ErrCannotFixHere)
	}
	return fmt.Errorf("%d plain copies were not removed, see the server log", failed)
}
