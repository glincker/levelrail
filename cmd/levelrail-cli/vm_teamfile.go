package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/mirror"
	"github.com/glincker/levelrail/internal/vmruntime/teamfile"
)

const vmConfigUsage = `Usage:
  %[1]s vm config export <file>
  %[1]s vm config apply [--yes] [--sha256 SUM] <file>

export writes the proxy, no-proxy list, company certificate, allowed private hosts and sizes to a
file for colleagues. It never holds a password, token or shared folder. apply shows every change and
asks first. It only adds private hosts, it removes none. Without a terminal pass --yes and --sha256.
`

const vmConfigMaxRead = 1<<20 + 1

// config handles `vm config export|apply`.
func (e *vmEnv) config(ctx context.Context, prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) int {
	// ref: 1fcc1ab27513
	fl := flag.NewFlagSet(prog+" vm config", flag.ContinueOnError)
	fl.SetOutput(stderr)
	fl.Usage = func() { _, _ = fmt.Fprintf(stderr, vmConfigUsage, prog) }
	var yes bool
	var sum string
	fl.BoolVar(&yes, "yes", false, "apply without asking")
	fl.StringVar(&sum, "sha256", "", "expected SHA-256 of the file, required without a terminal")
	var sub string
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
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
	if (sub != "export" && sub != "apply") || len(files) != 1 {
		fl.Usage()
		return exitUsage
	}
	var err error
	if sub == "export" {
		err = e.configExport(files[0], stdout, lookupEnv)
	} else {
		err = e.exclusive("config apply", func() error {
			return e.configApply(ctx, files[0], sum, yes, stdin, stdout, stderr, lookupEnv)
		})
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s vm config %s: %v\n", prog, sub, err)
		return vmExitFail
	}
	return exitOK
}

func (e *vmEnv) configExport(path string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	f := teamfile.File{NoProxy: s.NoProxy, MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB}
	for _, h := range s.PrivateHosts {
		f.PrivateHosts = append(f.PrivateHosts, h.String())
	}
	switch {
	case s.Proxy == nil:
	case s.Proxy.Authenticated:
		_, _ = fmt.Fprintln(stdout, "The proxy needs a password, so it is left out. Each person sets it with `"+cliProg+" vm set proxy -`.")
	default:
		f.Proxy = s.Proxy.Address()
	}
	if s.CompanyCA != nil {
		body, _, err := vmruntime.ReadCompanyCA(vmruntime.CompanyCAPath(e.dataDir))
		if err != nil {
			return err
		}
		f.CompanyCA = string(body)
	}
	if v, ok := lookupEnv(mirror.Env); ok {
		f.Mirror = strings.TrimSpace(v)
	}
	raw, err := teamfile.Encode(f)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the operator's chosen path
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists, choose another name", path)
	}
	if err != nil {
		return err
	}
	_, werr := out.Write(raw)
	if err := errors.Join(werr, out.Close()); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	_, _ = fmt.Fprintf(stdout, "Wrote %s. It names your private hosts, so share it only with your team.\nSHA-256 %s\n", path, hex.EncodeToString(sum[:]))
	return nil
}

// configPlan is what applying a file would change.
type configPlan struct {
	lines  []string
	sizes  map[string]int
	proxy  *vmruntime.Proxy
	secret string
	noList []string
	hosts  []vmruntime.PrivateHost
	caBody []byte
	ca     *vmruntime.CompanyCA
}

func (p configPlan) empty() bool {
	return len(p.sizes) == 0 && p.proxy == nil && p.noList == nil && len(p.hosts) == 0 && p.ca == nil
}

func (e *vmEnv) planConfig(ctx context.Context, s vmruntime.Settings, f teamfile.File) (configPlan, error) {
	p := configPlan{sizes: map[string]int{}}
	for _, size := range []struct {
		key        string
		have, want int
	}{{"memory", s.MemoryMiB, f.MemoryMiB}, {"cpus", s.CPUs, f.CPUs}, {"disk", s.DiskGiB, f.DiskGiB}} {
		if size.want == 0 || size.want == size.have {
			continue
		}
		if size.key == "disk" && size.want < size.have {
			p.lines = append(p.lines, fmt.Sprintf("disk stays %d GiB, it can only grow (the file asks %d)", size.have, size.want))
			continue
		}
		p.sizes[size.key] = size.want
		p.lines = append(p.lines, fmt.Sprintf("%s: %d -> %d", size.key, size.have, size.want))
	}
	current := "none"
	if s.Proxy != nil {
		current = s.Proxy.Address() + authNote(s.Proxy.Authenticated)
	}
	if f.Proxy != "" && (s.Proxy == nil || s.Proxy.Address()+"/" != strings.TrimSuffix(f.Proxy, "/")+"/") {
		proxy, secret, err := e.preparedProxy(ctx, f.Proxy)
		if err != nil {
			return p, err
		}
		p.proxy, p.secret = proxy, secret.Reveal()
		p.lines = append(p.lines, fmt.Sprintf("proxy: %s -> %s, every app in the VM can use it (opens %v)", current, proxy.Address(), proxy.Pins))
	}
	if len(f.NoProxy) > 0 {
		list, err := vmruntime.ParseNoProxy(strings.Join(f.NoProxy, ","))
		if err != nil {
			return p, err
		}
		if !slices.Equal(list, s.NoProxy) {
			p.noList = list
			p.lines = append(p.lines, fmt.Sprintf("no-proxy: %q -> %q", strings.Join(s.NoProxy, ","), strings.Join(list, ",")))
		}
	}
	for _, raw := range f.PrivateHosts {
		h, err := vmruntime.ParsePrivateHost(raw)
		if err != nil {
			return p, err
		}
		same := func(o vmruntime.PrivateHost) bool { return o.String() == h.String() }
		if slices.ContainsFunc(s.PrivateHosts, same) || slices.ContainsFunc(p.hosts, same) {
			continue
		}
		if h, err = e.pinNamed(ctx, h); err != nil {
			return p, err
		}
		p.hosts = append(p.hosts, h)
		p.lines = append(p.lines, fmt.Sprintf("allow private host %s at %v", h, h.Pins))
	}
	if f.CompanyCA != "" {
		certs, err := vmruntime.ParseCompanyCA([]byte(f.CompanyCA))
		if err != nil {
			return p, err
		}
		body := []byte(strings.Join(certs, ""))
		sum := sha256.Sum256(body)
		ca := &vmruntime.CompanyCA{SHA256: hex.EncodeToString(sum[:]), Certificates: len(certs)}
		if s.CompanyCA == nil || s.CompanyCA.SHA256 != ca.SHA256 {
			p.caBody, p.ca = body, ca
			if s.CompanyCA != nil {
				p.lines = append(p.lines, "the current company certificate file is replaced")
			}
			p.lines = append(p.lines, f.CertificateLines()...)
		}
	}
	return p, nil
}

func (e *vmEnv) configApply(ctx context.Context, path, wantSum string, yes bool, stdin io.Reader, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) error {
	in, err := os.Open(path) //nolint:gosec // the operator's chosen file
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(in, vmConfigMaxRead))
	if cerr := in.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	terminal := false
	if tf, ok := stdin.(*os.File); ok && !ciMode {
		terminal = term.IsTerminal(int(tf.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
	}
	// Without --yes the question itself needs a terminal, so only --yes relies on the checksum.
	if err := teamfile.CheckUnattended(raw, terminal || !yes, wantSum); err != nil {
		return err
	}
	f, err := teamfile.Decode(raw)
	if err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	p, err := e.planConfig(ctx, s, f)
	if err != nil {
		return err
	}
	if f.Mirror != "" {
		_, _ = fmt.Fprintf(stdout, "The download mirror is not saved. To use it, set %s=%s\n", mirror.Env, shellQuote(f.Mirror))
	}
	if p.empty() {
		for _, l := range p.lines {
			_, _ = fmt.Fprintln(stdout, l)
		}
		_, _ = fmt.Fprintln(stdout, "Nothing to change.")
		return nil
	}
	_, _ = fmt.Fprintln(stdout, "This file changes:")
	for _, l := range p.lines {
		_, _ = fmt.Fprintln(stdout, "  "+l)
	}
	if err := confirmAction(stdin, stderr, "Apply these changes to the VM", yes, "--yes"); err != nil {
		return err
	}
	if p.proxy != nil {
		// The template from init may hold the previous credentials.
		if err := os.Remove(filepath.Join(e.dataDir, "levelrail.yaml")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := e.storeNetwork(lookupEnv, func(cur *vmruntime.Settings) error {
		for key, n := range p.sizes {
			if err := applySetting(cur, key, n); err != nil {
				return err
			}
		}
		if p.proxy != nil {
			cur.Proxy = p.proxy
		}
		if p.noList != nil {
			cur.NoProxy = p.noList
		}
		cur.PrivateHosts = append(slices.Clone(cur.PrivateHosts), p.hosts...)
		if p.ca != nil {
			cur.CompanyCA = p.ca
		}
		return nil
	}, func() error {
		if p.proxy != nil {
			if err := writeNetworkFile(vmruntime.ProxyPath(e.dataDir), []byte(p.secret)); err != nil {
				return err
			}
		}
		if p.ca != nil {
			return writeNetworkFile(vmruntime.CompanyCAPath(e.dataDir), p.caBody)
		}
		return nil
	}); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "Saved.")
	if len(p.hosts) > 0 {
		if err := e.applyHosts(ctx, stdout, false, nil); err != nil {
			return err
		}
	}
	if len(p.sizes) > 0 || p.proxy != nil || p.noList != nil || p.ca != nil {
		e.printRestartHint(ctx, stdout)
	}
	return nil
}
