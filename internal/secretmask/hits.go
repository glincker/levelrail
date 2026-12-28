package secretmask

import "sync"

// Origin names a stored secret slot: its namespace and key, never its value.
type Origin struct{ Namespace, Key string }

// HitID stands for one labelled value, so callers can count matches without holding the value.
type HitID int

// RefNamespace is the origin namespace of values an app reads from an external secret reference.
func RefNamespace(app string) string { return "ref:" + app }

// labelSet maps registered primaries to the slots they were stored under.
type labelSet struct {
	mu      sync.RWMutex
	ids     map[string]HitID
	origins []map[Origin]struct{}
}

// AddNamed registers v like Add and remembers the slot it belongs to.
func (r *Registry) AddNamed(namespace, key, v string) {
	// ref: a7f6cca42e9e
	r.addFor(namespace, v)
	r.Label(namespace, key, v)
}

// Label remembers the slot of an already registered value; unregistered values are left alone.
func (r *Registry) Label(namespace, key, v string) {
	for _, x := range lineForms(v) {
		r.label(Origin{namespace, key}, x)
	}
}

func (r *Registry) label(o Origin, v string) {
	r.mu.Lock()
	_, known := r.primaries[v]
	r.mu.Unlock()
	if !known {
		return
	}
	l := &r.labels
	l.mu.Lock()
	defer l.mu.Unlock()
	id, ok := l.ids[v]
	if !ok {
		if l.ids == nil {
			l.ids = make(map[string]HitID)
		}
		id = HitID(len(l.origins))
		l.ids[v] = id
		l.origins = append(l.origins, map[Origin]struct{}{})
	}
	l.origins[id][o] = struct{}{}
}

// MaskHits masks s exactly like Mask and also reports which labelled values it held.
func (r *Registry) MaskHits(s string) (string, []HitID) {
	var matched []string
	spans := spansMatched(r.snapshot(), s, &matched)
	if len(spans) == 0 {
		return s, nil
	}
	return replaceSpans(s, spans), r.hitIDs(matched)
}

func (r *Registry) hitIDs(matched []string) []HitID {
	r.mu.Lock()
	for i, m := range matched {
		if _, primary := r.primaries[m]; !primary {
			matched[i] = r.forms[m]
		}
	}
	r.mu.Unlock()
	r.labels.mu.RLock()
	defer r.labels.mu.RUnlock()
	var out []HitID
	for _, m := range matched {
		id, ok := r.labels.ids[m]
		if !ok {
			continue
		}
		dup := false
		for _, have := range out {
			dup = dup || have == id
		}
		if !dup {
			out = append(out, id)
		}
	}
	return out
}

// Origins lists the slots a hit belongs to.
func (r *Registry) Origins(id HitID) []Origin {
	r.labels.mu.RLock()
	defer r.labels.mu.RUnlock()
	if int(id) >= len(r.labels.origins) {
		return nil
	}
	out := make([]Origin, 0, len(r.labels.origins[id]))
	for o := range r.labels.origins[id] {
		out = append(out, o)
	}
	return out
}

// Default is the process-wide registry.
func Default() *Registry { return shared }

// AddNamed registers v in the process-wide registry under its slot.
func AddNamed(namespace, key, v string) { shared.AddNamed(namespace, key, v) }

// Label labels an already registered value in the process-wide registry.
func Label(namespace, key, v string) { shared.Label(namespace, key, v) }
