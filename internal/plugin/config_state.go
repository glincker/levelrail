package plugin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// saveLocks serializes the saves of one plugin without holding up the others.
type saveLocks struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// lock waits for the named plugin and returns its unlock.
func (c *saveLocks) lock(name string) func() {
	// ref: 3988f8cc2cd2
	c.mu.Lock()
	l, ok := c.locks[name]
	if !ok {
		if c.locks == nil {
			c.locks = map[string]*sync.Mutex{}
		}
		l = &sync.Mutex{}
		c.locks[name] = l
	}
	c.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// schemaCache holds what each plugin's current package said about its settings.
var schemaCache schemaMemory

type schemaKey struct {
	m            *Manager
	name, digest string
}

// schemaMemory keeps one entry per plugin, so an upgrade replaces the entry of the old package.
type schemaMemory struct {
	mu      sync.Mutex
	entries map[schemaKey]learnedSchema // the key has no digest here
}

// learnedSchema is what a package answered. A nil schema is a failed read, asked again after retryAt.
type learnedSchema struct {
	digest  string
	schema  *configSchema
	retryAt time.Time
}

func (c *schemaMemory) get(k schemaKey) (learnedSchema, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.entries[schemaKey{m: k.m, name: k.name}]
	return l, ok && l.digest == k.digest
}

func (c *schemaMemory) put(k schemaKey, l learnedSchema) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[schemaKey]learnedSchema{}
	}
	l.digest = k.digest
	c.entries[schemaKey{m: k.m, name: k.name}] = l
}

// Load returns the *configSchema learned for this package.
func (c *schemaMemory) Load(k schemaKey) (any, bool) {
	l, ok := c.get(k)
	if !ok || l.schema == nil {
		return nil, false
	}
	return l.schema, true
}

// Store keeps the schema of this package.
func (c *schemaMemory) Store(k schemaKey, s *configSchema) { c.put(k, learnedSchema{schema: s}) }

func (c *schemaMemory) forget(m *Manager, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, schemaKey{m: m, name: name})
}

func unknownSchema() *configSchema {
	return &configSchema{fields: []ConfigField{}, secrets: map[string]bool{}}
}

// settled reports whether the schema tells which values are secret. An absent one does not.
func (s *configSchema) settled() bool { return s.known && !s.none }

// configSchema returns what is known about a package's settings, asking a running plugin once.
// ok is false when the plugin is stopped or has no usable schema.
func (m *Manager) configSchema(ctx context.Context, rec Record) (*configSchema, bool) {
	key := schemaKey{m, rec.Name, rec.Digest}
	learned, hit := schemaCache.get(key)
	running := m.Running(rec.Name)
	if hit && learned.schema != nil {
		return learned.schema, running && !learned.schema.none
	}
	unknown := unknownSchema()
	if !running || ctx.Err() != nil || (hit && m.now().Before(learned.retryAt)) {
		return unknown, false
	}
	client := m.inst(rec.Name).connected()
	if client == nil {
		return unknown, false
	}
	cctx, cancel := context.WithTimeout(ctx, m.cfg.HealthTimeout)
	defer cancel()
	d, err := client.Describe(cctx, &pluginpb.DescribeRequest{HostContractVersions: ContractVersions})
	if err != nil {
		// A caller that went away says nothing about the plugin.
		if !errors.Is(ctx.Err(), context.Canceled) {
			schemaCache.put(key, learnedSchema{retryAt: m.now().Add(m.cfg.ReconcileInterval)})
		}
		return unknown, false
	}
	m.learnSchema(rec, d.GetConfigSchema())
	if learned, hit = schemaCache.get(key); hit && learned.schema != nil {
		return learned.schema, !learned.schema.none
	}
	// The answer cannot be read, and asking again would not change it.
	unknown.none = true
	schemaCache.Store(key, unknown)
	return unknown, false
}

var revisionKey = newRevisionKey()

func newRevisionKey() []byte {
	k := make([]byte, sha256.Size)
	_, _ = rand.Read(k) // never fails, it aborts the process instead
	return k
}

// configRevision names a version of the settings. It is keyed per process, so it cannot be used to test guesses.
func configRevision(rec Record) string {
	h := hmac.New(sha256.New, revisionKey)
	_, _ = h.Write([]byte(rec.Digest + "\x00" + rec.ConfigJSON))
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// ConfigSummary is what a plugin list may show about the settings.
type ConfigSummary struct {
	// Config is the stored settings with hidden values replaced by SecretMarker.
	Config string
	// NeedsSettings lists required fields that are empty, only when a running plugin proves them.
	NeedsSettings []string
}

// ConfigSummaries reads the settings of all recs. One HealthTimeout covers every plugin that has to be asked.
func (m *Manager) ConfigSummaries(ctx context.Context, recs []Record) map[string]ConfigSummary {
	ctx, cancel := context.WithTimeout(ctx, m.cfg.HealthTimeout)
	defer cancel()
	out := make(map[string]ConfigSummary, len(recs))
	for _, rec := range recs {
		sum := ConfigSummary{Config: "{}", NeedsSettings: []string{}}
		// Settings that cannot be read are never echoed.
		if obj, err := storedConfig(rec); err == nil {
			s, ok := m.configSchema(ctx, rec)
			if ok {
				sum.NeedsSettings = missingRequired(s, obj)
			}
			if b, err := json.Marshal(hidden(obj, "", "", false, s, &[]string{})); err == nil {
				sum.Config = string(b)
			}
		}
		out[rec.Name] = sum
	}
	return out
}
