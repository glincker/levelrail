package platformimport

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/sourceupload"
)

// ErrNotHestiaBackup is returned for an archive with none of the parts of a Hestia user backup.
var ErrNotHestiaBackup = errors.New("platformimport: not a Hestia account backup")

// HestiaSite is one website of the account. Bytes is the size of its stored (compressed) data.
type HestiaSite struct {
	Domain  string   `json:"domain"`
	Aliases []string `json:"aliases,omitempty"`
	Backend string   `json:"backend,omitempty"`
	Bytes   int64    `json:"bytes"`
}

// HestiaDatabase is one database in the backup. Bytes is the size of its stored dump.
type HestiaDatabase struct {
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Bytes  int64  `json:"bytes"`
}

// HestiaPlan is what a user backup holds. Reading it changes nothing.
type HestiaPlan struct {
	Sites       []HestiaSite     `json:"sites"`
	Databases   []HestiaDatabase `json:"databases"`
	MailDomains []string         `json:"mail_domains"`
	DNSZones    []string         `json:"dns_zones"`
	CronJobs    int              `json:"cron_jobs"`
	NotMoved    []string         `json:"not_moved"`
}

type hestiaRead struct {
	entries     int
	bytes, kept int64
	found       bool
	sites       map[string]*HestiaSite
	databases   map[string]*HestiaDatabase
	mail, dns   map[string]bool
	cron, certs int
	symlinks    int
}

// ReadHestiaBackup reads a .tar (or .tar.gz) user backup without writing anything to disk.
// Archives nested inside it are not opened.
func ReadHestiaBackup(ctx context.Context, r io.Reader) (HestiaPlan, error) {
	// ref: 84fc8f8b1995
	br := bufio.NewReader(r)
	var src io.Reader = br
	if magic, err := br.Peek(2); err == nil && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return HestiaPlan{}, fmt.Errorf("%w: bad gzip: %w", ErrNotHestiaBackup, err)
		}
		defer func() { _ = gz.Close() }()
		src = gz
	}
	h := &hestiaRead{sites: map[string]*HestiaSite{}, databases: map[string]*HestiaDatabase{}, mail: map[string]bool{}, dns: map[string]bool{}}
	tr := tar.NewReader(src)
	for {
		if err := ctx.Err(); err != nil {
			return HestiaPlan{}, err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, tar.ErrHeader) {
			return HestiaPlan{}, fmt.Errorf("%w: not a tar archive", ErrNotHestiaBackup)
		}
		if err != nil {
			return HestiaPlan{}, fmt.Errorf("platformimport: read Hestia backup: %w", err)
		}
		if path.Clean(hdr.Name) == "." {
			continue
		}
		name, err := sourceupload.CleanEntry(hdr.Name)
		if err != nil {
			return HestiaPlan{}, err
		}
		if err := admitEntry(&h.entries, &h.bytes, name, hdr.Size); err != nil {
			return HestiaPlan{}, err
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			h.symlinks++
		case tar.TypeReg:
			if err := h.file(tr, strings.Split(name, "/"), hdr.Size); err != nil {
				return HestiaPlan{}, err
			}
		}
	}
	if !h.found {
		return HestiaPlan{}, ErrNotHestiaBackup
	}
	return h.plan(), nil
}

// hestiaConfDir also accepts the older Vesta layout.
func hestiaConfDir(dir string) bool { return dir == "hestia" || dir == "vesta" }

func (h *hestiaRead) site(domain string) (*HestiaSite, error) {
	domain = clip(domain)
	if err := room(h.sites, domain); err != nil {
		return nil, err
	}
	if h.sites[domain] == nil {
		h.sites[domain] = &HestiaSite{Domain: domain}
	}
	return h.sites[domain], nil
}

func (h *hestiaRead) database(name string) (*HestiaDatabase, error) {
	name = clip(name)
	if err := room(h.databases, name); err != nil {
		return nil, err
	}
	if h.databases[name] == nil {
		h.databases[name] = &HestiaDatabase{Name: name, Engine: "mysql"}
	}
	return h.databases[name], nil
}

func addName(set map[string]bool, name string) error {
	name = clip(name)
	if err := room(set, name); err != nil {
		return err
	}
	set[name] = true
	return nil
}

func (h *hestiaRead) file(tr io.Reader, parts []string, size int64) error {
	top, base := parts[0], parts[len(parts)-1]
	switch {
	case top == "web" && len(parts) == 4 && hestiaConfDir(parts[2]) && base == "web.conf":
		h.found = true
		s, err := h.site(parts[1])
		if err != nil {
			return err
		}
		return h.conf(tr, size, func(kv map[string]string) {
			s.Backend = clip(kv["BACKEND"])
			for _, a := range strings.Split(kv["ALIAS"], ",") {
				if a = clip(strings.TrimSpace(a)); a != "" {
					s.Aliases = append(s.Aliases, a)
				}
			}
		})
	case top == "web" && len(parts) == 3 && strings.HasPrefix(base, "domain_data.tar"):
		s, err := h.site(parts[1])
		if err != nil {
			return err
		}
		s.Bytes += size
	case top == "web" && len(parts) > 3 && strings.HasSuffix(base, ".crt"):
		h.certs++
	case top == "db" && len(parts) == 4 && hestiaConfDir(parts[2]) && base == "db.conf":
		h.found = true
		d, err := h.database(parts[1])
		if err != nil {
			return err
		}
		return h.conf(tr, size, func(kv map[string]string) {
			if kv["TYPE"] == "pgsql" {
				d.Engine = "postgres"
			}
		})
	case top == "db" && len(parts) == 3 && strings.Contains(base, ".sql"):
		d, err := h.database(parts[1])
		if err != nil {
			return err
		}
		d.Bytes += size
	case top == "mail" && len(parts) > 2:
		return addName(h.mail, parts[1])
	case top == "dns" && len(parts) > 2:
		return addName(h.dns, parts[1])
	case top == "cron" && base == "cron.conf":
		return h.lines(tr, size, func(line string) {
			if strings.HasPrefix(line, "JOB=") {
				h.cron++
			}
		})
	case hestiaConfDir(top) && base == "user.conf":
		h.found = true
	}
	return nil
}

func (h *hestiaRead) lines(tr io.Reader, size int64, fn func(string)) error {
	if size > cpanelMaxMeta {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(tr, cpanelMaxMeta))
	if err != nil {
		return fmt.Errorf("platformimport: read Hestia settings: %w", err)
	}
	if h.kept += int64(len(body)); h.kept > cpanelMaxAllMeta {
		return fmt.Errorf("%w: account settings are past the read limit", sourceupload.ErrTooLarge)
	}
	for _, line := range strings.Split(string(body), "\n") {
		fn(strings.TrimSpace(line))
	}
	return nil
}

var hestiaPair = lazyre.New(`([A-Z0-9_]+)='([^']*)'`)

// conf reads KEY='value' lines. Callers take only the keys they need, so password hashes stay unread.
func (h *hestiaRead) conf(tr io.Reader, size int64, fn func(map[string]string)) error {
	return h.lines(tr, size, func(line string) {
		kv := map[string]string{}
		for _, m := range hestiaPair.FindAllStringSubmatch(line, -1) {
			kv[m[1]] = m[2]
		}
		if len(kv) > 0 {
			fn(kv)
		}
	})
}

func sortedNames(set map[string]bool) []string {
	out := []string{}
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (h *hestiaRead) plan() HestiaPlan {
	p := HestiaPlan{
		Sites: []HestiaSite{}, Databases: []HestiaDatabase{}, NotMoved: []string{},
		MailDomains: sortedNames(h.mail), DNSZones: sortedNames(h.dns), CronJobs: h.cron,
	}
	for _, s := range h.sites {
		p.Sites = append(p.Sites, *s)
	}
	sort.Slice(p.Sites, func(i, j int) bool { return p.Sites[i].Domain < p.Sites[j].Domain })
	for _, d := range h.databases {
		p.Databases = append(p.Databases, *d)
	}
	sort.Slice(p.Databases, func(i, j int) bool { return p.Databases[i].Name < p.Databases[j].Name })
	note := func(n int, format string) {
		if n > 0 {
			p.NotMoved = append(p.NotMoved, fmt.Sprintf(format, n))
		}
	}
	note(len(p.MailDomains), "%d mail domain(s): there is no built in mail server, move mail to a mail provider")
	note(p.CronJobs, "%d cron job(s): recreate as scheduled jobs")
	note(len(p.Databases), "%d database(s): user names, passwords and grants are not carried over")
	note(len(p.DNSZones), "%d DNS zone(s): recreate the records with your DNS provider")
	note(h.certs, "%d certificate file(s): certificates are issued again automatically")
	note(h.symlinks, "%d link(s) in the backup: not followed")
	return p
}
