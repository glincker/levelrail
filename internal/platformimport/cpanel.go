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
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// ErrNotCPanelBackup is returned for an archive with none of the parts of an account backup.
var ErrNotCPanelBackup = errors.New("platformimport: not a cPanel account backup")

// ErrTooLarge is returned for a backup past the read limits.
var ErrTooLarge = errors.New("platformimport: backup too large")

// CleanEntryFunc returns the safe form of an archive entry name, or refuses it.
type CleanEntryFunc func(name string) (string, error)

const (
	cpanelMaxEntries = 1_000_000
	cpanelMaxBytes   = 64 << 30
	cpanelMaxMeta    = 1 << 20
	cpanelMaxAllMeta = 64 << 20
	cpanelMaxNames   = 100_000 // distinct names of one kind kept in memory
	cpanelMaxPath    = 4096
)

// admitEntry counts one archive entry against the read limits. The size is compared before it
// is added, so a header claiming a huge size cannot wrap the total.
func admitEntry(entries *int, total *int64, name string, size int64) error {
	// ref: 9cb204ba7406
	size = max(size, 0)
	if *entries >= cpanelMaxEntries || size > cpanelMaxBytes-*total || len(name) > cpanelMaxPath {
		return fmt.Errorf("%w: backup is past the read limit", ErrTooLarge)
	}
	*entries++
	*total += size
	return nil
}

// room refuses a new name once a map already holds as many as one backup may have.
func room[V any](m map[string]V, key string) error {
	if _, ok := m[key]; !ok && len(m) >= cpanelMaxNames {
		return fmt.Errorf("%w: backup holds too many names", ErrTooLarge)
	}
	return nil
}

// CPanelSite is one website of the account. Files and Bytes exclude nested sites.
type CPanelSite struct {
	Domain       string `json:"domain"`
	Kind         string `json:"kind"`
	DocumentRoot string `json:"document_root,omitempty"`
	PHPVersion   string `json:"php_version,omitempty"`
	Files        int    `json:"files"`
	Bytes        int64  `json:"bytes"`
}

// CPanelDatabase is one database dump found in the archive.
type CPanelDatabase struct {
	Name   string `json:"name"`
	Engine string `json:"engine"`
	Bytes  int64  `json:"bytes"`
}

// CPanelMailbox is one mail account.
type CPanelMailbox struct {
	Address string `json:"address"`
	Bytes   int64  `json:"bytes"`
}

// CPanelPlan is what an account backup holds. Reading it changes nothing.
type CPanelPlan struct {
	Account       string           `json:"account,omitempty"`
	PrimaryDomain string           `json:"primary_domain,omitempty"`
	Sites         []CPanelSite     `json:"sites"`
	Databases     []CPanelDatabase `json:"databases"`
	Mailboxes     []CPanelMailbox  `json:"mailboxes"`
	NotMoved      []string         `json:"not_moved"`
}

type cpanelDirStat struct {
	files int
	bytes int64
}

type cpanelRead struct {
	clean   CleanEntryFunc
	entries int
	bytes   int64
	kept    int64

	found     bool
	account   string
	meta      map[string][]byte // userdata, homedir/etc passwd and cron files
	dirs      map[string]cpanelDirStat
	databases map[string]CPanelDatabase
	mail      map[string]int64

	dnsZones, certs, symlinks, htaccess, forwarders, ftp int
}

// ReadCPanelBackup reads a .tar.gz account backup without writing anything to disk.
func ReadCPanelBackup(ctx context.Context, r io.Reader, clean CleanEntryFunc) (CPanelPlan, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return CPanelPlan{}, fmt.Errorf("%w: not gzip: %w", ErrNotCPanelBackup, err)
	}
	defer func() { _ = gz.Close() }()
	c := &cpanelRead{clean: clean, meta: map[string][]byte{}, dirs: map[string]cpanelDirStat{}, databases: map[string]CPanelDatabase{}, mail: map[string]int64{}}
	if err := c.walk(ctx, tar.NewReader(gz), ""); err != nil {
		return CPanelPlan{}, err
	}
	if !c.found {
		return CPanelPlan{}, ErrNotCPanelBackup
	}
	return c.plan()
}

var cpanelTopDirs = []string{"cp", "userdata", "homedir", "homedir.tar", "mysql", "mysql.sql", "psql", "cron", "dnszones", "sslcerts", "sslkeys", "va", "vad", "version"}

// walk reads one tar stream; prefix is "homedir/" inside a nested homedir.tar.
func (c *cpanelRead) walk(ctx context.Context, tr *tar.Reader, prefix string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("platformimport: read cPanel backup: %w", err)
		}
		if path.Clean(hdr.Name) == "." {
			continue
		}
		name, err := c.clean(hdr.Name)
		if err != nil {
			return err
		}
		if prefix == "" {
			if first, rest, ok := strings.Cut(name, "/"); !slices.Contains(cpanelTopDirs, first) {
				if !ok {
					continue
				}
				name = rest
			}
		}
		name = prefix + name
		if err := admitEntry(&c.entries, &c.bytes, name, hdr.Size); err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			c.symlinks++
		case tar.TypeReg:
			if name == "homedir.tar" && prefix == "" {
				c.found = true
				if err := c.walk(ctx, tar.NewReader(tr), "homedir/"); err != nil {
					return err
				}
				continue
			}
			if err := c.file(tr, name, hdr.Size); err != nil {
				return err
			}
		}
	}
}

func (c *cpanelRead) file(tr io.Reader, name string, size int64) error {
	parts := strings.Split(name, "/")
	top, base := parts[0], parts[len(parts)-1]
	keep := false
	switch {
	case top == "cp" && len(parts) == 2:
		c.found, c.account = true, base
	case top == "userdata" && len(parts) == 2:
		c.found, keep = true, true
	case top == "cron" && len(parts) == 2:
		keep = true
	case (top == "mysql" || top == "psql") && len(parts) == 2:
		if err := c.database(top, base, size); err != nil {
			return err
		}
	case top == "dnszones" && strings.HasSuffix(base, ".db"):
		c.dnsZones++
	case top == "sslcerts":
		c.certs++
	case top == "va" && size > 0:
		c.forwarders++
	case top == "homedir" && len(parts) > 1:
		c.found = true
		rel := parts[1:]
		if base == ".htaccess" {
			c.htaccess++
		}
		switch {
		case rel[0] == "etc" && len(rel) == 3 && base == "passwd":
			keep = true
		case rel[0] == "etc" && (base == "proftpdpasswd" || rel[1] == "ftpd"):
			c.ftp++
		case rel[0] == "mail" && len(rel) > 3 && !strings.HasPrefix(rel[1], "."):
			addr := clip(rel[2]) + "@" + clip(rel[1])
			if err := room(c.mail, addr); err != nil {
				return err
			}
			c.mail[addr] += size
		case len(rel) > 1:
			dir := strings.Join(rel[:len(rel)-1], "/")
			if err := room(c.dirs, dir); err != nil {
				return err
			}
			st := c.dirs[dir]
			st.files++
			st.bytes += size
			c.dirs[dir] = st
		}
	}
	if !keep || size > cpanelMaxMeta {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(tr, cpanelMaxMeta))
	if err != nil {
		return fmt.Errorf("platformimport: read %q: %w", name, err)
	}
	if c.kept += int64(len(body)); c.kept > cpanelMaxAllMeta {
		return fmt.Errorf("%w: account settings are past the read limit", ErrTooLarge)
	}
	if err := room(c.meta, name); err != nil {
		return err
	}
	c.meta[name] = body
	return nil
}

func (c *cpanelRead) database(dir, base string, size int64) error {
	engine, ext := "mysql", ".sql"
	if dir == "psql" {
		engine, ext = "postgres", ".tar"
	}
	db, ok := strings.CutSuffix(base, ext)
	if !ok || db == "" {
		return nil
	}
	c.found = true
	key := engine + "/" + db
	if err := room(c.databases, key); err != nil {
		return err
	}
	c.databases[key] = CPanelDatabase{Name: clip(db), Engine: engine, Bytes: size}
	return nil
}

// clip drops control and format characters (direction marks) so archive names are safe to print.
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	if len(s) > 253 {
		cut := 253
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}

type cpanelMain struct {
	Main   string            `yaml:"main_domain"`
	Addon  map[string]string `yaml:"addon_domains"`
	Sub    []string          `yaml:"sub_domains"`
	Parked []string          `yaml:"parked_domains"`
}

type cpanelVhost struct {
	DocumentRoot string `yaml:"documentroot"`
	PHPVersion   string `yaml:"phpversion"`
}

func (c *cpanelRead) sites() (string, []CPanelSite, error) {
	var m cpanelMain
	if body, ok := c.meta["userdata/main"]; ok {
		if err := yaml.Unmarshal(body, &m); err != nil {
			return "", nil, fmt.Errorf("platformimport: parse userdata/main: %w", err)
		}
	}
	sites := []CPanelSite{}
	add := func(domain, vhostName, kind string) error {
		var v cpanelVhost
		if body, ok := c.meta["userdata/"+vhostName]; ok {
			if err := yaml.Unmarshal(body, &v); err != nil {
				return fmt.Errorf("platformimport: parse userdata for %q: %w", clip(vhostName), err)
			}
		}
		sites = append(sites, CPanelSite{Domain: clip(domain), Kind: kind, DocumentRoot: homeRelative(clip(v.DocumentRoot)), PHPVersion: clip(v.PHPVersion)})
		return nil
	}
	var errs []error
	if m.Main != "" {
		errs = append(errs, add(m.Main, m.Main, "main"))
	}
	backing := map[string]bool{}
	for domain, sub := range m.Addon {
		backing[sub] = true
		errs = append(errs, add(domain, sub, "addon"))
	}
	for _, d := range m.Sub {
		if !backing[d] {
			errs = append(errs, add(d, d, "subdomain"))
		}
	}
	for _, d := range m.Parked {
		sites = append(sites, CPanelSite{Domain: clip(d), Kind: "parked"})
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Domain < sites[j].Domain })
	c.sizeSites(sites)
	return clip(m.Main), sites, errors.Join(errs...)
}

// homeRelative turns /home/user/public_html into public_html.
func homeRelative(root string) string {
	parts := strings.Split(strings.Trim(path.Clean("/"+root), "/"), "/")
	if len(parts) > 2 && strings.HasPrefix(parts[0], "home") {
		return strings.Join(parts[2:], "/")
	}
	return ""
}

// sizeSites counts each directory once, against the deepest document root that holds it.
func (c *cpanelRead) sizeSites(sites []CPanelSite) {
	for dir, st := range c.dirs {
		best := -1
		for i, s := range sites {
			root := s.DocumentRoot
			if root == "" || (dir != root && !strings.HasPrefix(dir, root+"/")) {
				continue
			}
			if best < 0 || len(root) > len(sites[best].DocumentRoot) {
				best = i
			}
		}
		if best >= 0 {
			sites[best].Files += st.files
			sites[best].Bytes += st.bytes
		}
	}
}

func (c *cpanelRead) mailboxes() ([]CPanelMailbox, error) {
	for name, body := range c.meta {
		parts := strings.Split(name, "/")
		if len(parts) != 4 || parts[1] != "etc" {
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(string(body)))
		for sc.Scan() {
			if user, _, ok := strings.Cut(sc.Text(), ":"); ok && user != "" {
				addr := clip(user) + "@" + clip(parts[2])
				if err := room(c.mail, addr); err != nil {
					return nil, err
				}
				c.mail[addr] += 0
			}
		}
	}
	out := []CPanelMailbox{}
	for addr, size := range c.mail {
		out = append(out, CPanelMailbox{Address: addr, Bytes: size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out, nil
}

func (c *cpanelRead) cronJobs() int {
	n := 0
	for name, body := range c.meta {
		if !strings.HasPrefix(name, "cron/") {
			continue
		}
		for _, line := range strings.Split(string(body), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && !strings.HasPrefix(fields[0], "#") && !strings.Contains(fields[0], "=") {
				n++
			}
		}
	}
	return n
}

func (c *cpanelRead) plan() (CPanelPlan, error) {
	primary, sites, err := c.sites()
	if err != nil {
		return CPanelPlan{}, err
	}
	mailboxes, err := c.mailboxes()
	if err != nil {
		return CPanelPlan{}, err
	}
	p := CPanelPlan{Account: clip(c.account), PrimaryDomain: primary, Sites: sites, Databases: []CPanelDatabase{}, Mailboxes: mailboxes, NotMoved: []string{}}
	for _, db := range c.databases {
		p.Databases = append(p.Databases, db)
	}
	sort.Slice(p.Databases, func(i, j int) bool { return p.Databases[i].Name < p.Databases[j].Name })
	note := func(n int, format string) {
		if n > 0 {
			p.NotMoved = append(p.NotMoved, fmt.Sprintf(format, n))
		}
	}
	note(len(p.Mailboxes), "%d mailbox(es): there is no built in mail server, move mail to a mail provider")
	note(c.forwarders, "%d email forwarder file(s): set up at your mail provider")
	note(c.ftp, "%d FTP account file(s): deploy from git or upload an archive instead")
	note(c.cronJobs(), "%d cron job(s): recreate as scheduled jobs")
	note(len(p.Databases), "%d database(s): user names, passwords and grants are not carried over")
	note(c.dnsZones, "%d DNS zone(s): recreate the records with your DNS provider")
	note(c.certs, "%d certificate file(s): certificates are issued again automatically")
	note(c.htaccess, "%d .htaccess file(s): rewrite and access rules need to be redone")
	note(c.symlinks, "%d link(s) in the home directory: not followed")
	return p, nil
}
