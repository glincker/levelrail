package api

import "sync"

// keyedLocks is a mutex per key that frees its entry when the last holder
// or waiter leaves, so memory stays bounded by the keys in flight.
type keyedLocks struct {
	mu sync.Mutex
	m  map[string]*keyedLock
}

type keyedLock struct {
	mu   sync.Mutex
	refs int
}

// tryLock is lock for a caller that must not wait; ok is false when key is held.
func (k *keyedLocks) tryLock(key string) (unlock func(), ok bool) {
	k.mu.Lock()
	_, held := k.m[key]
	if held {
		k.mu.Unlock()
		return nil, false
	}
	if k.m == nil {
		k.m = make(map[string]*keyedLock)
	}
	l := &keyedLock{refs: 1}
	l.mu.Lock()
	k.m[key] = l
	k.mu.Unlock()
	return func() { k.release(key, l) }, true
}

// lock blocks until key is free and returns the function that releases it.
func (k *keyedLocks) lock(key string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = make(map[string]*keyedLock)
	}
	l := k.m[key]
	if l == nil {
		l = &keyedLock{}
		k.m[key] = l
	}
	l.refs++
	k.mu.Unlock()

	l.mu.Lock()
	return func() { k.release(key, l) }
}

func (k *keyedLocks) release(key string, l *keyedLock) {
	l.mu.Unlock()
	k.mu.Lock()
	l.refs--
	if l.refs == 0 {
		delete(k.m, key)
	}
	k.mu.Unlock()
}
