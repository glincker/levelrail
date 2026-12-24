package runtimesettings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Saved returns the canonical value saved for key; ok is false while env or the default applies.
// An error means the saved value is unknown: the caller must take its strict path, not its env seed.
func (s *Service) Saved(ctx context.Context, key string) (value string, ok bool, err error) {
	// ref: 91e8f22ebd7f
	if s == nil {
		return "", false, nil
	}
	d, known := s.definition(key)
	if !known {
		return "", false, nil
	}
	rows, err := s.load(ctx)
	if err != nil {
		return "", false, err
	}
	s.mu.RLock()
	dropped := s.unusable[key]
	s.mu.RUnlock()
	if dropped {
		return "", false, fmt.Errorf("runtimesettings: the saved value of %s is out of range", key)
	}
	row, found := rows[key]
	if !found {
		return "", false, nil
	}
	c, err := canonicalFromString(d, row.Value)
	if err != nil {
		return "", false, fmt.Errorf("runtimesettings: saved value of %s: %w", key, err)
	}
	return c, true, nil
}

// SavedList is Saved for a string_list setting.
func (s *Service) SavedList(ctx context.Context, key string) ([]string, bool, error) {
	v, ok, err := s.Saved(ctx, key)
	if err != nil || !ok {
		return nil, false, err
	}
	return listOf(v), true, nil
}

// SetListFallback names the list that is in force while key is empty, so a first save is compared
// to what it really replaces. Entries are compared without case.
func (s *Service) SetListFallback(key string, list func() []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fallbacks == nil {
		s.fallbacks = map[string]func() []string{}
	}
	s.fallbacks[key] = list
}

// inForce returns canonical, or for a key with a fallback the list that applies instead.
func (s *Service) inForce(d Definition, canonical string) string {
	if s == nil {
		return canonical
	}
	s.mu.RLock()
	fn := s.fallbacks[d.Key]
	s.mu.RUnlock()
	if fn == nil {
		return canonical
	}
	items := listOf(canonical)
	if len(items) == 0 {
		items = fn()
	}
	lower := make([]string, len(items))
	for i, it := range items {
		lower[i] = strings.ToLower(it)
	}
	b, err := json.Marshal(lower)
	if err != nil {
		return canonical
	}
	return string(b)
}

func (s *Service) hasFallback(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fallbacks[key] != nil
}
