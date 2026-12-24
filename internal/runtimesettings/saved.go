package runtimesettings

import "context"

// Saved returns the canonical value saved for key; ok is false while env or the default applies,
// so a caller that still reads its own env seed keeps the exact old behavior until then.
func (s *Service) Saved(ctx context.Context, key string) (value string, ok bool) {
	// ref: 91e8f22ebd7f
	if s == nil {
		return "", false
	}
	d, known := s.definition(key)
	if !known {
		return "", false
	}
	r, _ := s.resolve(ctx, d)
	return r.canonical, r.source == SourceSaved
}

// SavedList is Saved for a string_list setting.
func (s *Service) SavedList(ctx context.Context, key string) ([]string, bool) {
	v, ok := s.Saved(ctx, key)
	if !ok {
		return nil, false
	}
	return listOf(v), true
}
