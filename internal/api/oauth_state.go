package api

import (
	"net/http"
	"net/url"
	"sync"
	"time"
)

// OAuth sign-in purposes an oauthState can carry: signin is the
// anonymous flow (handleOAuthStart); link is the authenticated
// "attach this provider to my account" flow (handleOAuthLinkBegin).
const (
	oauthPurposeLink = "link"
)

// oauthStateTTL bounds how long an operator has to complete the
// provider's consent screen. Fixed: a security floor, not an env var.
const oauthStateTTL = 10 * time.Minute

// oauthState is one in-flight OAuth authorization attempt, keyed by the
// random state token sent to the provider and returned on its callback.
// In-memory like sessionStore: a restart just means clicking sign-in again.
type oauthState struct {
	provider   string
	purpose    string
	linkUserID string
	// sessionHash pins a link to the session that started it.
	sessionHash string
	nonce       string
	verifier    string
	expiresAt   time.Time
}

// oauthReturn is where one sign-in goes afterwards. The library owns the
// sign-in state itself, so this is keyed by that state's hash.
type oauthReturn struct {
	path      string
	client    string
	expiresAt time.Time
}

// Bounds memory, since sign-in start is anonymous.
const (
	oauthMaxReturns          = 10000
	oauthMaxReturnsPerClient = 20
	oauthMaxReturnLen        = 2048
)

type oauthStateStore struct {
	mu      sync.Mutex
	states  map[string]oauthState
	returns map[string]oauthReturn
}

func newOAuthStateStore() *oauthStateStore {
	return &oauthStateStore{states: make(map[string]oauthState), returns: make(map[string]oauthReturn)}
}

func (s *oauthStateStore) create(provider, purpose, linkUserID, sessionHash, nonce, verifier string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.states[token] = oauthState{
		provider: provider, purpose: purpose, linkUserID: linkUserID, sessionHash: sessionHash,
		nonce: nonce, verifier: verifier, expiresAt: time.Now().Add(oauthStateTTL),
	}
	s.mu.Unlock()
	return token, nil
}

// consume deletes token in the same locked section as the lookup:
// single-use by construction, so a replayed callback finds nothing.
func (s *oauthStateStore) consume(token string) (oauthState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[token]
	if !ok {
		return oauthState{}, false
	}
	delete(s.states, token)
	if time.Now().After(st.expiresAt) {
		return oauthState{}, false
	}
	return st, true
}

// has reports whether token is a live in-house state without consuming it.
func (s *oauthStateStore) has(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[token]
	return ok && !time.Now().After(st.expiresAt)
}

// returnPathParam reads ?return= and keeps only a same-origin relative path.
func returnPathParam(r *http.Request) string {
	p := r.URL.Query().Get("return")
	if len(p) > oauthMaxReturnLen {
		return ""
	}
	return safeLoginReturn(p)
}

func (s *oauthStateStore) keepReturn(state, client, path string) {
	if state == "" || path == "" {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.makeRoomForReturn(client, now)
	s.returns[hashToken(state)] = oauthReturn{path: path, client: client, expiresAt: now.Add(oauthStateTTL)}
}

// makeRoomForReturn drops this client's oldest entry at its own cap, else the
// oldest of all, so one source cannot crowd out new sign-ins. Callers hold s.mu.
func (s *oauthStateStore) makeRoomForReturn(client string, now time.Time) {
	var oldest, own string
	var oldestAt, ownAt time.Time
	ownCount := 0
	for k, v := range s.returns {
		if now.After(v.expiresAt) {
			delete(s.returns, k)
			continue
		}
		if oldest == "" || v.expiresAt.Before(oldestAt) {
			oldest, oldestAt = k, v.expiresAt
		}
		if v.client != client {
			continue
		}
		ownCount++
		if own == "" || v.expiresAt.Before(ownAt) {
			own, ownAt = k, v.expiresAt
		}
	}
	switch {
	case ownCount >= oauthMaxReturnsPerClient:
		delete(s.returns, own)
	case len(s.returns) >= oauthMaxReturns:
		delete(s.returns, oldest)
	}
}

// takeReturn is single-use, like the state it belongs to.
func (s *oauthStateStore) takeReturn(state string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := hashToken(state)
	v, ok := s.returns[key]
	delete(s.returns, key)
	if !ok || time.Now().After(v.expiresAt) {
		return ""
	}
	return v.path
}

func signInDoneURL(back string) string {
	if back == "" {
		return "/oauth/complete"
	}
	return "/oauth/complete?" + url.Values{"to": {back}}.Encode()
}

func approvalWaitURL(approvalID, back string) string {
	q := url.Values{"approval": {approvalID}}
	if back != "" {
		q.Set("redirect", back)
	}
	return "/login?" + q.Encode()
}
