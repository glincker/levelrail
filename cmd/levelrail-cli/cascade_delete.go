package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// cascadePartialError is a cascade that reached the control plane but left
// members behind; it keeps the per-item result for --json output.
type cascadePartialError struct {
	msg    string
	Result apiclient.CascadeDeleteResult
}

func (e *cascadePartialError) Error() string { return e.msg }

const cascadeFlagUsage = "also delete every app and database inside (default: they keep running, detached)"

// deleteMaybeCascade runs the plain delete, or the cascading one that tears
// members down first. A partial cascade is an error: the container still
// exists and repeating the command resumes.
func deleteMaybeCascade(ctx context.Context, cascade bool, plain func(context.Context) error, deep func(context.Context) (apiclient.CascadeDeleteResult, error)) error {
	if !cascade {
		return plain(ctx)
	}
	res, err := deep(ctx)
	if err != nil {
		return err
	}
	if res.Status == "partial" {
		parts := make([]string, 0, len(res.Failed))
		for _, f := range res.Failed {
			parts = append(parts, fmt.Sprintf("%s %s: %s", f.Kind, f.Name, f.Error))
		}
		return &cascadePartialError{
			msg:    fmt.Sprintf("deleted %d app(s) and %d database(s) but not everything, run it again to resume: %s", len(res.DeletedApps), len(res.DeletedDatabases), strings.Join(parts, "; ")),
			Result: res,
		}
	}
	return nil
}
