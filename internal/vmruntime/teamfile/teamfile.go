// Package teamfile reads and writes the VM settings a team shares. A file is untrusted input:
// it never carries secrets, and applying it must still pin each private host.
package teamfile

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/mirror"
)

var mirrorRe = regexp.MustCompile(`^https://[A-Za-z0-9.\-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~\-/]*)?$`)

const (
	version  = 1
	maxBytes = 1 << 20
)

// File is the whole format. Unknown fields are refused.
type File struct {
	Version      int      `json:"version"`
	Proxy        string   `json:"proxy,omitempty"`
	NoProxy      []string `json:"no_proxy,omitempty"`
	CompanyCA    string   `json:"company_ca,omitempty"`
	PrivateHosts []string `json:"private_hosts,omitempty"`
	Mirror       string   `json:"download_mirror,omitempty"`
	MemoryMiB    int      `json:"memory_mib,omitempty"`
	CPUs         int      `json:"cpus,omitempty"`
	DiskGiB      int      `json:"disk_gib,omitempty"`
}

// Encode writes f after the same checks a reader applies.
func Encode(f File) ([]byte, error) {
	// ref: 59a08e3b11e6
	f.Version = version
	if err := f.validate(); err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Decode reads an untrusted file.
func Decode(raw []byte) (File, error) {
	var f File
	if len(raw) > maxBytes {
		return f, errors.New("the file is too large")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return f, fmt.Errorf("read the setup file: %w", err)
	}
	if d.More() {
		return f, errors.New("the file holds more than one document")
	}
	if f.Version != version {
		return f, fmt.Errorf("setup file version %d is not supported", f.Version)
	}
	return f, f.validate()
}

func (f File) validate() error {
	if f.Proxy != "" {
		p, _, err := vmruntime.ParseProxy(f.Proxy)
		if err != nil {
			return err
		}
		if p.Authenticated {
			return errors.New("a setup file must not hold a proxy password")
		}
	}
	if len(f.NoProxy) > 0 {
		if _, err := vmruntime.ParseNoProxy(strings.Join(f.NoProxy, ",")); err != nil {
			return err
		}
	}
	for _, h := range f.PrivateHosts {
		if _, err := vmruntime.ParsePrivateHost(h); err != nil {
			return err
		}
	}
	if f.CompanyCA != "" {
		if _, err := vmruntime.ParseCompanyCA([]byte(f.CompanyCA)); err != nil {
			return err
		}
	}
	if _, err := mirror.Candidates(f.Mirror, "https://example.invalid/x"); err != nil {
		return err
	}
	// The address is printed in a command line people copy, so shell characters are refused.
	if f.Mirror != "" && !mirrorRe.MatchString(f.Mirror) {
		return errors.New("the download mirror must be a plain https address")
	}
	if f.MemoryMiB < 0 || f.CPUs < 0 || f.DiskGiB < 0 {
		return errors.New("sizes must not be negative")
	}
	return nil
}

// Summary lists every value and what it opens, for the confirmation.
func (f File) Summary() []string {
	var out []string
	if f.Proxy != "" {
		out = append(out, "Send the VM's traffic through the proxy "+f.Proxy)
	}
	if len(f.NoProxy) > 0 {
		out = append(out, "Reach directly, without the proxy: "+strings.Join(f.NoProxy, ", "))
	}
	for _, h := range f.PrivateHosts {
		out = append(out, "Let the VM reach the private host "+h)
	}
	for rest := []byte(f.CompanyCA); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if c, err := x509.ParseCertificate(b.Bytes); err == nil {
			sum := sha256.Sum256(b.Bytes)
			out = append(out, fmt.Sprintf("Trust the certificate %q, SHA-256 %s", c.Subject.String(), hex.EncodeToString(sum[:])))
		}
	}
	if f.Mirror != "" {
		out = append(out, "Download through "+f.Mirror+" (checksums stay built in)")
	}
	if f.MemoryMiB+f.CPUs+f.DiskGiB > 0 {
		out = append(out, fmt.Sprintf("Size: %d MiB memory, %d processors, %d GiB disk (0 keeps yours)", f.MemoryMiB, f.CPUs, f.DiskGiB))
	}
	return out
}

// CheckUnattended guards --yes without a terminal: the caller must name the exact file.
func CheckUnattended(raw []byte, terminal bool, wantSHA256 string) error {
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	if wantSHA256 != "" && !strings.EqualFold(wantSHA256, got) {
		return errors.New("the setup file does not match the given checksum")
	}
	if wantSHA256 == "" && !terminal {
		return errors.New("without a terminal, pass the file's SHA-256 checksum")
	}
	return nil
}

// CertificateLines names each certificate in the file with its fingerprint.
func (f File) CertificateLines() []string {
	var out []string
	for _, l := range f.Summary() {
		if strings.HasPrefix(l, "Trust the certificate ") {
			out = append(out, l)
		}
	}
	return out
}
