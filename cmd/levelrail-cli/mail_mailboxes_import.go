package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	mailImportMaxBytes    = 256 << 10
	mailImportMaxRows     = 500
	mailImportMaxRowBytes = 4096
	mailImportMaxTargets  = 50
	// mailImportLineReserve is the disk space set aside per password line, on top of the address.
	mailImportLineReserve = 512
	// mailImportRowTimeout bounds the request in flight, which an interrupt lets finish.
	mailImportRowTimeout = time.Minute
)

const (
	mailImportCreate     = "would create"
	mailImportCreated    = "created"
	mailImportExists     = "already there"
	mailImportRefused    = "refused"
	mailImportUnclear    = "unclear"
	mailImportNotChecked = "not checked"
	mailImportNotTried   = "not tried"
)

const (
	mailImportMailbox = "mailbox"
	mailImportAlias   = "alias"
)

var (
	mailImportLocal  = regexp.MustCompile(`^[\p{L}\p{N}._+=-]{1,64}$`)
	mailImportDomain = regexp.MustCompile(`^[\p{L}\p{N}-]+(\.[\p{L}\p{N}-]+)+$`)
)

// mailImportSignals is cancelled by Ctrl-C or SIGTERM; a variable so tests can interrupt a run.
var mailImportSignals = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

type mailImportRow struct {
	Line     int      `json:"line"`
	Kind     string   `json:"kind"`
	Address  string   `json:"address,omitempty"`
	Targets  []string `json:"targets,omitempty"`
	Linked   bool     `json:"linked,omitempty"`
	Status   string   `json:"status"`
	Reason   string   `json:"reason,omitempty"`
	Password string   `json:"password,omitempty"`

	linkedUser string
}

func (r *mailImportRow) set(status, reason string) { r.Status, r.Reason = status, reason }

type mailImportResult struct {
	DryRun        bool            `json:"dry_run"`
	PasswordsFile string          `json:"passwords_file,omitempty"`
	Rows          []mailImportRow `json:"rows"`
	Error         string          `json:"error,omitempty"`

	refusal error
	shown   bool
}

type mailImportOpts struct {
	file, passwordsOut       string
	printPasswords, dry, yes bool
}

// mailImportServerError keeps the API error's type for exit codes while cleaning its text for the terminal.
type mailImportServerError struct {
	what string
	err  error
}

func (e *mailImportServerError) Error() string {
	// ref: 00bb12ad34d5
	return e.what + ": " + sanitizeServerText(e.err.Error())
}

func (e *mailImportServerError) Unwrap() error { return e.err }

// parseMailImport reads the CSV list. No error or reason quotes a cell, since a list may hold passwords.
func parseMailImport(data []byte) ([]mailImportRow, error) {
	cr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, newValidationError("the list needs a CSV header line: address,targets,linked_user")
	}
	columns, err := mailImportColumns(header)
	if err != nil {
		return nil, err
	}
	var rows []mailImportRow
	for {
		record, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, newValidationError("line %d: not valid CSV", pe.StartLine)
			}
			return nil, newValidationError("the list is not valid CSV")
		}
		line, _ := cr.FieldPos(0)
		if len(rows) == mailImportMaxRows {
			return nil, newValidationError("the list has more than %d rows: split it", mailImportMaxRows)
		}
		rows = append(rows, parseMailImportRow(line, record, columns, len(header)))
	}
	if len(rows) == 0 {
		return nil, newValidationError("the list has no rows")
	}
	return rows, nil
}

func mailImportColumns(header []string) (map[string]int, error) {
	columns := map[string]int{}
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(h))
		switch {
		case strings.Contains(name, "password") || name == "pass" || name == "pwd":
			return nil, newValidationError("passwords in the list are not used, Levelrail generates them: remove column %d", i+1)
		case name != "address" && name != "targets" && name != "linked_user":
			return nil, newValidationError("column %d of the header is not known: use address, targets, linked_user", i+1)
		}
		if _, dup := columns[name]; dup {
			return nil, newValidationError("column %d of the header repeats another", i+1)
		}
		columns[name] = i
	}
	if _, ok := columns["address"]; !ok {
		return nil, newValidationError("the header needs an address column")
	}
	return columns, nil
}

func parseMailImportRow(line int, record []string, columns map[string]int, width int) mailImportRow {
	cell := func(name string) string {
		i, ok := columns[name]
		if !ok || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}
	row := mailImportRow{Line: line, Kind: mailImportMailbox}
	targets := strings.FieldsFunc(cell("targets"), func(r rune) bool { return r == ' ' || r == ';' || r == ',' })
	if len(targets) > 0 {
		row.Kind = mailImportAlias
	}
	size := 0
	for _, c := range record {
		size += len(c)
	}
	if size > mailImportMaxRowBytes {
		row.set(mailImportRefused, "the row is too long")
		return row
	}
	address, reason := mailImportAddress(cell("address"))
	if reason != "" {
		row.set(mailImportRefused, reason)
		return row
	}
	row.Address = address
	if len(record) > width {
		row.set(mailImportRefused, "the row has more cells than the header")
		return row
	}
	for _, t := range targets {
		target, bad := mailImportAddress(t)
		if bad != "" {
			row.Targets = nil
			row.set(mailImportRefused, "a target is not an address")
			return row
		}
		if !slices.Contains(row.Targets, target) {
			row.Targets = append(row.Targets, target)
		}
	}
	row.linkedUser = cell("linked_user")
	row.Linked = row.linkedUser != ""
	switch {
	case len(row.Targets) > mailImportMaxTargets:
		row.Targets = nil
		row.set(mailImportRefused, "an alias has too many targets")
	case row.Kind == mailImportAlias && row.Linked:
		row.set(mailImportRefused, "an alias cannot have a linked user")
	}
	return row
}

func mailImportAddress(s string) (address, reason string) {
	i := strings.LastIndexByte(s, '@')
	if i >= 0 && (i == 0 || strings.Contains(s[:i], "*")) {
		return "", "catch-all addresses are not imported"
	}
	if i < 0 || !mailImportLocal.MatchString(s[:i]) || !mailImportDomain.MatchString(s[i+1:]) {
		return "", "not an address"
	}
	return strings.ToLower(s), ""
}

func mailImportDomainOf(address string) string {
	return address[strings.LastIndexByte(address, '@')+1:]
}

// mailImportState is what the server holds now.
type mailImportState struct {
	teams     map[string]string // claimed domain to team
	mailboxes map[string]string // address to team
	aliases   map[string][]string
	unread    map[string]bool // domains whose aliases could not be read
}

func mailImportStops(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized ||
		apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusTooManyRequests)
}

func readMailImportState(ctx context.Context, client *Client, rows []mailImportRow) (mailImportState, error) {
	state := mailImportState{teams: map[string]string{}, mailboxes: map[string]string{}, aliases: map[string][]string{}, unread: map[string]bool{}}
	domains, err := client.MailDomains(ctx)
	if err != nil {
		return state, &mailImportServerError{"list mail domains", err}
	}
	for _, d := range domains {
		state.teams[strings.ToLower(d.Domain)] = d.TeamID
	}
	boxes, err := client.Mailboxes(ctx, "")
	if err != nil {
		return state, &mailImportServerError{"list mailboxes", err}
	}
	for _, m := range boxes {
		state.mailboxes[strings.ToLower(m.Address)] = m.TeamID
	}
	read := map[string]bool{}
	for _, r := range rows {
		if r.Status != "" {
			continue
		}
		domain := mailImportDomainOf(r.Address)
		if _, served := state.teams[domain]; !served || read[domain] {
			continue
		}
		read[domain] = true
		aliases, err := client.MailAliases(ctx, domain)
		if mailImportStops(err) {
			return state, &mailImportServerError{"list mail aliases", err}
		}
		if err != nil {
			state.unread[domain] = true
			continue
		}
		for _, a := range aliases {
			state.aliases[strings.ToLower(a.Address)] = a.Targets
		}
	}
	return state, nil
}

func mailImportSameTargets(a, b []string) bool {
	norm := func(in []string) []string {
		out := make([]string, 0, len(in))
		for _, s := range in {
			out = append(out, strings.ToLower(s))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(norm(a), norm(b))
}

// mailImportLoops reports whether following aliases from the targets leads back to address.
func mailImportLoops(address string, targets []string, graph map[string][]string) bool {
	seen := map[string]bool{}
	queue := slices.Clone(targets)
	for len(queue) > 0 {
		next := strings.ToLower(queue[0])
		queue = queue[1:]
		if next == address {
			return true
		}
		if !seen[next] {
			seen[next] = true
			queue = append(queue, graph[next]...)
		}
	}
	return false
}

// planMailImport gives every row its planned status before anything is written.
func planMailImport(rows []mailImportRow, state mailImportState) {
	first := map[string]int{}
	graph := map[string][]string{}
	for a, t := range state.aliases {
		graph[a] = t
	}
	for _, r := range rows {
		if r.Kind == mailImportAlias && r.Address != "" {
			graph[r.Address] = append(slices.Clone(graph[r.Address]), r.Targets...)
		}
	}
	coming := map[string]string{}
	for a, team := range state.mailboxes {
		coming[a] = team
	}
	// Mailbox rows go first, so that alias targets are judged against what will exist.
	for _, kind := range []string{mailImportMailbox, mailImportAlias} {
		for i := range rows {
			r := &rows[i]
			if r.Address == "" || r.Kind != kind {
				continue
			}
			if line, dup := first[r.Address]; dup {
				r.set(mailImportRefused, fmt.Sprintf("same address as line %d", line))
				continue
			}
			first[r.Address] = r.Line
			if r.Status != "" {
				continue
			}
			planMailImportRow(r, state, coming, graph)
			if r.Kind == mailImportMailbox && r.Status == mailImportCreate {
				coming[r.Address] = state.teams[mailImportDomainOf(r.Address)]
			}
		}
	}
}

func planMailImportRow(r *mailImportRow, state mailImportState, coming map[string]string, graph map[string][]string) {
	domain := mailImportDomainOf(r.Address)
	team, served := state.teams[domain]
	current, isAlias := state.aliases[r.Address]
	_, isMailbox := state.mailboxes[r.Address]
	switch {
	case !served:
		r.set(mailImportRefused, "the domain is not served here or belongs to another team")
	case state.unread[domain]:
		r.set(mailImportNotChecked, "the aliases of this domain could not be read")
	case r.Kind == mailImportMailbox && isAlias:
		r.set(mailImportRefused, "this address is an alias")
	case r.Kind == mailImportMailbox && isMailbox:
		r.set(mailImportExists, "left as it is, the password is unchanged")
	case r.Kind == mailImportMailbox:
		r.set(mailImportCreate, "")
	case isMailbox:
		r.set(mailImportRefused, "this address is a mailbox")
	case isAlias && mailImportSameTargets(current, r.Targets):
		r.set(mailImportExists, "")
	case isAlias:
		r.set(mailImportRefused, "an alias with other targets exists, it is left as it is")
	case mailImportLoops(r.Address, r.Targets, graph):
		r.set(mailImportRefused, "the alias loops back to itself")
	default:
		for _, t := range r.Targets {
			if _, alias := graph[t]; alias {
				r.set(mailImportRefused, "a target is an alias, only mailboxes can receive")
				return
			}
			if owner, ok := coming[t]; !ok || owner != team {
				r.set(mailImportRefused, "a target is not a mailbox of this team that exists or will be created")
				return
			}
		}
		r.set(mailImportCreate, "")
	}
}

// mailImportPasswords writes each password as soon as it arrives, into space reserved before the first one.
type mailImportPasswords struct {
	path    string
	f       *os.File
	off     int64
	written int
}

func openMailImportPasswords(path string, rows []mailImportRow) (*mailImportPasswords, error) {
	f, err := openSecretFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return nil, newValidationError("cannot create the password file, it must not exist yet: %v", err)
	}
	p := &mailImportPasswords{path: path, f: f}
	size := mailImportLineReserve
	for _, r := range rows {
		if r.Kind == mailImportMailbox && r.Status == mailImportCreate {
			size += len(r.Address) + mailImportLineReserve
		}
	}
	_, err = f.Write(bytes.Repeat([]byte("\n"), size))
	if err == nil {
		err = p.line("address", "password")
	}
	if err != nil {
		return nil, newValidationError("cannot write the password file, nothing was created: %v", errors.Join(err, f.Close(), os.Remove(path)))
	}
	return p, nil
}

func (p *mailImportPasswords) line(address, password string) error {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.Write([]string{address, password}); err != nil {
		return err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	n, err := p.f.WriteAt(b.Bytes(), p.off)
	p.off += int64(n)
	if err != nil {
		return err
	}
	return p.f.Sync()
}

// close cuts the unused reserve and removes a file that never received a password.
func (p *mailImportPasswords) close() error {
	if p.written == 0 {
		return errors.Join(p.f.Close(), os.Remove(p.path))
	}
	return errors.Join(p.f.Truncate(p.off), p.f.Close())
}

type mailImportRun struct {
	ctx         context.Context
	interrupted context.Context
	// show receives each password as it arrives; nil keeps them for the final document.
	show   io.Writer
	client *Client
	prog   string
	res    *mailImportResult
	pw     *mailImportPasswords
}

func mailImportExistsReason(prog, address string) string {
	return fmt.Sprintf("left as it is, the password is unchanged; if you never got it, set a new one with: %s mail mailboxes passwd %s", prog, address)
}

func (m *mailImportRun) resetHint(address string) string {
	return fmt.Sprintf("set a new password with: %s mail mailboxes passwd %s", m.prog, address)
}

// refused records a clear refusal and returns an error when the whole run must stop.
func (m *mailImportRun) refused(r *mailImportRow, apiErr *apiclient.APIError) error {
	r.set(mailImportRefused, sanitizeServerText(apiErr.Message))
	wrapped := &mailImportServerError{fmt.Sprintf("line %d", r.Line), apiErr}
	if m.res.refusal == nil {
		m.res.refusal = wrapped
	}
	if mailImportStops(apiErr) {
		return wrapped
	}
	return nil
}

func mailImportClearRefusal(err error) (*apiclient.APIError, bool) {
	var apiErr *apiclient.APIError
	ok := errors.As(err, &apiErr) && apiErr.StatusCode >= http.StatusBadRequest &&
		apiErr.StatusCode < http.StatusInternalServerError && apiErr.StatusCode != http.StatusRequestTimeout
	return apiErr, ok
}

func (m *mailImportRun) mailbox(r *mailImportRow, printPasswords bool) error {
	secret, err := m.client.CreateMailbox(m.ctx, r.Address, r.linkedUser)
	if err == nil && secret.Password != "" {
		r.set(mailImportCreated, "")
		if printPasswords && m.show == nil {
			r.Password = secret.Password
			return nil
		}
		if printPasswords {
			if _, werr := fmt.Fprintf(m.show, "%s password: %s\n", r.Address, secret.Password); werr != nil {
				r.set(mailImportCreated, "the password could not be printed, "+m.resetHint(r.Address))
				return fmt.Errorf("line %d: print the password: %w", r.Line, werr)
			}
			m.res.shown = true
			return nil
		}
		if werr := m.pw.line(r.Address, secret.Password); werr != nil {
			r.set(mailImportCreated, "the password could not be saved, "+m.resetHint(r.Address))
			return fmt.Errorf("line %d: write the password file: %w", r.Line, werr)
		}
		m.pw.written++
		return nil
	}
	apiErr, definite := mailImportClearRefusal(err)
	if definite && apiErr.StatusCode != http.StatusConflict {
		return m.refused(r, apiErr)
	}
	boxes, lerr := m.client.Mailboxes(m.ctx, mailImportDomainOf(r.Address))
	listed := slices.ContainsFunc(boxes, func(b apiclient.Mailbox) bool { return strings.EqualFold(b.Address, r.Address) })
	switch {
	case definite && lerr == nil && listed:
		r.set(mailImportExists, mailImportExistsReason(m.prog, r.Address))
	case definite:
		if stop := m.refused(r, apiErr); stop != nil {
			return stop
		}
	case lerr != nil:
		r.set(mailImportUnclear, "no clear answer and the mailboxes could not be read; if it exists, "+m.resetHint(r.Address))
		return &mailImportServerError{fmt.Sprintf("line %d: list mailboxes", r.Line), lerr}
	case listed:
		r.set(mailImportUnclear, "the mailbox exists but its password did not arrive, "+m.resetHint(r.Address))
	default:
		r.set(mailImportUnclear, "no clear answer and the mailbox is not listed; run again, and if it then exists, "+m.resetHint(r.Address))
	}
	if lerr != nil {
		return &mailImportServerError{fmt.Sprintf("line %d: list mailboxes", r.Line), lerr}
	}
	return nil
}

func (m *mailImportRun) alias(r *mailImportRow) error {
	_, err := m.client.AddMailAlias(m.ctx, r.Address, r.Targets)
	if err == nil {
		r.set(mailImportCreated, "")
		return nil
	}
	apiErr, definite := mailImportClearRefusal(err)
	if definite && apiErr.StatusCode != http.StatusConflict {
		return m.refused(r, apiErr)
	}
	aliases, lerr := m.client.MailAliases(m.ctx, mailImportDomainOf(r.Address))
	if lerr != nil {
		r.set(mailImportUnclear, "no clear answer and the aliases could not be read; run again")
		return &mailImportServerError{fmt.Sprintf("line %d: list mail aliases", r.Line), lerr}
	}
	i := slices.IndexFunc(aliases, func(a apiclient.MailAlias) bool { return strings.EqualFold(a.Address, r.Address) })
	same := i >= 0 && mailImportSameTargets(aliases[i].Targets, r.Targets)
	switch {
	case same && definite:
		r.set(mailImportExists, "")
	case same:
		r.set(mailImportCreated, "")
	case definite:
		return m.refused(r, apiErr)
	default:
		r.set(mailImportUnclear, "no clear answer and the alias is not listed with these targets; run again")
	}
	return nil
}

// apply creates the mailboxes, then the aliases, one at a time.
func (m *mailImportRun) apply(printPasswords bool) error {
	rows := m.res.Rows
	missing := map[string]bool{}
	var stop error
	for _, kind := range []string{mailImportMailbox, mailImportAlias} {
		for i := range rows {
			r := &rows[i]
			if r.Kind != kind || r.Status != mailImportCreate {
				continue
			}
			if stop == nil && m.interrupted.Err() != nil {
				stop = errors.New("interrupted: the rows not tried were not sent")
			}
			// An interrupt never cancels the request in flight, its answer carries the password.
			ctx, cancel := context.WithTimeout(context.Background(), mailImportRowTimeout)
			m.ctx = ctx
			switch {
			case stop != nil:
				r.set(mailImportNotTried, "the run stopped before this row")
			case kind == mailImportMailbox:
				stop = m.mailbox(r, printPasswords)
				// An unclear mailbox may exist: the server judges an alias that points to it.
				missing[r.Address] = r.Status == mailImportRefused
			case slices.ContainsFunc(r.Targets, func(t string) bool { return missing[t] }):
				r.set(mailImportRefused, "a target mailbox was not created")
			default:
				stop = m.alias(r)
			}
			cancel()
		}
	}
	return stop
}

func mailImportCount(rows []mailImportRow, kind, status string) int {
	n := 0
	for _, r := range rows {
		if (kind == "" || r.Kind == kind) && r.Status == status {
			n++
		}
	}
	return n
}

// mailImportOutcome is the error that decides the exit code once every row has its status.
func mailImportOutcome(res mailImportResult) error {
	unclear := mailImportCount(res.Rows, "", mailImportUnclear)
	refused := mailImportCount(res.Rows, "", mailImportRefused)
	unchecked := mailImportCount(res.Rows, "", mailImportNotChecked)
	switch {
	case res.refusal != nil:
		return res.refusal
	case unclear > 0:
		return fmt.Errorf("%d rows ended unclear", unclear)
	case unchecked > 0:
		return fmt.Errorf("%d rows were not checked and %d refused", unchecked, refused)
	case refused > 0:
		return newValidationError("%d rows were refused", refused)
	}
	return nil
}

func printMailImport(w io.Writer, rows []mailImportRow) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "LINE\tKIND\tADDRESS\tSTATUS\tDETAIL")
	for _, r := range rows {
		detail := r.Reason
		if detail == "" && len(r.Targets) > 0 {
			detail = "to " + strings.Join(r.Targets, ", ")
		}
		if r.Linked {
			detail = strings.TrimPrefix(detail+", linked user set", ", ")
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", r.Line, r.Kind, orStr(r.Address, "-"), r.Status, orStr(detail, "-"))
	}
	_ = tw.Flush()
}

func printMailImportPlan(w io.Writer, res mailImportResult) {
	printMailImport(w, res.Rows)
	_, _ = fmt.Fprintln(w, "new mailboxes are empty: old mail is not copied")
}

func printMailImportOutcome(w io.Writer, res mailImportResult) {
	if res.DryRun {
		_, _ = fmt.Fprintln(w, "dry run: nothing was created")
		return
	}
	printMailImport(w, res.Rows)
	if res.PasswordsFile != "" {
		_, _ = fmt.Fprintf(w, "passwords are in %s: hand them out, then delete the file\n", res.PasswordsFile)
	} else if res.shown {
		_, _ = fmt.Fprintln(w, mailShownOnceLine)
	}
}

func readMailImportFile(file string, stdin io.Reader) (data []byte, err error) {
	in := stdin
	if file != "-" {
		f, err := os.Open(file) //nolint:gosec // the user names their own file
		if err != nil {
			return nil, newValidationError("read the list: %v", err)
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	data, err = io.ReadAll(io.LimitReader(in, mailImportMaxBytes+1))
	if err != nil {
		return nil, newValidationError("read the list: %v", err)
	}
	if len(data) > mailImportMaxBytes {
		return nil, newValidationError("the list is larger than %d bytes: split it", mailImportMaxBytes)
	}
	return data, nil
}

// checkMailImportPasswordFlags needs one way to hand out passwords, and only when some will be made.
func checkMailImportPasswordFlags(o mailImportOpts, mailboxes int, of outputFlags) error {
	whole := of.Query == "" && slices.Contains([]outputFormat{outputTable, outputWide, outputJSON, outputYAML}, of.Format)
	switch {
	case o.passwordsOut != "" && o.printPasswords:
		return newValidationError("pass --passwords-out or --print-passwords, not both")
	case o.printPasswords && !whole:
		return newValidationError("--print-passwords needs --output table, wide, json or yaml and no query: other output could drop passwords")
	case o.dry || mailboxes == 0:
		return nil
	case o.passwordsOut == "-":
		return newValidationError("--passwords-out needs a file name")
	case o.passwordsOut == "" && !o.printPasswords:
		return newValidationError("passwords are shown once: pass --passwords-out FILE (a new file) or --print-passwords")
	case o.passwordsOut != "":
		if _, err := os.Lstat(o.passwordsOut); err == nil {
			return newValidationError("the password file exists, it is never overwritten: pass a new name")
		}
	}
	return nil
}

func runMailMailboxesImport(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o mailImportOpts
	c, code, ok := parseDBAccess(prog, "mail mailboxes import", "mail mailboxes import --file FILE (--passwords-out FILE | --print-passwords) [--dry-run] [--yes]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&o.file, "file", "", "CSV list with the columns address,targets,linked_user, or - for stdin")
		fs.StringVar(&o.passwordsOut, "passwords-out", "", "new private file that receives the generated passwords")
		fs.BoolVar(&o.printPasswords, "print-passwords", false, "print the generated passwords instead of writing a file")
		fs.BoolVar(&o.dry, "dry-run", false, "print the plan and create nothing")
		fs.BoolVar(&o.yes, "yes", false, "create without asking")
	})
	if !ok {
		return code
	}
	if o.file == "" {
		_, _ = fmt.Fprintf(stderr, "%s: mail mailboxes import: needs --file\n", prog)
		return exitUsage
	}
	if o.file == "-" && !o.yes && !o.dry {
		return c.fail(newValidationError("reading the list from stdin leaves no way to ask: pass --yes or --dry-run"))
	}
	data, err := readMailImportFile(o.file, stdin)
	if err != nil {
		return c.fail(err)
	}
	rows, err := parseMailImport(data)
	if err != nil {
		return c.fail(err)
	}
	ctx := context.Background()
	state, err := readMailImportState(ctx, c.client, rows)
	if err != nil {
		return c.fail(err)
	}
	planMailImport(rows, state)
	for i := range rows {
		if rows[i].Kind == mailImportMailbox && rows[i].Status == mailImportExists {
			rows[i].Reason = mailImportExistsReason(prog, rows[i].Address)
		}
	}
	res := mailImportResult{DryRun: o.dry, Rows: rows}
	mailboxes := mailImportCount(rows, mailImportMailbox, mailImportCreate)
	aliases := mailImportCount(rows, mailImportAlias, mailImportCreate)
	if err := checkMailImportPasswordFlags(o, mailboxes, c.of); err != nil {
		return c.fail(err)
	}

	create := !o.dry && mailboxes+aliases > 0
	human := c.of.Query == "" && (c.of.Format == outputTable || c.of.Format == outputWide)
	switch {
	case human:
		printMailImportPlan(stdout, res)
	case create && !o.yes:
		printMailImportPlan(stderr, res)
	}
	var runErr error
	if create {
		question := fmt.Sprintf("Create %d mailboxes and %d aliases", mailboxes, aliases)
		if err := confirmAction(stdin, stderr, question, o.yes, "--yes"); err != nil {
			return c.fail(err)
		}
		run := &mailImportRun{client: c.client, prog: prog, res: &res}
		if human && o.printPasswords {
			run.show = stdout
		}
		if mailboxes > 0 && !o.printPasswords {
			if run.pw, err = openMailImportPasswords(o.passwordsOut, rows); err != nil {
				return c.fail(err)
			}
		}
		// Held until the outcome is printed, so a second Ctrl-C cannot cut it off.
		interrupted, release := mailImportSignals()
		defer release()
		run.interrupted = interrupted
		runErr = run.apply(o.printPasswords)
		if run.pw != nil {
			if run.pw.written > 0 {
				res.PasswordsFile = run.pw.path
			}
			if err := run.pw.close(); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("finish the password file: %w", err))
			}
		}
	}
	if runErr == nil {
		runErr = mailImportOutcome(res)
	}
	if runErr != nil {
		res.Error = runErr.Error()
	}
	if written := c.result(res, func() { printMailImportOutcome(stdout, res) }); written != exitOK {
		return written
	}
	if runErr == nil {
		return exitOK
	}
	_, _ = fmt.Fprintln(stderr, runErr.Error())
	return exitCodeForError(runErr)
}
