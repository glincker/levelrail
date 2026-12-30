package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
	"github.com/glincker/levelrail/internal/vmruntime/shareaccess"
)

const (
	shareActive  = "active"
	sharePending = "pending"
	shareRemoved = "removed_pending"
)

type vmShareEntry struct {
	HostPath  string `json:"host_path"`
	GuestPath string `json:"guest_path"`
	ReadOnly  bool   `json:"read_only"`
	State     string `json:"state"` // active, pending or removed_pending
}

type vmShareList struct {
	Shares []vmShareEntry `json:"shares"`
	Max    int            `json:"max"`
}

// shareEntries lists stored shares and, while running, those removed but still mounted.
func shareEntries(s vmruntime.Settings, running bool) []vmShareEntry {
	// ref: 060992d941e3
	var applied []vmruntime.Share
	if running && s.Applied != nil {
		applied = s.Applied.Shares
	}
	out := []vmShareEntry{}
	for _, sh := range s.Shares {
		state := sharePending
		if slices.Contains(applied, sh) {
			state = shareActive
		}
		out = append(out, vmShareEntry{HostPath: sh.HostPath, GuestPath: sh.GuestPath, ReadOnly: true, State: state})
	}
	for _, sh := range applied {
		if !slices.Contains(s.Shares, sh) {
			out = append(out, vmShareEntry{HostPath: sh.HostPath, GuestPath: sh.GuestPath, ReadOnly: true, State: shareRemoved})
		}
	}
	return out
}

func (x vmShareEntry) line() string {
	note := map[string]string{shareActive: "mounted", sharePending: "mounts on next start", shareRemoved: "removed, still mounted until restart"}[x.State]
	return fmt.Sprintf("%s -> %s (read-only, %s)", x.HostPath, x.GuestPath, note)
}

func shareLines(s vmruntime.Settings, running bool) []string {
	out := []string{}
	for _, x := range shareEntries(s, running) {
		out = append(out, x.line())
	}
	return out
}

// parseShareArgs accepts flags before or after the positional argument.
func parseShareArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if args = fs.Args(); len(args) == 0 {
			return rest, nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

func (e *vmEnv) share(ctx context.Context, prog string, args []string, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) int {
	usage := func(msg string) int {
		_, _ = fmt.Fprintf(stderr, "%s vm share: %s\n", prog, msg)
		return exitUsage
	}
	if len(args) == 0 {
		return usage("want add, rm or list")
	}
	action := args[0]
	fs := flag.NewFlagSet(prog+" vm share "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var guestPath string
	var jsonOut bool
	switch action {
	case "add":
		fs.StringVar(&guestPath, "guest-path", "", "mount point in the VM (default /mnt/shares/<folder name>)")
	case "list":
		fs.BoolVar(&jsonOut, "json", false, "print the result as JSON")
	case "rm":
	default:
		return usage(fmt.Sprintf("unknown command %q (add, rm, list)", action))
	}
	rest, err := parseShareArgs(fs, args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	want := 1
	if action == "list" {
		want = 0
	}
	if len(rest) != want {
		return usage(fmt.Sprintf("%s takes %d argument(s)", action, want))
	}
	switch action {
	case "add":
		err = e.shareAdd(ctx, rest[0], guestPath, stdout, lookupEnv)
	case "rm":
		err = e.shareRemove(ctx, rest[0], stdout)
	default:
		err = e.shareShow(ctx, jsonOut, stdout, lookupEnv)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm share %s: %v\n", prog, action, err)
		return vmExitFail
	}
	return exitOK
}

// trimSlash drops trailing slashes only; anything else unclean is left for validation to refuse.
func trimSlash(p string) string {
	if t := strings.TrimRight(p, "/"); t != "" {
		return t
	}
	return p
}

// absHostPath expands "~/" and resolves relative input; empty and absolute input pass through.
func (e *vmEnv) absHostPath(p string) (string, error) {
	if rest, ok := strings.CutPrefix(p, "~/"); ok && e.homeDir != "" {
		p = filepath.Join(e.homeDir, rest)
	}
	if p == "" || filepath.IsAbs(p) {
		return trimSlash(p), nil
	}
	return filepath.Abs(p)
}

func (e *vmEnv) shareAdd(ctx context.Context, hostPath, guestPath string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	hostPath, err := e.absHostPath(hostPath)
	if err != nil {
		return err
	}
	if guestPath == "" {
		guestPath = lima.DefaultGuestPath(hostPath)
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	if err := e.mutate(func(s *vmruntime.Settings) error {
		// Identity is read before validating and compared after, so both describe the same folder.
		id, idErr := vmruntime.ShareIdentity(hostPath)
		s.Shares = append(slices.Clone(s.Shares), vmruntime.Share{HostPath: hostPath, GuestPath: guestPath, Identity: id})
		if err := s.Validate(l); err != nil {
			return err
		}
		if after, err := vmruntime.ShareIdentity(hostPath); idErr != nil || err != nil || after != id {
			return fmt.Errorf("share %q changed or cannot be identified while it was checked: %w", hostPath, errors.Join(idErr, err))
		}
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Sharing %s read-only at %s. Everything in that folder, including hidden files, is readable in the VM.\n", hostPath, guestPath)
	// The VM mounts it only after a restart, so only the Mac side can be checked now.
	if _, err := macEntries(ctx, hostPath); errors.Is(err, iofs.ErrPermission) {
		warnShare(stdout, hostPath, shareaccess.MacRefused)
	}
	e.printRestartHint(ctx, stdout)
	return nil
}

// shareRemove never validates: removing access must work even when a folder is gone.
func (e *vmEnv) shareRemove(ctx context.Context, target string, stdout io.Writer) error {
	target, err := e.absHostPath(target)
	if err != nil {
		return err
	}
	var gone vmruntime.Share
	if err := e.mutate(func(s *vmruntime.Settings) error {
		i := slices.IndexFunc(s.Shares, func(sh vmruntime.Share) bool { return sh.HostPath == target || sh.GuestPath == target })
		if i < 0 {
			return fmt.Errorf("no share matches %q; see `"+cliProg+" vm share list`", target)
		}
		gone = s.Shares[i]
		s.Shares = slices.Delete(slices.Clone(s.Shares), i, i+1)
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Removed the share of %s. Apps that use %s will stop finding it.\n", gone.HostPath, gone.GuestPath)
	e.printRestartHint(ctx, stdout)
	return nil
}

func (e *vmEnv) shareShow(ctx context.Context, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	limit := s.SharesMax
	if limit == 0 {
		limit = l.SharesMax
	}
	entries := shareEntries(s, e.isRunning(ctx))
	if jsonOut {
		return writeJSONValue(stdout, vmShareList{Shares: entries, Max: limit})
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(stdout, "Shares: none")
		return nil
	}
	for _, x := range entries {
		_, _ = fmt.Fprintln(stdout, x.line())
	}
	return nil
}

// running reports a failed lookup apart from a stopped VM.
func (e *vmEnv) running(ctx context.Context) (bool, error) {
	inst, err := e.instance(ctx)
	return err == nil && inst != nil && inst.Status == "Running", err
}

func (e *vmEnv) isRunning(ctx context.Context) bool {
	on, _ := e.running(ctx)
	return on
}

func (e *vmEnv) printRestartHint(ctx context.Context, stdout io.Writer) {
	if e.isRunning(ctx) {
		_, _ = fmt.Fprintln(stdout, "Restart needed: run `"+cliProg+" vm restart`.")
		return
	}
	_, _ = fmt.Fprintln(stdout, "Applies on the next `"+cliProg+" vm start`.")
}
