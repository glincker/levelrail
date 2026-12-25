package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/plugin/egress"
)

const (
	maxDiagLineBytes  = 1024
	minDiagSecretLine = 8
	// docker cuts a tail at this size, so the last line may hold half a secret.
	diagTailCut = 64 << 10
)

// The egress proxy token travels as URL userinfo in the container environment.
var urlUserinfo = regexp.MustCompile(`://[^/\s"']+@`)

// proxyTokenLen is the length of an egress token: 32 random bytes in unpadded base64.
const proxyTokenLen = 43

var proxyTokenRun = regexp.MustCompile(`[A-Za-z0-9_-]{43,}`)

// diagBook keeps, in memory only, what a failed plugin printed.
type diagBook struct {
	mu      sync.Mutex
	entries map[string]diagEntry
}

type diagEntry struct {
	lines      []string
	truncated  bool
	withheld   bool
	exitCode   *int
	capturedAt string
	// revision is the package and settings of the failed run, empty when they could not be read.
	revision string
}

func (b *diagBook) put(name string, e diagEntry) {
	// ref: 840f65602b25
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = map[string]diagEntry{}
	}
	b.entries[name] = e
}

func (b *diagBook) get(name string) diagEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.entries[name]
}

func (m *Manager) forgetDiagnostics(name string) {
	m.diag.mu.Lock()
	defer m.diag.mu.Unlock()
	delete(m.diag.entries, name)
}

// dropOldOutput forgets output kept for another package version or other settings. The supervisor
// calls it on every pass, so an upgrade or a settings change needs no call of its own.
func (m *Manager) dropOldOutput(rec Record) {
	m.diag.mu.Lock()
	defer m.diag.mu.Unlock()
	if rev := m.diag.entries[rec.Name].revision; rev != "" && rev != configRevision(rec) {
		delete(m.diag.entries, rec.Name)
	}
}

// noteCredentialSent marks this container run, before the call: its output is then never kept.
func (in *instance) noteCredentialSent() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.sentCredential = true
}

// newRun resets the mark, and only a new container does.
func (in *instance) newRun() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.runKnown, in.sentCredential = true, false
}

// noteSent marks the run when the call hands over a credential or settings that may hold one.
// Call it before the request leaves, so a crash during the call is covered too.
func (m *Manager) noteSent(in *instance, rec Record, secret string) {
	values, err := m.configSecrets(rec)
	if secret != "" || err != nil || len(values) > 0 {
		in.noteCredentialSent()
	}
}

// learnSchema remembers the schema a starting plugin declares, so no call has to ask for it.
func (m *Manager) learnSchema(rec Record, raw string) {
	s, ok := parseConfigSchema(raw)
	if raw == "" {
		s, ok = &configSchema{fields: []ConfigField{}, secrets: map[string]bool{}, known: true, none: true}, true
	}
	if ok {
		schemaCache.Store(schemaKey{m, rec.Name, rec.Digest}, s)
	}
}

// configSecrets lists the settings that are or may be secret. A plugin without a known schema
// cannot mark any, so all its text and numbers count.
func (m *Manager) configSecrets(rec Record) ([]string, error) {
	obj, err := decodeConfig([]byte(rec.ConfigJSON))
	if err != nil {
		return nil, err
	}
	cached, _ := schemaCache.Load(schemaKey{m, rec.Name, rec.Digest})
	s, ok := cached.(*configSchema)
	if !ok {
		s = unknownSchema()
	}
	var out []string
	secretValues(obj, "", "", !s.settled(), s.secrets, &out)
	return out, nil
}

func secretValues(v any, path, key string, secret bool, marked map[string]bool, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			p := joinPath(path, k)
			secretValues(child, p, k, secret || isSecret(p, k, marked), marked, out)
		}
	case []any:
		for _, child := range t {
			secretValues(child, path, key, secret, marked, out)
		}
	case json.Number:
		if secret {
			*out = append(*out, t.String())
		}
	case string:
		if t != "" && (secret || looksSecret(key, t)) {
			*out = append(*out, t)
		}
	}
}

// outputRedactor fails when the settings cannot be read, and then nothing may be shown.
func (m *Manager) outputRedactor(rec Record) (*cloudRedactor, error) {
	values, err := m.configSecrets(rec)
	if err != nil {
		return nil, err
	}
	// Output is read line by line, so each line of a multi line secret is its own value.
	for _, v := range slices.Clone(values) {
		if !strings.Contains(v, "\n") {
			continue
		}
		for _, l := range strings.Split(v, "\n") {
			if l = strings.TrimSpace(l); len(l) >= minDiagSecretLine {
				values = append(values, l)
			}
		}
	}
	var cred []byte
	if len(values) > 0 {
		if cred, err = json.Marshal(values); err != nil {
			return nil, err
		}
	}
	return newCloudRedactor(cred, maxDiagLineBytes), nil
}

// withoutProxyToken hides this run's egress token printed on its own. Only its hash is kept
// here, so every stretch of the right length is hashed and compared.
func (m *Manager) withoutProxyToken(name, line string) string {
	m.egMu.Lock()
	e, ok := m.egPolicy[name]
	m.egMu.Unlock()
	if !ok {
		return line
	}
	return proxyTokenRun.ReplaceAllStringFunc(line, func(run string) string {
		for i := 0; i+proxyTokenLen <= len(run); i++ {
			if token := run[i : i+proxyTokenLen]; egress.HashSecret(token) == e.hash {
				return strings.ReplaceAll(run, token, envredact.Marker)
			}
		}
		return run
	})
}

func cleanOutput(red *cloudRedactor, line string) string {
	return red.clean(urlUserinfo.ReplaceAllString(line, "://"+envredact.Marker+"@"))
}

func (m *Manager) exitCode(ctx context.Context, name string) *int {
	insp, ok := m.docker.(docker.ExitStateInspector)
	if !ok {
		return nil
	}
	st, err := insp.InspectExitState(ctx, m.containerName(name))
	if err != nil || st == nil || st.Running {
		return nil
	}
	return &st.ExitCode
}

// captureOutput keeps the last output of a container that is about to be removed. A failed read is ignored.
func (m *Manager) captureOutput(ctx context.Context, name string) {
	in := m.inst(name)
	in.mu.Lock()
	known, withheld := in.runKnown, in.sentCredential
	in.mu.Unlock()
	// A container from before this process may hold anything.
	if !known {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, m.cfg.DiagnosticTimeout)
	defer cancel()
	if st, err := m.docker.InspectByName(cctx, m.containerName(name)); err != nil || st == nil {
		return
	}
	// The redactor comes before the log read, which may use up the time limit.
	var red *cloudRedactor
	revision := ""
	rec, err := m.store.GetPlugin(cctx, name)
	if err == nil {
		revision = configRevision(rec)
		red, err = m.outputRedactor(rec)
	}
	withheld = withheld || err != nil
	e := diagEntry{withheld: withheld, exitCode: m.exitCode(cctx, name), capturedAt: stamp(m.now()), revision: revision}
	if !withheld {
		raw, err := m.docker.TailLogs(cctx, m.containerName(name), m.cfg.DiagnosticLines)
		if raw == "" && err != nil {
			return
		}
		e.lines, e.truncated = m.keptLines(red, name, raw, err != nil)
	}
	m.diag.put(name, e)
}

func (m *Manager) keptLines(red *cloudRedactor, name, raw string, cut bool) ([]string, bool) {
	raw = strings.TrimRight(raw, "\r\n")
	if raw == "" {
		return nil, cut
	}
	lines := strings.Split(raw, "\n")
	truncated := cut || len(raw) >= diagTailCut-1
	if truncated {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > m.cfg.DiagnosticLines {
		lines, truncated = lines[len(lines)-m.cfg.DiagnosticLines:], true
	}
	// Newest lines win the byte budget.
	kept, size := []string{}, 0
	for i := len(lines) - 1; i >= 0; i-- {
		l := cleanOutput(red, m.withoutProxyToken(name, lines[i]))
		if size+len(l) > m.cfg.DiagnosticBytes {
			truncated = true
			break
		}
		size += len(l)
		kept = append(kept, l)
	}
	slices.Reverse(kept)
	return kept, truncated
}

// Diagnostics is what is known about a plugin's last failure since the control plane started.
type Diagnostics struct {
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Running     bool     `json:"running"`
	LastError   string   `json:"last_error"`
	Failures    int      `json:"failures"`
	NextRetryAt string   `json:"next_retry_at,omitempty"`
	CapturedAt  string   `json:"captured_at,omitempty"`
	Output      []string `json:"output"`
	Truncated   bool     `json:"truncated"`
	// OutputWithheld is true when the failed run had received a credential.
	OutputWithheld bool `json:"output_withheld"`
	ExitCode       *int `json:"exit_code,omitempty"`
}

// Diagnostics returns the kept output, failure count and next retry of one plugin.
func (m *Manager) Diagnostics(ctx context.Context, name string) (Diagnostics, error) {
	rec, err := m.store.GetPlugin(ctx, name)
	if err != nil {
		return Diagnostics{}, err
	}
	m.dropOldOutput(rec)
	lastError := envredact.Marker
	if red, err := m.outputRedactor(rec); err == nil {
		lastError = cleanOutput(red, rec.LastError)
	}
	out := Diagnostics{Name: rec.Name, State: rec.State, Running: m.Running(rec.Name), LastError: lastError, Output: []string{}}
	in := m.inst(name)
	in.mu.Lock()
	out.Failures = in.failures
	if in.failures > 0 && rec.State == StateEnabled {
		out.NextRetryAt = stamp(in.nextAttempt)
	}
	in.mu.Unlock()
	e := m.diag.get(name)
	out.Output = append(out.Output, e.lines...)
	out.Truncated, out.CapturedAt, out.OutputWithheld, out.ExitCode = e.truncated, e.capturedAt, e.withheld, e.exitCode
	return out, nil
}

// KeyUse is one installed plugin signed by a trusted key.
type KeyUse struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

// KeyUses is what stops if a key is no longer trusted. Fingerprint binds a confirm to this list.
type KeyUses struct {
	KeyID       string   `json:"key_id"`
	KeyName     string   `json:"key_name"`
	Plugins     []KeyUse `json:"plugins"`
	Fingerprint string   `json:"fingerprint"`
}

// KeyUses lists the installed plugins signed by keyID. An unknown key is ErrNotFound.
func (m *Manager) KeyUses(ctx context.Context, keyID string) (KeyUses, error) {
	keys, err := m.store.ListKeys(ctx)
	if err != nil {
		return KeyUses{}, err
	}
	i := slices.IndexFunc(keys, func(k TrustedKey) bool { return k.KeyID == keyID })
	if i < 0 {
		return KeyUses{}, ErrNotFound
	}
	recs, err := m.store.ListPlugins(ctx)
	if err != nil {
		return KeyUses{}, err
	}
	out := KeyUses{KeyID: keyID, KeyName: keys[i].Name, Plugins: []KeyUse{}}
	for _, r := range recs {
		if r.KeyID == keyID && r.State != StateRemoving {
			out.Plugins = append(out.Plugins, KeyUse{Name: r.Name, Kind: r.Kind, State: r.State})
		}
	}
	slices.SortFunc(out.Plugins, func(a, b KeyUse) int { return strings.Compare(a.Name, b.Name) })
	h := sha256.New()
	_, _ = h.Write([]byte(keyID))
	for _, p := range out.Plugins {
		_, _ = h.Write([]byte("\n" + p.Name + " " + p.State))
	}
	out.Fingerprint = hex.EncodeToString(h.Sum(nil))[:16]
	return out, nil
}

// Problem is one installed plugin that needs a person.
type Problem struct {
	Plugin       string
	UntrustedKey bool
}

// Problems reads stored state only: plugins whose key is gone, and enabled ones that are down.
func (m *Manager) Problems(ctx context.Context) ([]Problem, error) {
	recs, err := m.store.ListPlugins(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := m.store.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	var out []Problem
	for _, r := range recs {
		switch {
		case r.State == StateRemoving:
		case r.KeyID != "" && !slices.ContainsFunc(keys, func(k TrustedKey) bool { return k.KeyID == r.KeyID }):
			out = append(out, Problem{Plugin: r.Name, UntrustedKey: true})
		case r.State == StateEnabled && r.LastError != "" && !m.Running(r.Name):
			out = append(out, Problem{Plugin: r.Name})
		}
	}
	return out, nil
}

// SourceProblem is a source whose last fetch or check failed.
type SourceProblem struct {
	ID, Name, ErrorKind string
	// SavedAt is set when only the fetch failed and the saved copy still verifies.
	SavedAt time.Time
	// Outdated is true when that copy is older than the configured limit.
	Outdated bool
}

func (m *Marketplace) savedCopyLimit() time.Duration {
	if m.mgr != nil {
		return m.mgr.cfg.SourceStaleAfter
	}
	return Config{}.withDefaults().SourceStaleAfter
}

// StoredProblems reads the saved index state and never fetches: failing sources and plugins with a newer version.
func (m *Marketplace) StoredProblems(ctx context.Context) ([]SourceProblem, []string, error) {
	sources, err := m.Sources(ctx)
	if err != nil {
		return nil, nil, err
	}
	installed, keys := m.localState(ctx)
	var failing []SourceProblem
	updates := []string{}
	for _, src := range sources {
		st, err := m.store.GetState(ctx, src.ID)
		if err != nil {
			return nil, nil, err
		}
		// Only a failed fetch leaves the saved copy usable.
		idx, usable := Index{}, false
		if st.Body != "" && (st.LastError == "" || st.ErrorKind == KindFetch) {
			if root, err := ParsePublicKey(src.RootKey); err == nil {
				idx, _, err = ParseIndex([]byte(st.Body), root)
				usable = err == nil
			}
		}
		if st.LastError != "" {
			p := SourceProblem{ID: src.ID, Name: src.Name, ErrorKind: st.ErrorKind}
			if usable {
				p.SavedAt = parseStamp(st.FetchedAt)
				p.Outdated = m.now().Sub(p.SavedAt) > m.savedCopyLimit()
			}
			failing = append(failing, p)
		}
		if !usable {
			continue
		}
		for _, e := range idx.Plugins {
			if m.catalogEntry(idx, src, e, installed, keys).UpdateAvailable && !slices.Contains(updates, e.ID) {
				updates = append(updates, e.ID)
			}
		}
	}
	slices.Sort(updates)
	return failing, updates, nil
}
