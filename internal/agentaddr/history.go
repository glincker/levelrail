// Package agentaddr remembers the addresses agents may still dial after the control plane
// address changed, so the server certificate keeps covering them.
package agentaddr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Setting keys in the fixit settings table.
const (
	SettingHost    = "agent_advertise_host"
	SettingHistory = "agent_advertise_host_history"
)

// MaxPast bounds how many replaced addresses the certificate can carry.
const MaxPast = 16

// Sources of a remembered address.
const (
	SourceReplaced = "replaced"
	SourceAdded    = "added"
)

// Refusals a caller shows to the user.
var (
	ErrFull     = fmt.Errorf("%d old addresses are already remembered, forget one that no server uses first", MaxPast)
	ErrInvalid  = errors.New("the address must be a hostname or IP address, without a scheme or port")
	ErrCurrent  = errors.New("this is the current address, change it before forgetting it")
	ErrNotFound = errors.New("this address is not remembered")
	// ErrCannotKeep stops a change that would cut off agents on the replaced address.
	ErrCannotKeep = errors.New("the address in use is not a plain hostname or IP address, so it cannot be kept for connected servers")
)

// Reader reads one setting; *store.DB satisfies it.
type Reader interface {
	GetFixitSetting(ctx context.Context, key string) (string, bool, error)
}

// Store also writes; *store.DB satisfies it. Callers serialize the functions that change the history.
type Store interface {
	Reader
	SetFixitSetting(ctx context.Context, key, value, actor string, now time.Time) error
}

// Entry is one address this control plane used before, or that root added by hand.
type Entry struct {
	Host   string    `json:"host"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor,omitempty"`
	Source string    `json:"source"`
}

// History is the stored record. LastUsed is the address at the last start, so a changed
// environment value is noticed too.
type History struct {
	LastUsed string  `json:"last_used,omitempty"`
	Past     []Entry `json:"past"`
	// NeedDefault is set until the default address was looked at once: an earlier version may
	// have replaced it without a record. A stored empty list means it was already forgotten.
	NeedDefault bool `json:"need_default,omitempty"`
}

// Underscores are common in private DNS zones and a certificate check accepts them.
var hostName = lazyre.New(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?)*$`)

// Canonical returns the comparable form of a host, or false when it may not enter the certificate.
func Canonical(host string) (string, bool) {
	// ref: cdf13843d6ea
	if ip, err := netip.ParseAddr(host); err == nil {
		// A zone is free text and Unmap drops it, so it is refused first.
		if ip.Zone() != "" {
			return "", false
		}
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() {
			return "", false
		}
		return ip.String(), true
	}
	if len(host) > 253 || !hostName.MatchString(host) {
		return "", false
	}
	return strings.ToLower(host), true
}

// Same reports whether two hosts are the same address for a certificate check.
func Same(a, b string) bool {
	ca, okA := Canonical(a)
	cb, okB := Canonical(b)
	if !okA || !okB {
		return a == b
	}
	return ca == cb
}

func (h *History) has(host string) bool {
	for _, e := range h.Past {
		if Same(e.Host, host) {
			return true
		}
	}
	return false
}

// Hosts lists every remembered address once, in a stable order.
func (h *History) Hosts() []string {
	out := make([]string, 0, len(h.Past)+1)
	if h.LastUsed != "" && !h.has(h.LastUsed) {
		out = append(out, h.LastUsed)
	}
	for _, e := range h.Past {
		out = append(out, e.Host)
	}
	return out
}

func (h *History) add(host, actor, source string, now time.Time) error {
	c, ok := Canonical(host)
	if !ok {
		return ErrInvalid
	}
	if h.has(c) {
		return nil
	}
	if len(h.Past) >= MaxPast {
		return ErrFull
	}
	h.Past = append(h.Past, Entry{Host: c, At: now.UTC(), Actor: actor, Source: source})
	return nil
}

// Load reads the history. Entries that may not enter a certificate are dropped, so a
// hand-edited row cannot add one.
func Load(ctx context.Context, s Reader) (History, error) {
	raw, ok, err := s.GetFixitSetting(ctx, SettingHistory)
	if err != nil {
		return History{}, fmt.Errorf("read old agent addresses: %w", err)
	}
	var stored, h History
	if ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return History{}, fmt.Errorf("parse old agent addresses: %w", err)
		}
		h.NeedDefault = stored.NeedDefault
	} else {
		h.NeedDefault = true
	}
	h.LastUsed, _ = Canonical(stored.LastUsed)
	for _, e := range stored.Past {
		c, valid := Canonical(e.Host)
		if !valid || h.has(c) || len(h.Past) >= MaxPast {
			continue
		}
		e.Host = c
		h.Past = append(h.Past, e)
	}
	return h, nil
}

// LoadFor is Load plus the default address, when it was replaced before changes were recorded.
func LoadFor(ctx context.Context, s Reader, def, current string) (History, error) {
	h, err := Load(ctx, s)
	if err != nil || !h.NeedDefault {
		return h, err
	}
	h.NeedDefault = false
	c, ok := Canonical(def)
	if !ok || Same(c, current) || h.has(c) || len(h.Past) >= MaxPast {
		return h, nil
	}
	if ip, err := netip.ParseAddr(c); err == nil && ip.IsLoopback() {
		return h, nil
	}
	h.Past = append(h.Past, Entry{Host: c, Source: SourceReplaced})
	return h, nil
}

func save(ctx context.Context, s Store, h History, actor string, now time.Time) error {
	if h.Past == nil {
		h.Past = []Entry{}
	}
	b, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("encode old agent addresses: %w", err)
	}
	if err := s.SetFixitSetting(ctx, SettingHistory, string(b), actor, now); err != nil {
		return fmt.Errorf("save old agent addresses: %w", err)
	}
	return nil
}

// Current is the address in effect: the saved one, else def.
func Current(ctx context.Context, s Reader, def string) (string, error) {
	v, ok, err := s.GetFixitSetting(ctx, SettingHost)
	if err != nil {
		return "", fmt.Errorf("read agent address: %w", err)
	}
	if ok && v != "" {
		return v, nil
	}
	return def, nil
}

// Known lists the current and every remembered address, for callers that must treat them as in use.
func Known(ctx context.Context, s Reader, def string) ([]string, error) {
	cur, err := Current(ctx, s, def)
	if err != nil {
		return nil, err
	}
	h, err := LoadFor(ctx, s, def, cur)
	if err != nil {
		return nil, err
	}
	var out []string
	if cur != "" {
		out = append(out, cur)
	}
	for _, host := range h.Hosts() {
		if !Same(host, cur) {
			out = append(out, host)
		}
	}
	return out, nil
}

// keepable is what to remember of a replaced address. An IP must never block the change, or a saved
// address nobody can dial could not be corrected: its zone is dropped, and "" means nothing to keep.
func keepable(old string) (string, error) {
	if c, ok := Canonical(old); ok {
		return c, nil
	}
	ip, err := netip.ParseAddr(old)
	if err != nil {
		return "", ErrCannotKeep
	}
	c, _ := Canonical(ip.WithZone("").String())
	return c, nil
}

// Change saves host as the agent address (empty returns to def). The replaced address is
// remembered first, and nothing changes when that fails.
func Change(ctx context.Context, s Store, def, host, actor string, now time.Time) error {
	old, err := Current(ctx, s, def)
	if err != nil {
		return err
	}
	next := host
	if next == "" {
		next = def
	}
	if old != "" && !Same(old, next) {
		keep, err := keepable(old)
		if err != nil {
			return err
		}
		h, err := LoadFor(ctx, s, def, old)
		if err != nil {
			return err
		}
		if keep != "" {
			if err := h.add(keep, actor, SourceReplaced, now); err != nil {
				return err
			}
		}
		if err := save(ctx, s, h, actor, now); err != nil {
			return err
		}
	}
	return s.SetFixitSetting(ctx, SettingHost, host, actor, now)
}

// Add remembers an address by hand, for servers already cut off by an earlier change.
func Add(ctx context.Context, s Store, host, actor string, now time.Time) error {
	h, err := Load(ctx, s)
	if err != nil {
		return err
	}
	if err := h.add(host, actor, SourceAdded, now); err != nil {
		return err
	}
	return save(ctx, s, h, actor, now)
}

// Forget drops a remembered address. Whether a server still uses it is the caller's check.
func Forget(ctx context.Context, s Store, def, host, actor string, now time.Time) error {
	cur, err := Current(ctx, s, def)
	if err != nil {
		return err
	}
	if Same(cur, host) {
		return ErrCurrent
	}
	h, err := LoadFor(ctx, s, def, cur)
	if err != nil {
		return err
	}
	kept := History{LastUsed: h.LastUsed}
	if Same(h.LastUsed, host) {
		kept.LastUsed = ""
	}
	for _, e := range h.Past {
		if !Same(e.Host, host) {
			kept.Past = append(kept.Past, e)
		}
	}
	if len(kept.Hosts()) == len(h.Hosts()) {
		return ErrNotFound
	}
	return save(ctx, s, kept, actor, now)
}

// rememberStart records the address of this start and keeps the one of the last start when
// it differs, which is how a changed environment value or a restore on a new host shows up.
func rememberStart(ctx context.Context, s Store, def, current string, now time.Time) error {
	c, ok := Canonical(current)
	if !ok {
		return ErrCannotKeep
	}
	h, err := LoadFor(ctx, s, def, current)
	if err != nil {
		return err
	}
	if h.LastUsed == c {
		return nil
	}
	if h.LastUsed != "" {
		// A full list keeps LastUsed as it is, so the older address stays covered.
		if err := h.add(h.LastUsed, "", SourceReplaced, now); err != nil {
			return err
		}
	}
	h.LastUsed = c
	return save(ctx, s, h, "", now)
}
