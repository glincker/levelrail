package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"filippo.io/age"
	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/restore"
	"github.com/glincker/levelrail/kit/diskspace"
)

const vmImportUsage = `Usage:
  %[1]s vm import [--yes] [--sha256 SUM] [--identity KEYFILE] <archive>

Puts a "vm export" archive back into this VM: the server's data and, when the archive holds them,
app volumes and databases. It shows what is replaced and asks first. Apps stop while it runs. The
replaced data is kept inside the VM. Host settings in the archive are not applied.
Without a terminal pass --yes and --sha256. An encrypted archive needs --identity.
`

const (
	ageHeader           = "age-encryption.org/"
	vmImportUndoTimeout = 30 * time.Minute
)

// importCommand handles `vm import`.
func (e *vmEnv) importCommand(ctx context.Context, prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) int {
	// ref: 11dcfa99090f
	fl := flag.NewFlagSet(prog+" vm import", flag.ContinueOnError)
	fl.SetOutput(stderr)
	fl.Usage = func() { _, _ = fmt.Fprintf(stderr, vmImportUsage, prog) }
	var yes bool
	var sum, identity string
	fl.BoolVar(&yes, "yes", false, "restore without asking")
	fl.StringVar(&sum, "sha256", "", "expected SHA-256 of the archive, as export printed it")
	fl.StringVar(&identity, "identity", "", "age key file for an encrypted archive")
	var files []string
	for {
		if err := fl.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return exitOK
			}
			return exitUsage
		}
		if args = fl.Args(); len(args) == 0 {
			break
		}
		files, args = append(files, args[0]), args[1:]
	}
	if len(files) != 1 {
		fl.Usage()
		return exitUsage
	}
	ctx, release := bootSignals(ctx)
	defer release()
	// A second interrupt must not leave the server stopped or the data half swapped.
	defer holdSignals()()
	err := e.exclusive("import", func() error {
		return e.importArchive(ctx, files[0], sum, identity, yes, stdin, stdout, stderr, lookupEnv)
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm import: %v\n", prog, err)
		return vmExitFail
	}
	return exitOK
}

// openArchive checks the checksum and returns the plain tar, read from the same open file.
func openArchive(path, wantSum, identity string) (io.Reader, *os.File, error) {
	f, err := os.Open(path) //nolint:gosec // the operator's chosen archive
	if err != nil {
		return nil, nil, err
	}
	r, err := func() (io.Reader, error) {
		if wantSum != "" {
			h := sha256.New()
			if _, err := io.Copy(h, f); err != nil {
				return nil, err
			}
			if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), wantSum) {
				return nil, errors.New("the archive does not match the given checksum")
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
		}
		b := bufio.NewReader(f)
		if head, _ := b.Peek(len(ageHeader)); string(head) != ageHeader {
			return b, nil
		}
		if identity == "" {
			return nil, errors.New("the archive is encrypted, pass --identity with its age key file")
		}
		key, err := os.Open(identity) //nolint:gosec // the operator's chosen key
		if err != nil {
			return nil, err
		}
		defer func() { _ = key.Close() }()
		ids, err := age.ParseIdentities(key)
		if err != nil {
			return nil, errors.New("the identity file holds no usable age key")
		}
		return age.Decrypt(b, ids...)
	}()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return r, f, nil
}

func (e *vmEnv) importArchive(ctx context.Context, path, wantSum, identity string, yes bool, stdin io.Reader, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) error {
	terminal := false
	if tf, ok := stdin.(*os.File); ok && !ciMode {
		terminal = term.IsTerminal(int(tf.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
	}
	if yes && !terminal && wantSum == "" {
		return errors.New("without a terminal, --yes needs --sha256")
	}
	limits, err := restore.LimitsFromEnv(lookupEnv)
	if err != nil {
		return err
	}
	if pending, err := e.importPending(); err != nil {
		return err
	} else if pending {
		return fmt.Errorf("an earlier import did not finish; run `%s vm recover` first", cliProg)
	}
	if err := e.removeStaleStaging(); err != nil {
		return fmt.Errorf("remove leftovers of an earlier run: %w", err)
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	plain, f, err := openArchive(path, wantSum, identity)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// The unpacked data is staged only in the private folder.
	free, err := diskspace.Free(e.dataDir)
	if err != nil {
		return fmt.Errorf("read free space: %w", err)
	}
	if fi, err := f.Stat(); err == nil {
		limits = limits.ForArchive(fi.Size())
	}
	if limits, err = limits.Within(free); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(e.dataDir, ".vm-import-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	staged, err := restore.Stage(plain, dir, limits)
	if err != nil {
		return err
	}
	if free, err = diskspace.Free(e.dataDir); err != nil {
		return fmt.Errorf("read free space: %w", err)
	}
	if err := limits.RoomForVM(free, staged); err != nil {
		return err
	}
	guest := e.restoreGuest(s.DashboardPort)
	if err := guest.CleanStale(ctx); err != nil {
		return fmt.Errorf("remove leftovers in the VM: %w", err)
	}
	plan, err := guest.NewPlan(ctx, staged, time.Now().UTC().Format("20060102T150405Z"))
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "The archive replaces in this VM:")
	for _, t := range plan.Targets() {
		_, _ = fmt.Fprintln(stdout, "  "+t.Label)
	}
	_, _ = fmt.Fprintf(stdout, "Volumes not in the archive stay as they are. Apps and databases stop while this runs.\nWhat is replaced is kept in %s in the VM.\n", plan.Backup)
	_, _ = fmt.Fprintln(stdout, "The accounts and apps in the archive will run in this VM, so import only an archive you made.")
	if err := confirmAction(stdin, stderr, "Replace this data", yes, "--yes"); err != nil {
		return err
	}
	if err := plan.Apply(ctx); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Restored. API tokens and sessions from the time of the export work again, review them. Sign in with the account of the archived server, then run `%s vm login`.\nThe replaced data is in %s in the VM; delete it there when you no longer need it.\n", cliProg, plan.Backup)
	return nil
}
