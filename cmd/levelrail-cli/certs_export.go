package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsExportUsage = `Usage:
  %[1]s certs export --library <id> [--version <n>] --format <fmt> [flags] -o <file>
  %[1]s certs export --domain <app> <host> --format <fmt> [flags] -o <file>
  %[1]s certs export --host <host> --format <fmt> [flags] -o <file>

Exports a certificate in the format the target system needs. Needs the root ability.
Without --include-key only the certificate and chain are written.
`

const certsExportFlags = `
Flags:
  --library string     library certificate id
  --version int        library certificate version (default: the served one)
  --domain string      app that owns a custom certificate; the host follows as an argument
  --host string        host with an automatic certificate
  --format string      pem-bundle (default), pfx, jks (a PKCS#12 .p12 keystore, Java 9+) or k8s-secret
  --password-file string  file holding the pfx or jks password (or set LEVELRAIL_EXPORT_PASSWORD), 8 characters or more
  --legacy             weak RC2 or 3DES encryption with a SHA1 MAC, only for Java 8 or older tools
  --include-key        include the private key (needs --yes)
  --yes                confirm the private key export
  --namespace string   k8s-secret namespace (default: default)
  --name string        k8s-secret name (default: derived from the host)
  -o string            output file (default: the name the server suggests, never overwritten); written with mode 600
  --force              overwrite the -o file if it already exists, and follow a symlinked --password-file
`

type certsExportOpts struct {
	library, domain, domainHost, host, format, namespace, name, out string
	version                                                         int
	includeKey, yes, force, legacy                                  bool
	passwordFile                                                    string
}

// splitDomainHost turns "--domain app host" into "--domain app --domain-host host" so flags may follow it.
func splitDomainHost(args []string) []string {
	// ref: e80d2206d080
	out := make([]string, 0, len(args)+1)
	for i := 0; i < len(args); i++ {
		a := args[i]
		out = append(out, a)
		if (a == "--domain" || a == "-domain") && i+2 < len(args) && !strings.HasPrefix(args[i+2], "-") {
			out = append(out, args[i+1], "--domain-host", args[i+2])
			i += 2
		}
	}
	return out
}

func runCertsExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o certsExportOpts
	usage := fmt.Sprintf(certsExportUsage, prog) + certsExportFlags + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs export", usage, splitDomainHost(args), stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&o.library, "library", "", "library certificate id")
		fs.IntVar(&o.version, "version", 0, "library certificate version")
		fs.StringVar(&o.domain, "domain", "", "app that owns a custom certificate")
		fs.StringVar(&o.domainHost, "domain-host", "", "host of the custom certificate")
		fs.StringVar(&o.host, "host", "", "host with an automatic certificate")
		fs.StringVar(&o.format, "format", "pem-bundle", "pem-bundle, pfx, jks or k8s-secret")
		fs.BoolVar(&o.includeKey, "include-key", false, "include the private key")
		fs.BoolVar(&o.yes, "yes", false, "confirm the private key export")
		fs.StringVar(&o.namespace, "namespace", "", "k8s-secret namespace")
		fs.StringVar(&o.name, "name", "", "k8s-secret name")
		fs.StringVar(&o.out, "o", "", "output file")
		fs.StringVar(&o.passwordFile, "password-file", "", "file holding the pfx or jks password")
		fs.BoolVar(&o.legacy, "legacy", false, "RC2 based encryption for old Java and appliances")
		fs.BoolVar(&o.force, "force", false, "overwrite the -o file if it exists")
	})
	if !ok {
		return code
	}
	if o.domain != "" && o.domainHost == "" && c.fs.NArg() == 1 {
		o.domainHost = c.fs.Arg(0)
	}
	src, err := o.source()
	if err != nil {
		return c.invalid("%s", err.Error())
	}
	if o.includeKey && !o.yes {
		return c.invalid("--include-key writes the private key to disk: add --yes to confirm")
	}
	password, err := exportPassword(o, lookupEnv, stderr)
	if err != nil {
		return c.invalid("%s", err.Error())
	}
	data, name, err := c.client.ExportTLSCertificate(context.Background(), apiclient.TLSExportRequest{
		Source: src, Format: o.format, IncludeKey: o.includeKey, ConfirmPrivateKey: o.yes && o.includeKey,
		Name: o.name, Namespace: o.namespace, Password: password, Legacy: o.legacy,
	})
	if err != nil {
		return c.fail(fmt.Errorf("export certificate: %w", err))
	}
	path := o.out
	if path == "" {
		path = filepath.Base(name)
	}
	if path == "" || path == "." {
		return c.invalid("-o is required: the server suggested no file name")
	}
	if err := writeCertExportFile(path, data, o.force && o.out != ""); err != nil {
		return c.fail(fmt.Errorf("write %s: %w", path, err))
	}
	return c.render(map[string]any{"file": path, "bytes": len(data), "include_key": o.includeKey}, func() {
		_, _ = fmt.Fprintf(c.stdout, "wrote %s (%d bytes)\n", path, len(data))
	})
}

func (o certsExportOpts) source() (apiclient.TLSExportSource, error) {
	set := 0
	for _, v := range []bool{o.library != "", o.domain != "", o.host != ""} {
		if v {
			set++
		}
	}
	switch {
	case set != 1:
		return apiclient.TLSExportSource{}, fmt.Errorf("give exactly one of --library, --domain <app> <host> or --host")
	case o.library != "":
		return apiclient.TLSExportSource{Kind: "library", ID: o.library, Version: o.version}, nil
	case o.domain != "":
		if o.domainHost == "" {
			return apiclient.TLSExportSource{}, fmt.Errorf("--domain needs the host: --domain <app> <host>")
		}
		return apiclient.TLSExportSource{Kind: "domain", App: o.domain, Host: o.domainHost}, nil
	default:
		return apiclient.TLSExportSource{Kind: "acme", Host: o.host}, nil
	}
}

// writeCertExportFile refuses symlinks and, unless overwrite is set, existing files; the file ends up mode 600.
func writeCertExportFile(path string, data []byte, overwrite bool) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link", path)
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if overwrite {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600) //nolint:gosec // operator-supplied output path
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%s already exists (use -o with --force to replace it)", path)
		}
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// exportPassword reads the pfx or jks password from a file or the environment, never from a flag value.
func exportPassword(o certsExportOpts, lookupEnv func(string) (string, bool), stderr io.Writer) (string, error) {
	if o.format != "pfx" && o.format != "jks" {
		return "", nil
	}
	if o.passwordFile != "" {
		fi, err := os.Lstat(o.passwordFile)
		if err != nil {
			return "", fmt.Errorf("read --password-file: %w", err)
		}
		if fi.Mode()&os.ModeSymlink != 0 && !o.force {
			return "", fmt.Errorf("--password-file %s is a symbolic link: add --force to follow it", o.passwordFile)
		}
		if st, serr := os.Stat(o.passwordFile); serr == nil && st.Mode().Perm()&0o077 != 0 {
			_, _ = fmt.Fprintf(stderr, "warning: %s is readable by others, run chmod 600 on it\n", o.passwordFile)
		}
		b, err := os.ReadFile(o.passwordFile) //nolint:gosec // operator-supplied path
		if err != nil {
			return "", fmt.Errorf("read --password-file: %w", err)
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if v, ok := lookupEnv("LEVELRAIL_EXPORT_PASSWORD"); ok && v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s needs a password: use --password-file or LEVELRAIL_EXPORT_PASSWORD", o.format)
}
