package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// waitView tells finishWait how to read one kind of attempt.
type waitView[T any] struct {
	label, id, resume string
	status, detail    func(T) string
	fetch             func(context.Context) (T, bool, error)
}

// waitOutcome maps a resource's own end words onto the ones waitForOperation stops on.
func waitOutcome(status string) string {
	// ref: 4357410204cc
	switch status {
	case "passed":
		return "succeeded"
	case "reverted":
		return "failed"
	}
	return status
}

// finishWait polls until the attempt ends, prints it with the resource's own status word and returns the wait exit code.
func finishWait[T any](stdout, stderr io.Writer, jsonOut bool, of outputFlags, timeout time.Duration, started T, v waitView[T]) int {
	final, code, err := waitForOperation(context.Background(), timeout, opWaitPollInterval, started,
		func(t T) string { return waitOutcome(v.status(t)) }, v.fetch)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, withResume(fmt.Errorf("wait for %s %q: %w", v.label, v.id, err), v.resume))
	}
	printed := writeResult(stdout, stderr, of, final, func() {
		_, _ = fmt.Fprintf(stdout, "%s %q: %s\n", v.label, v.id, waitedStatus(v.status(final), code))
		if code != exitOK {
			printWaitError(stdout, v.detail(final))
		}
		if code == exitDeployTimeout {
			_, _ = fmt.Fprintf(stdout, "check it with: %s\n", v.resume)
		}
	})
	if printed != exitOK {
		return printed
	}
	return code
}

// verificationDetail says why a backup verification did not pass.
func verificationDetail(v backupVerificationResource) string {
	if v.Error != "" || v.Status != "failed" {
		return v.Error
	}
	var bad []string
	if !v.ChecksumMatch {
		bad = append(bad, "checksum mismatch")
	}
	if !v.SizeMatch {
		bad = append(bad, "size mismatch")
	}
	if !v.FormatValid {
		bad = append(bad, "format invalid")
	}
	return strings.Join(bad, ", ")
}

// finishVerificationWait waits for one backup verification found in list.
func finishVerificationWait(stdout, stderr io.Writer, jsonOut bool, of outputFlags, timeout time.Duration, started backupVerificationResource, resume string, list func(context.Context) ([]backupVerificationResource, error)) int {
	return finishWait(stdout, stderr, jsonOut, of, timeout, started, waitView[backupVerificationResource]{
		label: "verification", id: started.ID, resume: resume,
		status: func(v backupVerificationResource) string { return v.Status },
		detail: verificationDetail,
		fetch: func(ctx context.Context) (backupVerificationResource, bool, error) {
			rows, err := list(ctx)
			if err != nil {
				return started, false, err
			}
			for _, r := range rows {
				if r.ID == started.ID {
					return r, true, nil
				}
			}
			return started, false, nil
		},
	})
}
